package model

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

var sample = Request{
	Model: "m", Effort: "medium", MaxTokens: 100,
	System: []string{"rules"},
	Tools:  []Tool{{Name: "read", Description: "Reads.", InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"],"$schema":"x"}`)}},
	User:   "<query>q</query>",
}

// A key depends on everything the model would read and on the settings.
func TestKey(t *testing.T) {
	a, err := Key(sample)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Key(sample)
	if a != b {
		t.Fatal("key is not stable")
	}
	changed := sample
	changed.Effort = "high"
	if c, _ := Key(changed); c == a {
		t.Error("effort change kept the key")
	}
	changed = sample
	changed.User += " "
	if c, _ := Key(changed); c == a {
		t.Error("user change kept the key")
	}
}

// The SDK's input schema keeps every keyword the server published.
func TestInputSchema(t *testing.T) {
	s, err := inputSchema(sample.Tools[0].InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Required) != 1 || s.Required[0] != "path" || s.ExtraFields["$schema"] != "x" {
		t.Errorf("%+v", s)
	}
	raw, _ := json.Marshal(s)
	for _, want := range []string{`"type":"object"`, `"properties":{"path"`, `"required":["path"]`, `"$schema":"x"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("marshalled schema lacks %s: %s", want, raw)
		}
	}
	empty, _ := inputSchema(nil)
	if raw, _ := json.Marshal(empty); string(raw) != `{"properties":{},"type":"object"}` {
		t.Errorf("empty schema: %s", raw)
	}
}

// The Messages request body carries the system entries with the cache
// breakpoint on the last, the tools with their schemas, the effort, the
// fallbacks and the one user message. The breakpoint is checked on the wire
// form: the first live run sent none, because a zero-value cache_control is
// omitted by the SDK.
func TestAnthropicParams(t *testing.T) {
	params, err := buildParams(sample)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, want := range []string{
		`"cache_control":{"type":"ephemeral"}`,
		`"system":[{"text":"rules"`,
		`"effort":"medium"`,
		`"fallbacks":"default"`,
		`"max_tokens":100`,
		`"name":"read"`,
		`"required":["path"]`,
		`"role":"user"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %s: %s", want, body)
		}
	}
}

// The chat-completions request carries system entries, the user message and
// the tools as functions; the response's tool calls and usage come back.
func TestOpenAI(t *testing.T) {
	var got chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("request: %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"content":"","tool_calls":[{"id":"c1","function":{"name":"read","arguments":"{\"path\":\"a\"}"}}]}}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`)
	}))
	defer srv.Close()
	t.Setenv("TEST_TOKEN", "tok")
	m := &OpenAI{BaseURL: srv.URL + "/v1", TokenEnv: "TEST_TOKEN"}
	resp, err := m.Call(context.Background(), sample)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 2 || got.Messages[0].Role != "system" || got.Messages[1].Content != sample.User || got.ReasoningEffort != "medium" || got.MaxTokens != 100 {
		t.Errorf("request body: %+v", got)
	}
	if len(got.Tools) != 1 || got.Tools[0].Function.Name != "read" || !strings.Contains(string(got.Tools[0].Function.Parameters), `"required"`) {
		t.Errorf("tools: %+v", got.Tools)
	}
	if resp.StopReason != "tool_calls" || len(resp.ToolCalls) != 1 || string(resp.ToolCalls[0].Input) != `{"path":"a"}` || resp.Usage.Input != 10 {
		t.Errorf("response: %+v", resp)
	}
}

func TestOpenAIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"message":"bad token"}}`)
	}))
	defer srv.Close()
	_, err := (&OpenAI{BaseURL: srv.URL}).Call(context.Background(), sample)
	if err == nil || !strings.Contains(err.Error(), "bad token") {
		t.Errorf("err = %v", err)
	}
}

type scripted struct{ responses []Response }

func (s *scripted) Name() string { return "scripted" }
func (s *scripted) Call(context.Context, Request) (Response, error) {
	if len(s.responses) == 0 {
		return Response{}, errors.New("script exhausted")
	}
	r := s.responses[0]
	s.responses = s.responses[1:]
	return r, nil
}

// What the recorder writes, the replay answers; a request it never saw fails.
func TestRecordReplay(t *testing.T) {
	dir := t.TempDir()
	rec := &Recorder{Inner: &scripted{responses: []Response{{Text: "one"}, {Text: "two"}}}, Dir: dir}
	second := sample
	second.User += "more"
	ctx := context.Background()
	if _, err := rec.Call(ctx, sample); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Call(ctx, second); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Call(ctx, second); err == nil {
		t.Fatal("exhausted script did not fail")
	}
	var errBody map[string]string
	if err := readJSON(filepath.Join(CallDir(dir, 3), "error.json"), &errBody); err != nil || errBody["error"] == "" {
		t.Errorf("error response not recorded: %v %v", err, errBody)
	}
	rp, err := NewReplay(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := rp.Call(ctx, second); err != nil || r.Text != "two" {
		t.Errorf("replay second: %+v %v", r, err)
	}
	if r, err := rp.Call(ctx, sample); err != nil || r.Text != "one" {
		t.Errorf("replay first: %+v %v", r, err)
	}
	third := sample
	third.Model = "other"
	if _, err := rp.Call(ctx, third); err == nil || !strings.Contains(err.Error(), "call 3") {
		t.Errorf("unknown request: %v", err)
	}
}
