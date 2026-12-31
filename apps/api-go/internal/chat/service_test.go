package chat

import (
	"context"
	"errors"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
	"strings"
	"testing"
	"time"
)

type fakeDeps struct {
	runs, persisted int
	toolNames       []string
	results         []Completion
}

func (f *fakeDeps) Validate(context.Context, TurnRequest) (string, string, bool, error) {
	return "fake", "model", true, nil
}
func (f *fakeDeps) Prepare(context.Context, TurnRequest) (Prepared, error) {
	return Prepared{User: Entry{ID: "u"}, Messages: []Object{{"role": "user", "content": "hi"}}}, nil
}
func (f *fakeDeps) Complete(_ context.Context, _ []Object, _ string, _ bool, _ int, _ string, _ func(string, Object)) (Completion, error) {
	r := f.results[f.runs]
	f.runs++
	return r, nil
}
func (f *fakeDeps) Execute(_ context.Context, _ TurnRequest, name string, _ Object) ToolResult {
	f.toolNames = append(f.toolNames, name)
	return ToolResult{OK: true, Content: "result"}
}
func (f *fakeDeps) Persist(context.Context, TurnRequest, Entry) error { f.persisted++; return nil }
func TestServiceReadAndRespond(t *testing.T) {
	f := &fakeDeps{results: []Completion{{Calls: []Call{{ID: "1", Name: "read_file", Arguments: `{"path":"files/a.txt"}`}}}, {Content: "Respuesta"}}}
	r, e := (Service{f}).Run(context.Background(), TurnRequest{Area: "a"}, nil)
	if e != nil || r.Content != "Respuesta" || f.persisted != 1 || f.runs != 2 || len(f.toolNames) != 1 {
		t.Fatalf("%+v %v %+v", r, e, f)
	}
}
func TestServiceRejectsTraversal(t *testing.T) {
	f := &fakeDeps{results: []Completion{{Calls: []Call{{ID: "1", Name: "read_file", Arguments: `{"path":"files/../secret"}`}}}, {Content: "No acceso"}}}
	_, e := (Service{f}).Run(context.Background(), TurnRequest{Area: "a"}, nil)
	if e != nil || len(f.toolNames) != 0 {
		t.Fatalf("%v %+v", e, f)
	}
}
func TestPromptOrdering(t *testing.T) {
	p := BuildSystemPrompt("tools", time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC), ProjectPrompt{ProjectName: "Test", Rules: "rule"}, PromptSections{FileIndex: "x"}, false)
	if !strings.Contains(p, "miércoles, 30 de diciembre de 2026") || strings.Index(p, PromptDynamicMarker) > strings.Index(p, "## Reglas") {
		t.Fatal("prompt ordering")
	}
}

type cancelledDeps struct {
	fakeDeps
	cancel context.CancelFunc
}

func (f *cancelledDeps) Complete(ctx context.Context, _ []Object, _ string, _ bool, _ int, _ string, emit func(string, Object)) (Completion, error) {
	emit("delta", Object{"text": "Respuesta parcial"})
	f.cancel()
	return Completion{}, ctx.Err()
}
func TestCancelledTurn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := &cancelledDeps{cancel: cancel}
	r, e := (Service{f}).Run(ctx, TurnRequest{Area: "a"}, nil)
	if e != nil || !r.Stopped || r.Content != "Respuesta parcial" || f.persisted != 1 {
		t.Fatalf("%+v %v %d", r, e, f.persisted)
	}
}

type retryDeps struct{ fakeDeps }

func (f *retryDeps) Complete(_ context.Context, _ []Object, mode string, _ bool, _ int, _ string, _ func(string, Object)) (Completion, error) {
	f.runs++
	if f.runs == 1 {
		return Completion{}, &llm.Error{Kind: "tools_unsupported", Status: 400}
	}
	if mode != "text" {
		return Completion{}, errors.New("expected text fallback")
	}
	return Completion{Content: "Respuesta"}, nil
}
func TestFallbackPersistsOnce(t *testing.T) {
	f := &retryDeps{}
	r, e := (Service{f}).Run(context.Background(), TurnRequest{Area: "a"}, nil)
	if e != nil || f.runs != 2 || f.persisted != 1 || r.Mode != "text" || !strings.Contains(strings.Join(r.Warnings, ","), "switched_to_text_mode") {
		t.Fatalf("%+v %v %+v", r, e, f)
	}
}
