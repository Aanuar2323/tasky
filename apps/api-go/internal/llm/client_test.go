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

func TestCompleteOpenRouter(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("X-Title") != "Tasky" {
			t.Errorf("unexpected request: %v %v", r.URL, r.Header)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "test-model" || body["stream"] != false {
			t.Errorf("bad body: %v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"model":"test-model","choices":[{"message":{"content":"hello"},"finish_reason":"stop"}]}`))
	}))
	defer s.Close()
	out, err := (&Client{}).Complete(context.Background(), Request{Target: Target{Provider: "openrouter", BaseURL: s.URL, APIKey: "secret", Model: "test-model"}, Messages: []map[string]any{{"role": "user", "content": "hello"}}})
	if err != nil || out.Content != "hello" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestStreamHidesSplitThinkTags(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"<thi\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"nk>secret</think>Hello\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))
	}))
	defer s.Close()
	var delta string
	out, err := (&Client{}).Complete(context.Background(), Request{Target: Target{Provider: "nvidia", BaseURL: s.URL, APIKey: "fake", Model: "test"}, Stream: true, OnEvent: func(e Event) {
		if e.Type == "delta" {
			delta += e.Text
		}
	}})
	if err != nil || out.Content != "Hello" || out.Reasoning != "secret" || delta != "Hello" {
		t.Fatalf("response=%+v delta=%q err=%v", out, delta, err)
	}
}

func TestRetryRateLimitThenSuccess(t *testing.T) {
	attempts := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer s.Close()
	out, err := (&Client{}).Complete(context.Background(), Request{Target: Target{Provider: "nvidia", BaseURL: s.URL, APIKey: "fake", Model: "m"}})
	if err != nil || out.Content != "ok" || attempts != 2 {
		t.Fatalf("out=%+v err=%v attempts=%d", out, err, attempts)
	}
}
func TestStreamToolFragments(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"1\",\"function\":{\"name\":\"find\",\"arguments\":\"{\\\"x\\\":\"}}]}}]}\n\ndata: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"1}\"}}]}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer s.Close()
	out, err := (&Client{}).Complete(context.Background(), Request{Target: Target{Provider: "nvidia", BaseURL: s.URL, APIKey: "fake", Model: "m"}, Stream: true})
	if err != nil || len(out.ToolCalls) != 1 || out.ToolCalls[0].Arguments != `{"x":1}` {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestIncompleteStreamFailsWithoutRetryAfterDelta(t *testing.T) {
	attempts := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"))
	}))
	defer s.Close()
	out, err := (&Client{}).Complete(context.Background(), Request{Target: Target{Provider: "nvidia", BaseURL: s.URL, APIKey: "fake", Model: "m"}, Stream: true})
	e, ok := err.(*Error)
	if !ok || e.Kind != "interrupted" || attempts != 1 || out.Content != "partial" {
		t.Fatalf("out=%+v err=%v attempts=%d", out, err, attempts)
	}
}
func TestUnsupportedTemperatureIsRetriedWithoutParameter(t *testing.T) {
	attempts := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if attempts == 1 {
			if _, ok := body["temperature"]; !ok {
				t.Error("initial temperature missing")
			}
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"temperature not supported"}}`))
			return
		}
		if _, ok := body["temperature"]; ok {
			t.Error("temperature was not removed")
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer s.Close()
	out, err := (&Client{}).Complete(context.Background(), Request{Target: Target{Provider: "nvidia", BaseURL: s.URL, APIKey: "fake", Model: "m"}})
	if err != nil || out.Content != "ok" || attempts != 2 {
		t.Fatalf("%+v %v %d", out, err, attempts)
	}
}
func TestTokenLimitAdaptation(t *testing.T) {
	attempts := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		if attempts == 1 {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"max_tokens must be at most 1500"}}`))
			return
		}
		if b["max_tokens"] != float64(1500) {
			t.Errorf("max_tokens=%v", b["max_tokens"])
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer s.Close()
	_, err := (&Client{}).Complete(context.Background(), Request{Target: Target{Provider: "nvidia", BaseURL: s.URL, APIKey: "fake", Model: "m"}})
	if err != nil || attempts != 2 {
		t.Fatalf("err=%v attempts=%d", err, attempts)
	}
}
func TestStreamNoncontiguousToolIndex(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":2,\"id\":\"a\",\"function\":{\"name\":\"find\",\"arguments\":\"{}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n"))
	}))
	defer s.Close()
	out, err := (&Client{}).Complete(context.Background(), Request{Target: Target{Provider: "nvidia", BaseURL: s.URL, APIKey: "fake", Model: "m"}, Stream: true})
	if err != nil || len(out.ToolCalls) != 1 || out.ToolCalls[0].Name != "find" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}
