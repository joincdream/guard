package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/adapters/web/internal/service"
)

func assertAG22Step1(t *testing.T, s1 schema.PipelineStageNode, t1 time.Time) {
	t.Helper()
	if s1.IncomingArtifact != nil {
		t.Errorf("step #1 must have nil IncomingArtifact, got %+v", s1.IncomingArtifact)
	}
	if s1.OutgoingArtifact == nil || s1.OutgoingArtifact.MessageID != "m1" || s1.OutgoingArtifact.Direction != "outgoing" {
		t.Fatalf("step #1 OutgoingArtifact mismatch: %+v", s1.OutgoingArtifact)
	}
	if s1.Artifact == nil || s1.Artifact.MessageID != "m1" || s1.Artifact.Direction != "outgoing" {
		t.Errorf("step #1 legacy Artifact compat mismatch: %+v", s1.Artifact)
	}
	if s1.OutgoingArtifact.CreatedAt == nil || !s1.OutgoingArtifact.CreatedAt.Equal(t1) {
		t.Errorf("step #1 CreatedAt want %v, got %v", t1, s1.OutgoingArtifact.CreatedAt)
	}
	if !utf8.ValidString(s1.OutgoingArtifact.Payload) {
		t.Errorf("step #1 Payload contains invalid UTF-8 after truncation")
	}
	if rc := utf8.RuneCountInString(s1.OutgoingArtifact.Payload); rc > 16000 || rc < 15990 {
		t.Errorf("step #1 Payload rune count want ~16000 (<=16000), got %d", rc)
	}
	if strings.HasPrefix(s1.OutgoingArtifact.Payload, " ") || strings.HasSuffix(s1.OutgoingArtifact.Payload, " ") {
		t.Errorf("step #1 Payload was not TrimSpace'd")
	}
}

func assertAG22Step2(t *testing.T, s2 schema.PipelineStageNode, origCriteria, origCmds []string) {
	t.Helper()
	if s2.IncomingArtifact == nil || s2.IncomingArtifact.MessageID != "m1" || s2.IncomingArtifact.Direction != "incoming" {
		t.Fatalf("step #2 IncomingArtifact mismatch: %+v", s2.IncomingArtifact)
	}
	if s2.OutgoingArtifact == nil || s2.OutgoingArtifact.MessageID != "m2" || s2.OutgoingArtifact.Direction != "outgoing" {
		t.Fatalf("step #2 OutgoingArtifact mismatch: %+v", s2.OutgoingArtifact)
	}
	if s2.Artifact == nil || s2.Artifact.MessageID != "m2" || s2.Artifact.Direction != "outgoing" {
		t.Errorf("step #2 legacy Artifact must match OutgoingArtifact m2, got %+v", s2.Artifact)
	}
	if s2.OutgoingArtifact.Payload != "## Summary\nDone" {
		t.Errorf("step #2 Payload trim mismatch: %q", s2.OutgoingArtifact.Payload)
	}
	assertAG22Step2DetailsDeepCopy(t, s2, origCriteria, origCmds)
}

func assertAG22Step2DetailsDeepCopy(t *testing.T, s2 schema.PipelineStageNode, origCriteria, origCmds []string) {
	t.Helper()
	if s2.IncomingArtifact.Details == nil || s2.IncomingArtifact.Details.Goal != "Stage I/O view" {
		t.Errorf("step #2 IncomingArtifact Details missing: %+v", s2.IncomingArtifact.Details)
	}
	if s2.OutgoingArtifact.Details == nil || s2.OutgoingArtifact.Details.ChangesSummary != "Implemented all" {
		t.Errorf("step #2 OutgoingArtifact Details missing: %+v", s2.OutgoingArtifact.Details)
	}
	s2.IncomingArtifact.Details.AcceptanceCriteria[0] = "MUTATED"
	if origCriteria[0] != "AC-1" {
		t.Errorf("Details.AcceptanceCriteria was shallow-copied and mutated source slice!")
	}
	s2.OutgoingArtifact.Details.TestCommands[0] = "MUTATED"
	if origCmds[0] != "go test ./..." {
		t.Errorf("Details.TestCommands was shallow-copied and mutated source slice!")
	}
}

func assertAG22Step3(t *testing.T, s3 schema.PipelineStageNode) {
	t.Helper()
	if s3.IncomingArtifact == nil || s3.IncomingArtifact.MessageID != "m2" || s3.IncomingArtifact.Direction != "incoming" {
		t.Fatalf("step #3 IncomingArtifact mismatch: %+v", s3.IncomingArtifact)
	}
	if s3.OutgoingArtifact != nil {
		t.Errorf("step #3 must have nil OutgoingArtifact, got %+v", s3.OutgoingArtifact)
	}
	if s3.Artifact == nil || s3.Artifact.MessageID != "m2" || s3.Artifact.Direction != "incoming" {
		t.Errorf("step #3 legacy Artifact must match IncomingArtifact m2, got %+v", s3.Artifact)
	}
}

