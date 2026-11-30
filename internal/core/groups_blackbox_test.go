package core_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"guard/internal/core"
)

func TestP1_ExpandPolicyGroups_NilAndNoGroupsCompat(t *testing.T) {
	if err := core.ExpandPolicyGroups(nil); err != nil {
		t.Fatalf("ExpandPolicyGroups(nil) = %v, want nil", err)
	}

	p := &core.Policy{
		Version: "1.0",
		Rules: []core.Rule{
			{
				Name:            "legacy-rule",
				Mode:            core.ModeDev,
				Type:            "read",
				Patterns:        []string{"*_test.go", "internal/**"},
				ExcludePatterns: []string{"doc/**"},
			},
		},
	}
	if err := core.ExpandPolicyGroups(p); err != nil {
		t.Fatalf("ExpandPolicyGroups(no groups) = %v, want nil", err)
	}
	if !reflect.DeepEqual(p.Rules[0].Patterns, []string{"*_test.go", "internal/**"}) {
		t.Errorf("Patterns mutated unexpectedly: %v", p.Rules[0].Patterns)
	}
	if !reflect.DeepEqual(p.Rules[0].ExcludePatterns, []string{"doc/**"}) {
		t.Errorf("ExcludePatterns mutated unexpectedly: %v", p.Rules[0].ExcludePatterns)
	}
}

func TestP1_ExpandPolicyGroups_MultiLevelDiamondDedupAndOrder(t *testing.T) {
	// Diamond DAG: all -> [@b, @c], b -> [@d, "b.go"], c -> [@d, "c.go"], d -> ["d1.go", "d2.go"]
	// Must NOT be misclassified as a cycle, and must preserve order while deduplicating.
	p := &core.Policy{
		Version: "1.0",
		Groups: map[string][]string{
			"d":     {"d1.go", "d2.go"},
			"b":     {"@d", "b.go", "d1.go"},
			"c":     {"@d", "c.go"},
			"all":   {"@b", "@c", "tail.go"},
			"empty": {},
		},
		Rules: []core.Rule{
			{
				Name:            "write-rule",
				Mode:            core.ModeDev,
				Type:            "write",
				Patterns:        []string{"head.go", "@all", "@empty", "b.go"},
				ExcludePatterns: []string{"@c", "d2.go", "extra.go"},
			},
			{
				Name:     "cmd-rule",
				Mode:     core.ModeDev,
				Type:     "command",
				Patterns: []string{"@d"},
			},
		},
	}

	if err := core.ExpandPolicyGroups(p); err != nil {
		t.Fatalf("ExpandPolicyGroups failed on diamond DAG: %v", err)
	}

	wantPatterns := []string{"head.go", "d1.go", "d2.go", "b.go", "c.go", "tail.go"}
	if !reflect.DeepEqual(p.Rules[0].Patterns, wantPatterns) {
		t.Errorf("Patterns = %v, want %v", p.Rules[0].Patterns, wantPatterns)
	}

	wantExclude := []string{"d1.go", "d2.go", "c.go", "extra.go"}
	if !reflect.DeepEqual(p.Rules[0].ExcludePatterns, wantExclude) {
		t.Errorf("ExcludePatterns = %v, want %v", p.Rules[0].ExcludePatterns, wantExclude)
	}

	wantCmd := []string{"d1.go", "d2.go"}
	if !reflect.DeepEqual(p.Rules[1].Patterns, wantCmd) {
		t.Errorf("cmd rule Patterns = %v, want %v", p.Rules[1].Patterns, wantCmd)
	}

	// Idempotency: calling ExpandPolicyGroups a second time produces identical result without error
	if err := core.ExpandPolicyGroups(p); err != nil {
		t.Fatalf("second ExpandPolicyGroups failed: %v", err)
	}
	if !reflect.DeepEqual(p.Rules[0].Patterns, wantPatterns) {
		t.Errorf("second Expand mutated Patterns = %v, want %v", p.Rules[0].Patterns, wantPatterns)
	}
}

