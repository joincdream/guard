package core

import "strings"

// NormalizedPath는 워크스페이스 루트 기준으로 정규화된 경로 결과를 담는 DTO입니다.
type NormalizedPath struct {
	Raw         string // 도구/명령어로부터 전달받은 원본 경로
	Relative    string // 워크스페이스 기준 slash 정규화 상대 경로 (외부 경로이면 빈 문자열)
	Canonical   string // 심볼릭 링크가 해소된 절대 경로 (외부 경로 fallback 용도)
	InWorkspace bool   // 워크스페이스 내부 경로 여부 (rel != ".." && !strings.HasPrefix(rel, "../"))
}

// MatchTarget은 패턴 매칭에 사용할 최종 경로 문자열을 반환합니다.
// 워크스페이스 내부 경로면 Relative를 우선 반환하고, 외부 경로면 Canonical(없으면 Raw)을 반환합니다.
func (n NormalizedPath) MatchTarget() string {
	if n.InWorkspace && strings.TrimSpace(n.Relative) != "" {
		return n.Relative
	}
	if strings.TrimSpace(n.Canonical) != "" {
		return n.Canonical
	}
	return n.Raw
}

// PathNormalizer는 원시 파일 경로를 워크스페이스 기준 상대 경로로 정규화하는 인터페이스입니다.
// 파일시스템(filepath.EvalSymlinks 등) 의존 구현은 어댑터 계층에 둡니다.
type PathNormalizer interface {
	Normalize(targetPath string) NormalizedPath
}
