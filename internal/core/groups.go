package core

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

var (
	ErrUnknownPatternGroup = errors.New("unknown pattern group")
	ErrCyclicPatternGroup  = errors.New("cyclic pattern group reference")
	ErrInvalidGroupName    = errors.New("invalid pattern group name")
)

const defaultMaxGroupDepth = 16

// GroupExpansionError는 정책의 @group 참조 전개 중 발생한 설정 오류 DTO입니다.
type GroupExpansionError struct {
	RuleName  string   // 오류가 발생한 룰 이름 (groups 내부 참조 오류 시 빈 문자열)
	Field     string   // "groups", "patterns", "exclude_patterns"
	GroupName string   // 문제된 그룹 이름 ('@' 제외)
	Chain     []string // 순환 참조 진단 경로 (예: ["a", "b", "a"])
	Err       error    // Sentinel error (errors.Is 호환)
}

func (e *GroupExpansionError) Error() string {
	if e == nil {
		return ""
	}
	var prefix string
	if e.RuleName != "" {
		prefix = fmt.Sprintf("rule %q (%s)", e.RuleName, e.Field)
	} else if e.Field != "" {
		prefix = e.Field
	} else {
		prefix = "policy"
	}

	msg := fmt.Sprintf("%s: group %q: %v", prefix, e.GroupName, e.Err)
	if len(e.Chain) > 0 {
		msg += fmt.Sprintf(" (%s)", strings.Join(e.Chain, " -> "))
	}
	return msg
}

func (e *GroupExpansionError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// GroupExpander는 Policy 내 @<group_name> 참조를 전개하고 유효성을 검증합니다.
type GroupExpander interface {
	Expand(p *Policy) error
}

// DefaultGroupExpander는 DFS 기반 다단계 전개 및 순환 참조 검출을 수행하는 기본 구현체입니다.
type DefaultGroupExpander struct {
	MaxDepth int // 방어적 최대 중첩 깊이 (0이면 기본값 16 적용)
}

// Expand는 p.Groups 이름 유효성 검증 및 각 Rule의 Patterns/ExcludePatterns 전개를 수행합니다.
func (e *DefaultGroupExpander) Expand(p *Policy) error {
	if p == nil {
		return nil
	}

	maxDepth := defaultMaxGroupDepth
	if e != nil && e.MaxDepth > 0 {
		maxDepth = e.MaxDepth
	}

	groupNames := make([]string, 0, len(p.Groups))
	for name := range p.Groups {
		groupNames = append(groupNames, name)
	}
	sort.Strings(groupNames)

	for _, name := range groupNames {
		if !isValidGroupName(name) {
			return &GroupExpansionError{
				Field:     "groups",
				GroupName: name,
				Err:       ErrInvalidGroupName,
			}
		}
	}

	const (
		stateUnvisited = 0
		stateVisiting  = 1
		stateVisited   = 2
	)

	state := make(map[string]int, len(p.Groups))
	resolved := make(map[string][]string, len(p.Groups))

	var resolveGroup func(name string, stack []string, depth int, ruleName string, field string) ([]string, error)
	resolveGroup = func(name string, stack []string, depth int, ruleName string, field string) ([]string, error) {
		items, exists := p.Groups[name]
		if !exists {
			return nil, &GroupExpansionError{
				RuleName:  ruleName,
				Field:     field,
				GroupName: name,
				Err:       ErrUnknownPatternGroup,
			}
		}

		switch state[name] {
		case stateVisited:
			return resolved[name], nil
		case stateVisiting:
			return nil, &GroupExpansionError{
				RuleName:  ruleName,
				Field:     field,
				GroupName: name,
				Chain:     buildCycleChain(stack, name),
				Err:       ErrCyclicPatternGroup,
			}
		}

		if depth > maxDepth {
			chain := make([]string, 0, len(stack)+1)
			chain = append(chain, stack...)
			chain = append(chain, name)
			return nil, &GroupExpansionError{
				RuleName:  ruleName,
				Field:     field,
				GroupName: name,
				Chain:     chain,
				Err:       ErrCyclicPatternGroup,
			}
		}

		state[name] = stateVisiting
		nextStack := make([]string, len(stack)+1)
		copy(nextStack, stack)
		nextStack[len(stack)] = name

		out := make([]string, 0, len(items))
		seen := make(map[string]bool, len(items))
		appendUnique := func(pat string) {
			if !seen[pat] {
				seen[pat] = true
				out = append(out, pat)
			}
		}

		for _, item := range items {
			if refName, ok := parseGroupRef(item); ok {
				sub, err := resolveGroup(refName, nextStack, depth+1, ruleName, field)
				if err != nil {
					return nil, err
				}
				for _, pat := range sub {
					appendUnique(pat)
				}
				continue
			}
			appendUnique(item)
		}

		state[name] = stateVisited
		resolved[name] = out
		return out, nil
	}

	// Pre-validate and expand all defined groups so unused cyclic/unknown group references are caught.
	for _, name := range groupNames {
		if _, err := resolveGroup(name, nil, 0, "", "groups"); err != nil {
			return err
		}
	}

	expandList := func(items []string, ruleName string, field string) ([]string, error) {
		if len(items) == 0 {
			return items, nil
		}
		out := make([]string, 0, len(items))
		seen := make(map[string]bool, len(items))
		appendUnique := func(pat string) {
			if !seen[pat] {
				seen[pat] = true
				out = append(out, pat)
			}
		}

		for _, item := range items {
			if refName, ok := parseGroupRef(item); ok {
				sub, err := resolveGroup(refName, nil, 0, ruleName, field)
				if err != nil {
					return nil, err
				}
				for _, pat := range sub {
					appendUnique(pat)
				}
				continue
			}
			appendUnique(item)
		}
		return out, nil
	}

	for i := range p.Rules {
		expandedPatterns, err := expandList(p.Rules[i].Patterns, p.Rules[i].Name, "patterns")
		if err != nil {
			return err
		}
		expandedExcludes, err := expandList(p.Rules[i].ExcludePatterns, p.Rules[i].Name, "exclude_patterns")
		if err != nil {
			return err
		}
		p.Rules[i].Patterns = expandedPatterns
		p.Rules[i].ExcludePatterns = expandedExcludes
	}

	return nil
}

// ExpandPolicyGroups는 DefaultGroupExpander를 호출하는 편의 함수입니다.
func ExpandPolicyGroups(p *Policy) error {
	return (&DefaultGroupExpander{}).Expand(p)
}

func isValidGroupName(name string) bool {
	if len(name) == 0 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isAlpha && !isDigit && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// parseGroupRef parses "@<group_name>" strictly matching ^@[a-zA-Z0-9_-]+$.
// Literal path patterns starting with "@" such as "@scope/pkg/**" or "@types/**" return ("", false).
func parseGroupRef(pattern string) (string, bool) {
	trimmed := strings.TrimSpace(pattern)
	if !strings.HasPrefix(trimmed, "@") {
		return "", false
	}
	if strings.ContainsAny(trimmed, "/*?") {
		return "", false
	}
	name := trimmed[1:]
	if !isValidGroupName(name) {
		return "", false
	}
	return name, true
}

func buildCycleChain(stack []string, target string) []string {
	start := 0
	for i, s := range stack {
		if s == target {
			start = i
			break
		}
	}
	chain := make([]string, 0, len(stack)-start+1)
	chain = append(chain, stack[start:]...)
	chain = append(chain, target)
	return chain
}