// TestAG22_PipelineBuilder_DualArtifacts_DetailsDeepCopy_And_PayloadRuneCap verifies
// IncomingArtifact/OutgoingArtifact population across step types, backward-compat Artifact,
// Details deep-copy isolation, 16,000-rune UTF-8 safe payload truncation, and CreatedAt.
func TestAG22_PipelineBuilder_DualArtifacts_DetailsDeepCopy_And_PayloadRuneCap(t *testing.T) {
	t1 := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 23, 2, 0, 0, 0, time.UTC)

	origCriteria := []string{"AC-1", "AC-2"}
	origCmds := []string{"go test ./..."}
	msgs := []schema.Message{
		{
			ID: "m1", RootID: "r-ag22-dual", Type: "task", Status: "sent",
			From: schema.NodeRef{Mode: "plan", SessionID: "plan-1"}, To: schema.NodeRef{Mode: "dev", SessionID: "dev-1"},
			Summary: "Implement AG-22", Payload: "   " + strings.Repeat("한", 17000) + "   ",
			Details:    &schema.MessageDetails{Goal: "Stage I/O view", AcceptanceCriteria: origCriteria, OutOfScope: []string{"xterm"}},
			References: []string{"https://jira.example.com/browse/AG-22", "AG-22", "doc/task/30_ag22_stage_io_and_live_output_plan.md"},
			Targets:    []string{"web/src/**"}, CreatedAt: t1, UpdatedAt: t1,
		},
		{
			ID: "m2", RootID: "r-ag22-dual", Type: "verify", Status: "pending_approval",
			From: schema.NodeRef{Mode: "dev", SessionID: "dev-1"}, To: schema.NodeRef{Mode: "test", SessionID: "test-1"},
			Summary: "Verify AG-22", Payload: "  \n## Summary\nDone\n  ",
			Details:   &schema.MessageDetails{ChangesSummary: "Implemented all", TestCommands: origCmds, VerificationFocus: []string{"XSS"}},
			CreatedAt: t2, UpdatedAt: t2,
		},
	}

	svc := newAG19Service(contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: msgs}},
	})

	det, err := svc.GetThread(context.Background(), "r-ag22-dual")
	if err != nil {
		t.Fatalf("GetThread failed: %v", err)
	}
	if det.Pipeline == nil || len(det.Pipeline.Stages) != 3 {
		t.Fatalf("expected 3 steps (plan, dev, test), got %+v", det.Pipeline)
	}
	assertAG22Step1(t, det.Pipeline.Stages[0], t1)
	assertAG22Step2(t, det.Pipeline.Stages[1], origCriteria, origCmds)
	assertAG22Step3(t, det.Pipeline.Stages[2])

	// ListThreads (IncludeDetail: false) must omit heavy artifacts
	listResp, err := svc.ListThreads(context.Background(), schema.ThreadFilter{Box: "open"})
	if err != nil || len(listResp.Threads) != 1 || listResp.Threads[0].Pipeline == nil {
		t.Fatalf("unexpected ListThreads result: err=%v resp=%+v", err, listResp)
	}
	for i, st := range listResp.Threads[0].Pipeline.Stages {
		if st.Artifact != nil || st.IncomingArtifact != nil || st.OutgoingArtifact != nil {
			t.Errorf("ListThreads stage[%d] leaked heavy artifacts when IncludeDetail=false: %+v", i, st)
		}
	}
}

func assertSystemLogCategory(t *testing.T, logs []schema.SystemLogEventData, want schema.SystemLogCategory) {
	t.Helper()
	for _, lg := range logs {
		if lg.Category == want {
			return
		}
	}
	t.Errorf("expected SystemLog with category=%q, got %+v", want, logs)
}

func assertAG22SendPromptErrors(t *testing.T, svc contract.SessionService) {
	t.Helper()
	if _, err := svc.SendPrompt(context.Background(), "dev-1", schema.SendSessionPromptRequest{Text: "   \t\n "}); !errors.Is(err, contract.ErrInvalidInput) {
		t.Errorf("empty SendPrompt want ErrInvalidInput, got %v", err)
	}
	if _, err := svc.SendPrompt(context.Background(), "dev-1", schema.SendSessionPromptRequest{Text: strings.Repeat("가", 2001)}); !errors.Is(err, contract.ErrInvalidInput) {
		t.Errorf("2001-rune SendPrompt want ErrInvalidInput, got %v", err)
	}
	if _, err := svc.SendPrompt(context.Background(), "missing", schema.SendSessionPromptRequest{Text: "hello"}); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("missing session SendPrompt want ErrNotFound, got %v", err)
	}
}