func TestP1_ExpandPolicyGroups_LiteralAtPatternsPreserved(t *testing.T) {
	literals := []string{
		"@scope/pkg/**",
		"@types/**",
		"@scope/pkg",
		"@foo*",
		"@foo?",
		"@foo.bar",
		"@",
		"packages/@scope/index.ts",
	}

	p := &core.Policy{
		Version: "1.0",
		Groups: map[string][]string{
			"frontend_libs": {"@scope/pkg/**", "@types/**"},
		},
		Rules: []core.Rule{
			{
				Name:            "literal-at-rule",
				Mode:            core.ModeDev,
				Type:            "write",
				Patterns:        append([]string{"@frontend_libs"}, literals...),
				ExcludePatterns: []string{"@types/**"},
			},
		},
	}

	if err := core.ExpandPolicyGroups(p); err != nil {
		t.Fatalf("ExpandPolicyGroups returned unexpected error for literal @ patterns: %v", err)
	}

	// All literal patterns must remain intact (deduped)
	for _, lit := range literals {
		found := false
		for _, got := range p.Rules[0].Patterns {
			if got == lit {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("literal pattern %q was lost or misinterpreted; got %v", lit, p.Rules[0].Patterns)
		}
	}
	if !reflect.DeepEqual(p.Rules[0].ExcludePatterns, []string{"@types/**"}) {
		t.Errorf("ExcludePatterns = %v, want [@types/**]", p.Rules[0].ExcludePatterns)
	}
}

func TestP1_ExpandPolicyGroups_UnknownGroupErrors(t *testing.T) {
	tests := []struct {
		name      string
		policy    *core.Policy
		wantRule  string
		wantField string
		wantGroup string
	}{
		{
			name: "unknown_in_patterns",
			policy: &core.Policy{
				Version: "1.0",
				Groups:  map[string][]string{"known": {"*.go"}},
				Rules: []core.Rule{
					{Name: "r-patterns", Mode: core.ModeDev, Type: "read", Patterns: []string{"@unknown_group"}},
				},
			},
			wantRule:  "r-patterns",
			wantField: "patterns",
			wantGroup: "unknown_group",
		},
		{
			name: "unknown_in_exclude_patterns",
			policy: &core.Policy{
				Version: "1.0",
				Groups:  map[string][]string{"known": {"*.go"}},
				Rules: []core.Rule{
					{Name: "r-exclude", Mode: core.ModeDev, Type: "read", Patterns: []string{"@known"}, ExcludePatterns: []string{"@missing_ex"}},
				},
			},
			wantRule:  "r-exclude",
			wantField: "exclude_patterns",
			wantGroup: "missing_ex",
		},
		{
			name: "unknown_when_groups_map_is_nil",
			policy: &core.Policy{
				Version: "1.0",
				Rules: []core.Rule{
					{Name: "r-nil-groups", Mode: core.ModeDev, Type: "read", Patterns: []string{"@ghost"}},
				},
			},
			wantRule:  "r-nil-groups",
			wantField: "patterns",
			wantGroup: "ghost",
		},
		{
			name: "unknown_inside_unused_group_definition",
			policy: &core.Policy{
				Version: "1.0",
				Groups: map[string][]string{
					"orphan": {"@nonexistent_nested"},
				},
				Rules: []core.Rule{
					{Name: "r-ok", Mode: core.ModeDev, Type: "read", Patterns: []string{"*.go"}},
				},
			},
			wantRule:  "",
			wantField: "groups",
			wantGroup: "nonexistent_nested",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := core.ExpandPolicyGroups(tc.policy)
			if err == nil {
				t.Fatalf("expected ErrUnknownPatternGroup, got nil")
			}
			if !errors.Is(err, core.ErrUnknownPatternGroup) {
				t.Fatalf("errors.Is(err, ErrUnknownPatternGroup) = false; got %v", err)
			}
			var gErr *core.GroupExpansionError
			if !errors.As(err, &gErr) {
				t.Fatalf("expected *core.GroupExpansionError, got %T", err)
			}
			if gErr.RuleName != tc.wantRule {
				t.Errorf("RuleName = %q, want %q", gErr.RuleName, tc.wantRule)
			}
			if gErr.Field != tc.wantField {
				t.Errorf("Field = %q, want %q", gErr.Field, tc.wantField)
			}
			if gErr.GroupName != tc.wantGroup {
				t.Errorf("GroupName = %q, want %q", gErr.GroupName, tc.wantGroup)
			}
			if gErr.Unwrap() != core.ErrUnknownPatternGroup {
				t.Errorf("Unwrap() = %v, want ErrUnknownPatternGroup", gErr.Unwrap())
			}
			if strings.TrimSpace(gErr.Error()) == "" {
				t.Errorf("Error() returned empty string")
			}
		})
	}
}

