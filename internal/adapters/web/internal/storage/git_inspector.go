package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

const (
	defaultGitDiffTimeout = 2 * time.Second
	maxUntrackedFiles     = 200
	maxUntrackedStatBytes = 256 * 1024 // 256 KiB
	maxFileDiffBytes      = 512 * 1024 // 512 KiB
	maxFileDiffLines      = 4000
	binarySniffBytes      = 8192
)

var safeGitBaseRefRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/~^-]{0,127}$`)

type gitInspector struct {
	workspaceRoot string
	timeout       time.Duration
}

var _ contract.GitInspector = (*gitInspector)(nil)

// NewGitInspector creates a contract.GitInspector that inspects workspace git status and unified diffs without a shell.
func NewGitInspector(workspaceRoot string) contract.GitInspector {
	return &gitInspector{
		workspaceRoot: workspaceRoot,
		timeout:       defaultGitDiffTimeout,
	}
}

func (g *gitInspector) DiffStat(ctx context.Context) schema.GitDiffStat {
	root := strings.TrimSpace(g.workspaceRoot)
	if root == "" {
		return schema.GitDiffStat{Available: false}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	runCtx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()

	hasHEAD := g.gitSucceeds(runCtx, root, "rev-parse", "--verify", "HEAD")
	if !hasHEAD && !g.gitSucceeds(runCtx, root, "rev-parse", "--is-inside-work-tree") {
		return schema.GitDiffStat{Available: false}
	}

	statsByPath := make(map[string]*schema.GitDiffFileStat)
	if hasHEAD {
		g.collectDiffPair(runCtx, root, []string{"diff", "HEAD", "--name-status", "-M"}, []string{"diff", "HEAD", "--numstat", "-M"}, statsByPath)
	} else {
		// Unborn HEAD fallback: merge staged (--cached) and unstaged changes.
		g.collectDiffPair(runCtx, root, []string{"diff", "--cached", "--name-status", "-M"}, []string{"diff", "--cached", "--numstat", "-M"}, statsByPath)
		g.collectDiffPair(runCtx, root, []string{"diff", "--name-status", "-M"}, []string{"diff", "--numstat", "-M"}, statsByPath)
	}

	g.collectUntrackedFiles(runCtx, root, statsByPath)

	fileStats := make([]schema.GitDiffFileStat, 0, len(statsByPath))
	for _, st := range statsByPath {
		fileStats = append(fileStats, *st)
	}
	sort.Slice(fileStats, func(i, j int) bool {
		return fileStats[i].Path < fileStats[j].Path
	})

	files := make([]string, 0, len(fileStats))
	totalAdd := 0
	totalDel := 0
	for _, st := range fileStats {
		if st.Status == "?" {
			continue
		}
		files = append(files, st.Path)
		totalAdd += st.Additions
		totalDel += st.Deletions
	}

	return schema.GitDiffStat{
		Available: true,
		Summary:   formatGitDiffSummary(len(files), totalAdd, totalDel),
		Files:     files,
		FileStats: fileStats,
	}
}

func (g *gitInspector) FileDiff(ctx context.Context, relPath, baseRef string) (schema.GitFileDiffResponse, error) {
	root := strings.TrimSpace(g.workspaceRoot)
	if root == "" {
		return schema.GitFileDiffResponse{}, fmt.Errorf("%w: workspace root is empty", contract.ErrInvalidInput)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	cleanSlash, fullPath, exists, err := validateGitDiffPath(root, relPath)
	if err != nil {
		return schema.GitFileDiffResponse{}, err
	}

	cleanBase := strings.TrimSpace(baseRef)
	if cleanBase != "" {
		if err := validateGitBaseRef(cleanBase); err != nil {
			return schema.GitFileDiffResponse{}, err
		}
	}

	runCtx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()

	hasHEAD := g.gitSucceeds(runCtx, root, "rev-parse", "--verify", "HEAD")
	if !hasHEAD && !g.gitSucceeds(runCtx, root, "rev-parse", "--is-inside-work-tree") {
		return schema.GitFileDiffResponse{}, fmt.Errorf("%w: workspace is not a git repository", contract.ErrInvalidInput)
	}

	// Untracked new file when comparing against default working tree (no explicit baseRef).
	if cleanBase == "" && g.isUntrackedFile(runCtx, root, cleanSlash, exists) {
		return buildUntrackedFileDiff(cleanSlash, fullPath, "")
	}

	rawOut, err := g.runFileDiffCommand(runCtx, root, cleanSlash, cleanBase, hasHEAD)
	if err != nil {
		return schema.GitFileDiffResponse{}, err
	}
	if cleanBase != "" && len(bytes.TrimSpace(rawOut)) == 0 && g.isUntrackedFile(runCtx, root, cleanSlash, exists) {
		return buildUntrackedFileDiff(cleanSlash, fullPath, cleanBase)
	}
	return parseUnifiedFileDiff(cleanSlash, cleanBase, string(rawOut)), nil
}

func (g *gitInspector) isUntrackedFile(ctx context.Context, root, cleanSlash string, exists bool) bool {
	return exists && !g.gitSucceeds(ctx, root, "ls-files", "--error-unmatch", "--", cleanSlash)
}

func (g *gitInspector) runFileDiffCommand(
	ctx context.Context,
	root, cleanSlash, cleanBase string,
	hasHEAD bool,
) ([]byte, error) {
	switch {
	case cleanBase != "":
		rawOut, err := g.runGit(ctx, root, "diff", "--no-ext-diff", "--unified=3", cleanBase, "--", cleanSlash)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid or unavailable base ref %q", contract.ErrInvalidInput, cleanBase)
		}
		return rawOut, nil
	case hasHEAD:
		rawOut, err := g.runGit(ctx, root, "diff", "--no-ext-diff", "--unified=3", "HEAD", "--", cleanSlash)
		if err != nil {
			return nil, fmt.Errorf("%w: failed to compute git diff", contract.ErrInvalidInput)
		}
		return rawOut, nil
	default:
		rawOut, err := g.runGit(ctx, root, "diff", "--no-ext-diff", "--unified=3", "--cached", "--", cleanSlash)
		if err == nil && len(bytes.TrimSpace(rawOut)) == 0 {
			rawOut, err = g.runGit(ctx, root, "diff", "--no-ext-diff", "--unified=3", "--", cleanSlash)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: failed to compute git diff", contract.ErrInvalidInput)
		}
		return rawOut, nil
	}
}

func (g *gitInspector) runGit(ctx context.Context, root string, args ...string) ([]byte, error) {
	fullArgs := make([]string, 0, len(args)+4)
	fullArgs = append(fullArgs, "-C", root, "-c", "core.quotepath=false")
	fullArgs = append(fullArgs, args...)
	// #nosec G204 -- Fixed git binary without a shell; all user-derived paths/refs are validated and separated with "--".
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	return cmd.Output()
}

func (g *gitInspector) gitSucceeds(ctx context.Context, root string, args ...string) bool {
	_, err := g.runGit(ctx, root, args...)
	return err == nil
}

func (g *gitInspector) collectDiffPair(
	ctx context.Context,
	root string,
	nameStatusArgs []string,
	numstatArgs []string,
	statsByPath map[string]*schema.GitDiffFileStat,
) {
	if out, err := g.runGit(ctx, root, nameStatusArgs...); err == nil {
		parseNameStatusOutput(string(out), statsByPath)
	}
	if out, err := g.runGit(ctx, root, numstatArgs...); err == nil {
		parseNumstatOutput(string(out), statsByPath)
	}
}

func (g *gitInspector) collectUntrackedFiles(ctx context.Context, root string, statsByPath map[string]*schema.GitDiffFileStat) {
	out, err := g.runGit(ctx, root, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return
	}
	rootReal, rootErr := canonicalPath(root)
	if rootErr != nil {
		return
	}

	count := 0
	for _, rawLine := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		p := strings.TrimSpace(rawLine)
		if p == "" {
			continue
		}
		if count >= maxUntrackedFiles {
			break
		}
		cleanSlash := filepath.ToSlash(filepath.Clean(p))
		if _, exists := statsByPath[cleanSlash]; exists {
			continue
		}
		count++

		stat := &schema.GitDiffFileStat{
			Path:   cleanSlash,
			Status: "?",
		}
		fullPath := filepath.Join(rootReal, filepath.FromSlash(cleanSlash))
		if targetReal, cErr := canonicalPath(fullPath); cErr == nil {
			if rel, rErr := filepath.Rel(rootReal, targetReal); rErr == nil && !isOutsideRel(rel) {
				if info, sErr := os.Stat(targetReal); sErr == nil && info.Mode().IsRegular() {
					additions, binary := inspectUntrackedFileStat(targetReal, info.Size())
					stat.Additions = additions
					stat.Binary = binary
				}
			}
		}
		statsByPath[cleanSlash] = stat
	}
}

func inspectUntrackedFileStat(absPath string, size int64) (int, bool) {
	f, err := os.Open(absPath)
	if err != nil {
		return 0, false
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			// Best-effort stat read; ignore close error.
			return
		}
	}()

	if size > maxUntrackedStatBytes {
		sniff := make([]byte, binarySniffBytes)
		n, readErr := f.Read(sniff)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return 0, false
		}
		return 0, bytes.IndexByte(sniff[:n], 0) >= 0
	}

	data, err := io.ReadAll(io.LimitReader(f, maxUntrackedStatBytes+1))
	if err != nil {
		return 0, false
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return 0, true
	}
	if len(data) == 0 {
		return 0, false
	}
	lines := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		lines++
	}
	return lines, false
}

func parseNameStatusOutput(raw string, statsByPath map[string]*schema.GitDiffFileStat) {
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			continue
		}
		statusCode := strings.TrimSpace(parts[0])
		if statusCode == "" {
			continue
		}
		normStatus := normalizeGitStatusCode(statusCode)
		if (normStatus == "R" || strings.HasPrefix(statusCode, "C")) && len(parts) >= 3 {
			oldPath := filepath.ToSlash(strings.TrimSpace(parts[1]))
			newPath := filepath.ToSlash(strings.TrimSpace(parts[2]))
			if newPath == "" {
				continue
			}
			entry := ensureFileStat(statsByPath, newPath)
			entry.Status = normStatus
			if normStatus == "R" {
				entry.OldPath = oldPath
			}
			continue
		}
		filePath := filepath.ToSlash(strings.TrimSpace(parts[1]))
		if filePath == "" {
			continue
		}
		entry := ensureFileStat(statsByPath, filePath)
		entry.Status = normStatus
	}
}

func parseNumstatOutput(raw string, statsByPath map[string]*schema.GitDiffFileStat) {
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		parseNumstatLine(line, statsByPath)
	}
}

func parseNumstatLine(line string, statsByPath map[string]*schema.GitDiffFileStat) {
	if strings.TrimSpace(line) == "" {
		return
	}
	parts := strings.Split(line, "\t")
	if len(parts) < 3 {
		return
	}
	addRaw := strings.TrimSpace(parts[0])
	delRaw := strings.TrimSpace(parts[1])
	pathField := strings.TrimSpace(parts[2])
	if len(parts) >= 4 {
		pathField = strings.TrimSpace(parts[3])
	}
	filePath, oldPath := parseNumstatPath(pathField)
	if filePath == "" {
		return
	}
	entry := ensureFileStat(statsByPath, filePath)
	if oldPath != "" && entry.OldPath == "" {
		entry.OldPath = oldPath
		if entry.Status == "" || entry.Status == "M" {
			entry.Status = "R"
		}
	}
	if addRaw == "-" || delRaw == "-" {
		entry.Binary = true
		return
	}
	if add, err := strconv.Atoi(addRaw); err == nil {
		entry.Additions = add
	}
	if del, err := strconv.Atoi(delRaw); err == nil {
		entry.Deletions = del
	}
}

func parseNumstatPath(raw string) (newPath string, oldPath string) {
	if strings.Contains(raw, " => ") {
		if lbrace := strings.Index(raw, "{"); lbrace >= 0 {
			if rbrace := strings.Index(raw[lbrace:], "}"); rbrace > 0 {
				prefix := raw[:lbrace]
				inner := raw[lbrace+1 : lbrace+rbrace]
				suffix := raw[lbrace+rbrace+1:]
				if oldSeg, newSeg, ok := strings.Cut(inner, " => "); ok {
					oldFull := filepath.ToSlash(filepath.Clean(prefix + oldSeg + suffix))
					newFull := filepath.ToSlash(filepath.Clean(prefix + newSeg + suffix))
					return newFull, oldFull
				}
			}
		}
		if left, right, ok := strings.Cut(raw, " => "); ok {
			return filepath.ToSlash(strings.TrimSpace(right)), filepath.ToSlash(strings.TrimSpace(left))
		}
	}
	return filepath.ToSlash(strings.TrimSpace(raw)), ""
}

func ensureFileStat(m map[string]*schema.GitDiffFileStat, path string) *schema.GitDiffFileStat {
	if existing, ok := m[path]; ok {
		return existing
	}
	st := &schema.GitDiffFileStat{
		Path:   path,
		Status: "M",
	}
	m[path] = st
	return st
}

func normalizeGitStatusCode(raw string) string {
	if raw == "" {
		return "M"
	}
	switch raw[0] {
	case 'A':
		return "A"
	case 'D':
		return "D"
	case 'R':
		return "R"
	case '?':
		return "?"
	default:
		return "M"
	}
}

func formatGitDiffSummary(fileCount, additions, deletions int) string {
	if fileCount == 0 {
		return ""
	}
	fileWord := "files"
	if fileCount == 1 {
		fileWord = "file"
	}
	return fmt.Sprintf("%d %s changed, %d insertions(+), %d deletions(-)", fileCount, fileWord, additions, deletions)
}

func validateGitBaseRef(ref string) error {
	if ref == "" {
		return nil
	}
	if strings.HasPrefix(ref, "-") ||
		strings.Contains(ref, "..") ||
		strings.Contains(ref, ":") ||
		strings.Contains(ref, "@{") ||
		strings.ContainsAny(ref, " \t\r\n\x00\\") ||
		!safeGitBaseRefRe.MatchString(ref) {
		return fmt.Errorf("%w: invalid base ref %q", contract.ErrInvalidInput, ref)
	}
	return nil
}

func validateGitDiffPath(workspaceRoot, relPath string) (cleanSlash string, absTarget string, exists bool, err error) {
	cleaned, cleanSlash, err := normalizeGitRelPath(relPath)
	if err != nil {
		return "", "", false, err
	}

	rootReal, err := canonicalPath(workspaceRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", false, fmt.Errorf("%w: workspace root does not exist", contract.ErrNotFound)
		}
		return "", "", false, err
	}

	candidate := filepath.Join(rootReal, cleaned)
	if _, lstatErr := os.Lstat(candidate); lstatErr == nil {
		rel, targetReal, confErr := verifyConfinedPath(rootReal, candidate, relPath)
		if confErr != nil {
			return "", "", false, confErr
		}
		return rel, targetReal, true, nil
	} else if !errors.Is(lstatErr, os.ErrNotExist) {
		return "", "", false, lstatErr
	}

	if ancErr := verifyMissingPathAncestor(rootReal, candidate, relPath); ancErr != nil {
		return "", "", false, ancErr
	}
	return cleanSlash, candidate, false, nil
}

func normalizeGitRelPath(relPath string) (cleaned string, cleanSlash string, err error) {
	raw := strings.TrimSpace(relPath)
	if raw == "" || strings.ContainsRune(raw, '\x00') {
		return "", "", fmt.Errorf("%w: path is required", contract.ErrInvalidInput)
	}
	if strings.HasPrefix(raw, "-") {
		return "", "", fmt.Errorf("%w: path must not start with '-'", contract.ErrInvalidInput)
	}
	if filepath.IsAbs(raw) {
		return "", "", fmt.Errorf("%w: %s", contract.ErrPathOutsideWorkspace, relPath)
	}

	normalized := strings.ReplaceAll(raw, "\\", "/")
	cleaned = filepath.Clean(filepath.FromSlash(normalized))
	if cleaned == "." || cleaned == "" {
		return "", "", fmt.Errorf("%w: path must reference a file", contract.ErrInvalidInput)
	}
	if isOutsideRel(cleaned) {
		return "", "", fmt.Errorf("%w: %s", contract.ErrPathOutsideWorkspace, relPath)
	}
	cleanSlash = filepath.ToSlash(cleaned)
	if strings.HasPrefix(cleanSlash, "-") {
		return "", "", fmt.Errorf("%w: path must not start with '-'", contract.ErrInvalidInput)
	}
	return cleaned, cleanSlash, nil
}

func verifyConfinedPath(rootReal, candidate, relPath string) (string, string, error) {
	targetReal, err := canonicalPath(candidate)
	if err != nil {
		return "", "", fmt.Errorf("%w: %s", contract.ErrPathOutsideWorkspace, relPath)
	}
	rel, err := filepath.Rel(rootReal, targetReal)
	if err != nil || isOutsideRel(rel) {
		return "", "", fmt.Errorf("%w: %s", contract.ErrPathOutsideWorkspace, relPath)
	}
	return filepath.ToSlash(rel), targetReal, nil
}

func verifyMissingPathAncestor(rootReal, candidate, relPath string) error {
	cur := filepath.Dir(candidate)
	for {
		if _, stErr := os.Lstat(cur); stErr == nil {
			_, _, err := verifyConfinedPath(rootReal, cur, relPath)
			return err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return fmt.Errorf("%w: %s", contract.ErrPathOutsideWorkspace, relPath)
		}
		cur = parent
	}
}

func buildUntrackedFileDiff(cleanSlash, absPath, baseRef string) (resp schema.GitFileDiffResponse, err error) {
	info, err := os.Stat(absPath)
	if err != nil {
		return schema.GitFileDiffResponse{}, err
	}
	if !info.Mode().IsRegular() {
		return schema.GitFileDiffResponse{}, fmt.Errorf("%w: %s is not a regular file", contract.ErrInvalidInput, cleanSlash)
	}

	f, err := os.Open(absPath)
	if err != nil {
		return schema.GitFileDiffResponse{}, err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	data, err := io.ReadAll(io.LimitReader(f, maxFileDiffBytes+1))
	if err != nil {
		return schema.GitFileDiffResponse{}, err
	}

	sniffLen := len(data)
	if sniffLen > binarySniffBytes {
		sniffLen = binarySniffBytes
	}
	if bytes.IndexByte(data[:sniffLen], 0) >= 0 {
		return schema.GitFileDiffResponse{
			Path:    cleanSlash,
			BaseRef: baseRef,
			Status:  "?",
			Binary:  true,
			Diff:    "",
		}, nil
	}

	truncated := len(data) > maxFileDiffBytes
	if truncated {
		data = data[:maxFileDiffBytes]
	}

	text := string(data)
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	var b strings.Builder
	fmt.Fprintf(&b, "--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", cleanSlash, len(lines))
	writtenLines := 3
	additions := 0
	for _, line := range lines {
		if writtenLines >= maxFileDiffLines || b.Len()+len(line)+2 > maxFileDiffBytes {
			truncated = true
			break
		}
		b.WriteByte('+')
		b.WriteString(line)
		b.WriteByte('\n')
		writtenLines++
		additions++
	}

	return schema.GitFileDiffResponse{
		Path:      cleanSlash,
		BaseRef:   baseRef,
		Status:    "?",
		Additions: additions,
		Deletions: 0,
		Binary:    false,
		Truncated: truncated,
		Diff:      b.String(),
	}, nil
}

func parseUnifiedFileDiff(cleanSlash, baseRef, rawDiff string) schema.GitFileDiffResponse {
	if strings.TrimSpace(rawDiff) == "" {
		return schema.GitFileDiffResponse{
			Path:    cleanSlash,
			BaseRef: baseRef,
			Status:  "unchanged",
			Diff:    "",
		}
	}

	if isBinaryGitDiff(rawDiff) {
		return schema.GitFileDiffResponse{
			Path:    cleanSlash,
			BaseRef: baseRef,
			Status:  detectUnifiedDiffStatus(rawDiff),
			Binary:  true,
			Diff:    "",
		}
	}

	truncated := false
	if len(rawDiff) > maxFileDiffBytes {
		rawDiff = rawDiff[:maxFileDiffBytes]
		if idx := strings.LastIndex(rawDiff, "\n"); idx > 0 {
			rawDiff = rawDiff[:idx+1]
		}
		truncated = true
	}

	lines := strings.Split(rawDiff, "\n")
	if len(lines) > maxFileDiffLines {
		lines = lines[:maxFileDiffLines]
		rawDiff = strings.Join(lines, "\n") + "\n"
		truncated = true
	}

	additions := 0
	deletions := 0
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			additions++
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			deletions++
		}
	}

	return schema.GitFileDiffResponse{
		Path:      cleanSlash,
		BaseRef:   baseRef,
		Status:    detectUnifiedDiffStatus(rawDiff),
		Additions: additions,
		Deletions: deletions,
		Binary:    false,
		Truncated: truncated,
		Diff:      rawDiff,
	}
}

func isBinaryGitDiff(raw string) bool {
	return (strings.Contains(raw, "Binary files ") && strings.Contains(raw, " differ")) ||
		strings.Contains(raw, "GIT binary patch") ||
		strings.IndexByte(raw, 0) >= 0
}

func detectUnifiedDiffStatus(raw string) string {
	switch {
	case strings.Contains(raw, "\nnew file mode ") || strings.Contains(raw, "\n--- /dev/null\n"):
		return "A"
	case strings.Contains(raw, "\ndeleted file mode ") || strings.Contains(raw, "\n+++ /dev/null\n"):
		return "D"
	case strings.Contains(raw, "\nrename from "):
		return "R"
	default:
		return "M"
	}
}