// TestAG22_SessionService_GetOutput_And_SendPrompt tests service-layer validation,
// lines clamping, NotFound propagation, SystemLog emission, and SSE Notify.
func TestAG22_SessionService_GetOutput_And_SendPrompt(t *testing.T) {
	var capturedLines int
	var capturedPrompt string
	sessRepo := &mockSessionRepo{
		sessions: []schema.SessionView{{ID: "dev-1", Mode: "DEV", State: schema.SessionStateActive, Workspace: "/ws"}},
		readOutputFn: func(_ context.Context, id string, lines int) (schema.SessionOutputResponse, error) {
			if id != "dev-1" {
				return schema.SessionOutputResponse{}, contract.ErrNotFound
			}
			capturedLines = lines
			return schema.SessionOutputResponse{SessionID: id, Available: true, Lines: []string{"ok"}, CanPrompt: true}, nil
		},
		pushPromptFn: func(_ context.Context, id, prompt string) (bool, string) {
			if id != "dev-1" {
				return false, "not_found"
			}
			capturedPrompt = prompt
			return true, ""
		},
	}
	broker := &spyEventBroker{}
	svc := service.NewSessionService("/ws", sessRepo, &mockHandoffRepo{}, &mockPolicyRepo{}, broker)

	if _, err := svc.GetOutput(context.Background(), "dev-1", 0); err != nil || capturedLines != 20 {
		t.Fatalf("GetOutput(0) want lines=20 nil err, got lines=%d err=%v", capturedLines, err)
	}
	if _, err := svc.GetOutput(context.Background(), "dev-1", 250); err != nil || capturedLines != 100 {
		t.Fatalf("GetOutput(250) want lines=100 nil err, got lines=%d err=%v", capturedLines, err)
	}
	if _, err := svc.GetOutput(context.Background(), "missing", 10); !errors.Is(err, contract.ErrNotFound) {
		t.Errorf("GetOutput(missing) want ErrNotFound, got %v", err)
	}

	assertAG22SendPromptErrors(t, svc)

	exact2000 := strings.Repeat("가", 2000)
	beforeNotifies := broker.notified.Load()
	resp, err := svc.SendPrompt(context.Background(), "dev-1", schema.SendSessionPromptRequest{Text: "  " + exact2000 + "  "})
	if err != nil || !resp.Pushed || resp.SessionID != "dev-1" {
		t.Fatalf("2000-rune SendPrompt mismatch: resp=%+v err=%v", resp, err)
	}
	if capturedPrompt != exact2000 {
		t.Errorf("expected trimmed 2000-rune prompt forwarded, got len=%d", utf8.RuneCountInString(capturedPrompt))
	}
	if broker.notified.Load() <= beforeNotifies {
		t.Errorf("expected events.Notify() to be called on SendPrompt")
	}
	assertSystemLogCategory(t, broker.SystemLogs(), schema.SystemLogCategorySession)
}

// TestAG22_PipelineBuilder_Payload4ByteEmojiRuneBoundary verifies that 16,000-rune payload
// truncation does not split 4-byte UTF-8 emojis or corrupt runes, and checks retry step artifacts.
func TestAG22_PipelineBuilder_Payload4ByteEmojiRuneBoundary(t *testing.T) {
	t1 := time.Date(2026, 12, 23, 3, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	t3 := t2.Add(time.Minute)

	msgs := []schema.Message{
		{
			ID: "m1", RootID: "r-emoji", Type: "task", Status: "sent",
			From: schema.NodeRef{Mode: "plan"}, To: schema.NodeRef{Mode: "dev"},
			Summary: "Emoji task", Payload: strings.Repeat("🚀", 16200), CreatedAt: t1, UpdatedAt: t1,
		},
		{
			ID: "m2", RootID: "r-emoji", Type: "verify", Status: "rejected",
			From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"},
			Summary: "Try 1", RejectReason: "missing edge cases", CreatedAt: t2, UpdatedAt: t2,
		},
		{
			ID: "m3", RootID: "r-emoji", Type: "verify", Status: "sent",
			From: schema.NodeRef{Mode: "dev"}, To: schema.NodeRef{Mode: "test"},
			Summary: "Try 2", CreatedAt: t3, UpdatedAt: t3,
		},
	}

	det := getDetailOrFail(t, contract.VaultRepos{
		Handoffs: &ag19MockHandoffRepo{mockHandoffRepo: mockHandoffRepo{messages: msgs}},
	}, "r-emoji")

	s1 := det.Pipeline.Stages[0]
	if s1.OutgoingArtifact == nil || !utf8.ValidString(s1.OutgoingArtifact.Payload) {
		t.Fatalf("4-byte emoji payload became invalid UTF-8 after truncation")
	}
	if rc := utf8.RuneCountInString(s1.OutgoingArtifact.Payload); rc > 16000 {
		t.Errorf("emoji payload exceeded 16000 runes: got %d", rc)
	}

	s2 := det.Pipeline.Stages[1]
	if s2.IncomingArtifact == nil || s2.IncomingArtifact.MessageID != "m1" {
		t.Errorf("rejected DEV step #2 missing IncomingArtifact m1: %+v", s2.IncomingArtifact)
	}
	if s2.OutgoingArtifact == nil || s2.OutgoingArtifact.MessageID != "m2" || s2.OutgoingArtifact.RejectReason != "missing edge cases" {
		t.Errorf("rejected DEV step #2 OutgoingArtifact mismatch: %+v", s2.OutgoingArtifact)
	}
}