func TestProviderErrorNeverLeaksAPIKey(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte(`{"error":{"message":"invalid fake-secret"}}`))
	}))
	defer s.Close()
	_, err := (&Client{}).Complete(context.Background(), Request{Target: Target{Provider: "nvidia", BaseURL: s.URL, APIKey: "fake-secret", Model: "m"}})
	if err == nil || strings.Contains(err.Error(), "fake-secret") {
		t.Fatalf("unsafe error %v", err)
	}
}
func TestStreamErrorNeverLeaksAPIKey(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"error\":{\"message\":\"bad fake-secret\"}}\n\n"))
	}))
	defer s.Close()
	_, err := (&Client{}).Complete(context.Background(), Request{Target: Target{Provider: "nvidia", BaseURL: s.URL, APIKey: "fake-secret", Model: "m"}, Stream: true})
	if err == nil || strings.Contains(err.Error(), "fake-secret") {
		t.Fatalf("unsafe error %v", err)
	}
}
func TestStreamUsageProviderOptions(t *testing.T) {
	for _, provider := range []string{"openrouter", "nvidia"} {
		t.Run(provider, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var b map[string]any
				json.NewDecoder(r.Body).Decode(&b)
				key := "usage"
				if provider == "nvidia" {
					key = "stream_options"
				}
				if _, ok := b[key]; !ok {
					t.Errorf("missing %s", key)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.Write([]byte("data: [DONE]\n\n"))
			}))
			defer s.Close()
			_, err := (&Client{}).Complete(context.Background(), Request{Target: Target{Provider: provider, BaseURL: s.URL, APIKey: "fake", Model: "m"}, Stream: true})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestClientChatGPTDelegatesManagerWithoutAPIKey(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fake" {
			t.Error("missing auth")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\ndata: {\"type\":\"response.completed\"}\n\n"))
	}))
	defer s.Close()
	m, _ := NewLocalOAuthManager(LocalOAuthOptions{Directory: privateTestDir(t), HTTP: s.Client(), APIBaseURL: s.URL})
	defer m.Close()
	m.saveRecord(OAuthRecord{ClientID: "client", AccessToken: "fake", Scopes: []string{"chatgpt.tokens.use.direct"}, SavedAt: time.Now().Format(time.RFC3339Nano), ExpiresIn: 3600}, true)
	out, err := (&Client{OAuth: m}).Complete(context.Background(), Request{Target: Target{Provider: "chatgpt", Model: "m"}})
	if err != nil || out.Content != "ok" {
		t.Fatalf("%+v %v", out, err)
	}
	if _, err = (&Client{OAuth: m}).Complete(context.Background(), Request{Target: Target{Provider: "chatgpt"}}); err == nil {
		t.Fatal("accepted empty model")
	}
}
func TestResolveProfileRejectsEmptyModel(t *testing.T) {
	_, err := (&Client{}).ProfileFor(context.Background(), Target{Provider: "nvidia"})
	if err == nil {
		t.Fatal("empty model accepted")
	}
	p, err := (&Client{}).ProfileFor(context.Background(), Target{Provider: "nvidia", Model: "openai/gpt-oss-120b"})
	if err != nil || len(p.Profile.ReasoningLevels) != 3 {
		t.Fatalf("%+v %v", p, err)
	}
}
func TestNativeLegacyFunctionCall(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			var out Response
			var err error
			if stream {
				out, err = readStream(strings.NewReader("data: {\"choices\":[{\"delta\":{\"function_call\":{\"name\":\"re\",\"arguments\":\"{\\\"a\\\":\"}}}]}\n\ndata: {\"choices\":[{\"delta\":{\"function_call\":{\"name\":\"ad\",\"arguments\":\"1}\"}},\"finish_reason\":\"function_call\"}]}\n\ndata: [DONE]\n\n"), nil, "")
			} else {
				out, err = readJSON(strings.NewReader(`{"choices":[{"message":{"function_call":{"name":"read","arguments":{"a":1}}},"finish_reason":"function_call"}]}`), nil, false, "")
			}
			if err != nil || len(out.ToolCalls) != 1 || out.ToolCalls[0].Name != "read" || out.ToolCalls[0].Arguments != `{"a":1}` {
				t.Fatalf("%+v %v", out, err)
			}
		})
	}
}
