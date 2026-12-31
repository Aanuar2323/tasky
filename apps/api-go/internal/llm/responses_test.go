package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestResponsesBodyUsesInstructionsAndNoStorage(t *testing.T) {
	body := BuildResponsesBody("model", []map[string]any{{"role": "system", "content": "instructions"}, {"role": "user", "content": "hello"}}, nil, "", nil)
	if body["instructions"] != "instructions" || body["store"] != false || body["stream"] != true {
		t.Fatalf("body=%+v", body)
	}
	input, ok := body["input"].([]map[string]any)
	if !ok || len(input) != 1 || input[0]["role"] != "user" {
		t.Fatalf("body=%+v", body)
	}
	if _, ok := body["temperature"]; ok {
		t.Fatal("unexpected temperature")
	}
}
func TestResponsesRequiresCompletedAndCollectsToolArguments(t *testing.T) {
	events := []string{}
	stream := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hola\"}\n\ndata: {\"type\":\"response.output_item.added\",\"output_index\":1,\"item\":{\"type\":\"function_call\",\"name\":\"read\",\"call_id\":\"c1\"}}\n\ndata: {\"type\":\"response.function_call_arguments.delta\",\"output_index\":1,\"delta\":\"{}\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"model\":\"x\"}}\n\n"
	out, err := ReadResponsesStream(strings.NewReader(stream), func(e Event) { events = append(events, e.Type) })
	if err != nil || out.Content != "hola" || len(out.ToolCalls) != 1 || out.ToolCalls[0].Arguments != "{}" || out.ToolCalls[0].ID != "c1" || len(events) != 2 {
		t.Fatalf("out=%+v err=%v events=%v", out, err, events)
	}
	_, err = ReadResponsesStream(strings.NewReader("data: {\"type\":\"response.output_text.delta\",\"delta\":\"x\"}\n\n"), nil)
	if e, ok := err.(*Error); !ok || e.Kind != "interrupted" {
		t.Fatalf("err=%v", err)
	}
}

func TestCompletedFallbackIncludesAllCalls(t *testing.T) {
	s := `data: {"type":"response.completed","response":{"output":[{"type":"function_call","call_id":"a","name":"one","arguments":"{}"},{"type":"function_call","call_id":"b","name":"two","arguments":"{}"}]}}` + "\n\n"
	out, err := ReadResponsesStream(strings.NewReader(s), nil)
	if err != nil || len(out.ToolCalls) != 2 || out.ToolCalls[1].ID != "b" {
		t.Fatalf("%+v %v", out, err)
	}
}
func TestResponsesTransportSendsPrivateStreamingRequest(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer fake-token" {
			t.Errorf("request path=%s auth=%s", r.URL.Path, r.Header.Get("Authorization"))
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["store"] != false || body["stream"] != true {
			t.Error(body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\ndata: {\"type\":\"response.completed\"}\n\n"))
	}))
	defer s.Close()
	out, err := ResponsesCompletion(context.Background(), s.Client(), s.URL+"/v1", "fake-token", Request{Target: Target{Model: "test"}}, nil)
	if err != nil || out.Content != "ok" {
		t.Fatalf("%+v %v", out, err)
	}
	if _, err := ResponsesCompletion(context.Background(), s.Client(), "https://evil.example/v1", "fake-token", Request{}, nil); err == nil {
		t.Fatal("accepted untrusted endpoint")
	}
}
func TestResponsesRejectsRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect followed") }))
	defer target.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 307) }))
	defer s.Close()
	_, err := ResponsesCompletion(context.Background(), s.Client(), s.URL, "fake-token", Request{}, nil)
	if err == nil {
		t.Fatal("expected error")
	}
}
func TestResponsesRejectsNonEventContentType(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"type":"response.completed"}`)
	}))
	defer s.Close()
	_, err := ResponsesCompletion(context.Background(), s.Client(), s.URL, "fake", Request{}, nil)
	e, ok := err.(*Error)
	if !ok || e.Kind != "bad_gateway" {
		t.Fatalf("err %v", err)
	}
}
func TestResponsesNormalizesKnownNamespaceNamesOnly(t *testing.T) {
	s := "data: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"function_call\",\"name\":\"tasky__read\",\"call_id\":\"id\"}}\n\ndata: {\"type\":\"response.completed\"}\n\n"
	out, err := readResponsesStreamWithTools(strings.NewReader(s), nil, []string{"read"})
	if err != nil || len(out.ToolCalls) != 1 || out.ToolCalls[0].Name != "read" {
		t.Fatalf("%+v %v", out, err)
	}
	out, err = readResponsesStreamWithTools(strings.NewReader(s), nil, []string{"other"})
	if err != nil || out.ToolCalls[0].Name != "tasky__read" {
		t.Fatalf("%+v %v", out, err)
	}
}
func TestResponsesIdleTimeout(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(250 * time.Millisecond):
		}
	}))
	defer s.Close()
	_, err := responsesAttempt(context.Background(), s.Client(), s.URL, "fake", Request{}, nil, 20*time.Millisecond)
	e, ok := err.(*Error)
	if !ok || e.Kind != "timeout" || !e.Retriable {
		t.Fatalf("%v", err)
	}
}
func TestResponsesIdleTimerRenewedByChunks(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < 8; i++ {
			fmt.Fprint(w, ": heartbeat\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(15 * time.Millisecond)
		}
		fmt.Fprint(w, "data: {\"type\":\"response.completed\"}\n\n")
	}))
	defer s.Close()
	out, err := responsesAttempt(context.Background(), s.Client(), s.URL, "fake", Request{}, nil, 60*time.Millisecond)
	if err != nil || out.FinishReason != "stop" {
		t.Fatalf("%+v %v", out, err)
	}
}