func TestP1_ExpandPolicyGroups_CyclicReferences(t *testing.T) {
	tests := []struct {
		name           string
		groups         map[string][]string
		rules          []core.Rule
		wantMinChain   int
		wantCycleNodes []string
	}{
		{
			name:   "self_cycle_a_to_a",
			groups: map[string][]string{"a": {"@a"}},
			rules: []core.Rule{
				{Name: "r-self", Mode: core.ModeDev, Type: "read", Patterns: []string{"@a"}},
			},
			wantMinChain:   2,
			wantCycleNodes: []string{"a"},
		},
		{
			name: "two_node_cycle_a_b_a",
			groups: map[string][]string{
				"a": {"@b"},
				"b": {"@a"},
			},
			rules: []core.Rule{
				{Name: "r-two", Mode: core.ModeDev, Type: "read", Patterns: []string{"@a"}},
			},
			wantMinChain:   3,
			wantCycleNodes: []string{"a", "b"},
		},
		{
			name: "three_node_cycle_a_b_c_a",
			groups: map[string][]string{
				"a": {"@b"},
				"b": {"@c"},
				"c": {"@a"},
			},
			rules: []core.Rule{
				{Name: "r-three", Mode: core.ModeDev, Type: "read", Patterns: []string{"@a"}},
			},
			wantMinChain:   4,
			wantCycleNodes: []string{"a", "b", "c"},
		},
		{
			name: "unused_cycle_in_groups_section",
			groups: map[string][]string{
				"x": {"@y"},
				"y": {"@x"},
			},
			rules: []core.Rule{
				{Name: "r-unrelated", Mode: core.ModeDev, Type: "read", Patterns: []string{"*.go"}},
			},
			wantMinChain:   3,
			wantCycleNodes: []string{"x", "y"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := &core.Policy{
				Version: "1.0",
				Groups:  tc.groups,
				Rules:   tc.rules,
			}
			err := core.ExpandPolicyGroups(p)
			if err == nil {
				t.Fatalf("expected ErrCyclicPatternGroup, got nil")
			}
			if !errors.Is(err, core.ErrCyclicPatternGroup) {
				t.Fatalf("errors.Is(err, ErrCyclicPatternGroup) = false; got %v", err)
			}
			var gErr *core.GroupExpansionError
			if !errors.As(err, &gErr) {
				t.Fatalf("expected *core.GroupExpansionError, got %T", err)
			}
			if len(gErr.Chain) < tc.wantMinChain {
				t.Errorf("Chain = %v (len=%d), want len >= %d", gErr.Chain, len(gErr.Chain), tc.wantMinChain)
			}
			if len(gErr.Chain) >= 2 && gErr.Chain[0] != gErr.Chain[len(gErr.Chain)-1] {
				// Cycle chain should end with a repeated node present earlier in the chain
				last := gErr.Chain[len(gErr.Chain)-1]
				repeated := false
				for _, node := range gErr.Chain[:len(gErr.Chain)-1] {
					if node == last {
						repeated = true
						break
					}
				}
				if !repeated {
					t.Errorf("Chain %v does not close a cycle", gErr.Chain)
				}
			}
			for _, wantNode := range tc.wantCycleNodes {
				found := false
				for _, n := range gErr.Chain {
					if n == wantNode {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("Chain %v missing expected cycle node %q", gErr.Chain, wantNode)
				}
			}
		})
	}
}

func TestP1_ExpandPolicyGroups_InvalidGroupNames(t *testing.T) {
	invalidNames := []string{
		"",
		"bad/name",
		"bad*name",
		"bad?name",
		"bad name",
		"bad.name",
		"@leading_at",
		"한글그룹",
		"bad:name",
		" leading_space",
	}

	for _, bad := range invalidNames {
		t.Run("invalid_"+bad, func(t *testing.T) {
			p := &core.Policy{
				Version: "1.0",
				Groups: map[string][]string{
					bad: {"*.go"},
				},
			}
			err := core.ExpandPolicyGroups(p)
			if err == nil {
				t.Fatalf("expected ErrInvalidGroupName for %q, got nil", bad)
			}
			if !errors.Is(err, core.ErrInvalidGroupName) {
				t.Fatalf("errors.Is(err, ErrInvalidGroupName) = false for %q; got %v", bad, err)
			}
			var gErr *core.GroupExpansionError
			if !errors.As(err, &gErr) {
				t.Fatalf("expected *core.GroupExpansionError, got %T", err)
			}
			if gErr.Field != "groups" {
				t.Errorf("Field = %q, want \"groups\"", gErr.Field)
			}
			if gErr.GroupName != bad {
				t.Errorf("GroupName = %q, want %q", gErr.GroupName, bad)
			}
		})
	}

	// Valid boundary names must succeed
	validNames := []string{"a", "Z", "0", "a_b-c_123", "_lead", "-dash"}
	groups := make(map[string][]string, len(validNames))
	for _, v := range validNames {
		groups[v] = []string{"*.go"}
	}
	if err := core.ExpandPolicyGroups(&core.Policy{Version: "1.0", Groups: groups}); err != nil {
		t.Fatalf("valid group names failed: %v", err)
	}
}

func TestP1_DefaultGroupExpander_MaxDepthLimit(t *testing.T) {
	// Build a linear chain g0 -> @g1 -> @g2 -> @g3 -> @g4 -> "leaf.go" (depth 5)
	groups := map[string][]string{}
	for i := 0; i < 5; i++ {
		if i == 4 {
			groups[fmt.Sprintf("g%d", i)] = []string{"leaf.go"}
		} else {
			groups[fmt.Sprintf("g%d", i)] = []string{fmt.Sprintf("@g%d", i+1)}
		}
	}

	pTooDeep := &core.Policy{
		Version: "1.0",
		Groups:  groups,
		Rules: []core.Rule{
			{Name: "r-deep", Mode: core.ModeDev, Type: "read", Patterns: []string{"@g0"}},
		},
	}

	exp := &core.DefaultGroupExpander{MaxDepth: 3}
	if err := exp.Expand(pTooDeep); err == nil {
		t.Fatalf("expected error when group nesting exceeds MaxDepth=3, got nil")
	}

	// With sufficient MaxDepth, same chain succeeds
	pOK := &core.Policy{
		Version: "1.0",
		Groups:  groups,
		Rules: []core.Rule{
			{Name: "r-deep", Mode: core.ModeDev, Type: "read", Patterns: []string{"@g0"}},
		},
	}
	expOK := &core.DefaultGroupExpander{MaxDepth: 10}
	if err := expOK.Expand(pOK); err != nil {
		t.Fatalf("expected success with MaxDepth=10, got %v", err)
	}
	if !reflect.DeepEqual(pOK.Rules[0].Patterns, []string{"leaf.go"}) {
		t.Errorf("Patterns = %v, want [leaf.go]", pOK.Rules[0].Patterns)
	}
}
