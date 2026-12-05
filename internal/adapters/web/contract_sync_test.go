package web_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"guard/internal/adapters/web/contract/schema"
)

func parseTSConstStringArray(t *testing.T, tsSource, constName string) []string {
	t.Helper()
	blockRe := regexp.MustCompile(`(?s)export\s+const\s+` + regexp.QuoteMeta(constName) + `\s*=\s*\[(.*?)\]\s*as\s+const`)
	m := blockRe.FindStringSubmatch(tsSource)
	if len(m) < 2 {
		t.Fatalf("failed to locate TS const array %q in schema.ts", constName)
	}
	itemRe := regexp.MustCompile(`'([^']+)'`)
	matches := itemRe.FindAllStringSubmatch(m[1], -1)
	if len(matches) == 0 {
		t.Fatalf("no string literals parsed from TS const array %q", constName)
	}
	out := make([]string, 0, len(matches))
	for _, item := range matches {
		out = append(out, item[1])
	}
	return out
}

func readFrontendSchemaTS(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "..", "web", "src", "contract", "schema.ts")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read frontend contract %s: %v", path, err)
	}
	return string(raw)
}

func assertExactStringSlice(t *testing.T, name string, goVals, tsVals []string) {
	t.Helper()
	if len(goVals) != len(tsVals) {
		t.Fatalf("%s length mismatch: Go=%v (%d), TS=%v (%d)", name, goVals, len(goVals), tsVals, len(tsVals))
	}
	seen := make(map[string]bool, len(goVals))
	for i := range goVals {
		if seen[goVals[i]] {
			t.Errorf("%s duplicate value in Go contract: %q", name, goVals[i])
		}
		seen[goVals[i]] = true
		if goVals[i] != tsVals[i] {
			t.Errorf("%s[%d] mismatch: Go=%q, TS=%q", name, i, goVals[i], tsVals[i])
		}
	}
}

// TC-SYNC-01: Go schema.AllErrorCodes() <-> TS ERROR_CODES 1:1 sync.
func TestContractSync_ErrorCodes(t *testing.T) {
	tsSource := readFrontendSchemaTS(t)
	tsCodes := parseTSConstStringArray(t, tsSource, "ERROR_CODES")

	goEnum := schema.AllErrorCodes()
	goCodes := make([]string, len(goEnum))
	for i, c := range goEnum {
		goCodes[i] = string(c)
	}
	assertExactStringSlice(t, "ErrorCode", goCodes, tsCodes)
}

// TC-SYNC-02: Go schema.AllSSEEventTypes() <-> TS SSE_EVENT_TYPES 1:1 sync.
func TestContractSync_SSEEventTypes(t *testing.T) {
	tsSource := readFrontendSchemaTS(t)
	tsEvents := parseTSConstStringArray(t, tsSource, "SSE_EVENT_TYPES")

	goEnum := schema.AllSSEEventTypes()
	goEvents := make([]string, len(goEnum))
	for i, ev := range goEnum {
		goEvents[i] = string(ev)
	}
	assertExactStringSlice(t, "SSEEventType", goEvents, tsEvents)
}
