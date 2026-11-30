package hook

import (
	"path/filepath"
	"strings"

	"guard/internal/core"
)

// FSPathNormalizer는 OS 파일시스템 기반으로 심볼릭 링크와 미생성 신규 파일 경로를 해석하는
// core.PathNormalizer 구현체입니다.
type FSPathNormalizer struct {
	rawRoot       string                       // filepath.Clean 적용된 원본 워크스페이스 루트
	canonicalRoot string                       // EvalSymlinks 적용된 물리 워크스페이스 루트
	evalSymlinks  func(string) (string, error) // 테스트 주입용 (기본값: filepath.EvalSymlinks)
}

// NewFSPathNormalizer는 주어진 워크스페이스 루트 기준으로 정규화기를 생성합니다.
func NewFSPathNormalizer(workspaceRoot string) *FSPathNormalizer {
	ws := strings.TrimSpace(workspaceRoot)
	if ws == "" {
		return &FSPathNormalizer{
			evalSymlinks: filepath.EvalSymlinks,
		}
	}

	rawRoot := filepath.Clean(ws)
	if abs, err := filepath.Abs(rawRoot); err == nil {
		rawRoot = filepath.Clean(abs)
	}
	canonicalRoot := resolveWithNearestExistingAncestor(rawRoot, filepath.EvalSymlinks)

	return &FSPathNormalizer{
		rawRoot:       rawRoot,
		canonicalRoot: canonicalRoot,
		evalSymlinks:  filepath.EvalSymlinks,
	}
}

// Normalize는 입력 경로를 워크스페이스 기준 상대 경로로 정규화합니다.
func (n *FSPathNormalizer) Normalize(targetPath string) core.NormalizedPath {
	cleanedInput := strings.Trim(strings.TrimSpace(targetPath), `"'`)
	if cleanedInput == "" {
		return core.NormalizedPath{Raw: targetPath}
	}

	evalFn := filepath.EvalSymlinks
	if n != nil && n.evalSymlinks != nil {
		evalFn = n.evalSymlinks
	}

	if n == nil || strings.TrimSpace(n.canonicalRoot) == "" {
		resolved := resolveWithNearestExistingAncestor(filepath.Clean(cleanedInput), evalFn)
		return core.NormalizedPath{
			Raw:         targetPath,
			Canonical:   filepath.ToSlash(resolved),
			InWorkspace: false,
		}
	}

	candidate := cleanedInput
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(n.rawRoot, candidate)
	} else {
		candidate = filepath.Clean(candidate)
	}

	resolved := resolveWithNearestExistingAncestor(candidate, evalFn)
	canonical := filepath.ToSlash(resolved)

	rel, err := filepath.Rel(n.canonicalRoot, resolved)
	if err != nil {
		return core.NormalizedPath{
			Raw:         targetPath,
			Canonical:   canonical,
			InWorkspace: false,
		}
	}

	slashRel := filepath.ToSlash(rel)
	if slashRel == ".." || strings.HasPrefix(slashRel, "../") {
		return core.NormalizedPath{
			Raw:         targetPath,
			Canonical:   canonical,
			InWorkspace: false,
		}
	}

	return core.NormalizedPath{
		Raw:         targetPath,
		Relative:    slashRel,
		Canonical:   canonical,
		InWorkspace: true,
	}
}

func resolveWithNearestExistingAncestor(p string, evalSymlinks func(string) (string, error)) string {
	cleaned := filepath.Clean(p)
	if evalSymlinks == nil {
		return cleaned
	}
	if resolved, err := evalSymlinks(cleaned); err == nil {
		return filepath.Clean(resolved)
	}

	cur := cleaned
	var missing []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		missing = append(missing, filepath.Base(cur))
		cur = parent

		if resolved, err := evalSymlinks(cur); err == nil {
			out := filepath.Clean(resolved)
			for i := len(missing) - 1; i >= 0; i-- {
				out = filepath.Join(out, missing[i])
			}
			return filepath.Clean(out)
		}
	}

	return cleaned
}
