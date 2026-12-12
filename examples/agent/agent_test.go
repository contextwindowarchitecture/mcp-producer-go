package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/contextwindowarchitecture/mcp-producer-go/conformance/testserver"
	"github.com/contextwindowarchitecture/mcp-producer-go/examples/agent/model"
	"github.com/contextwindowarchitecture/mcp-producer-go/examples/internal/cwa"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

// testRoute lists the in-process test server as the one producer.
var testRoute = cwa.Route{
	Name: "test-qa", Version: "poc/v1", Tenant: "t", User: "u", Task: "answer",
	Instructions: "Answer from the observations.",
	Producers:    []cwa.Producer{{ID: "test", Slots: []string{producer.SlotToolResults, producer.SlotKnowledge}}},
	ProfileID:    "test-tool-agent",
}

var testAllowed = map[string][]string{"test": {"pods_table", "resources_get"}}

func init() {
	profiles["test"] = func(settings) profile { return profile{route: testRoute, allowed: testAllowed} }
}

// scripted answers from a list and fails when it runs out.
type scripted struct{ responses []model.Response }

func (s *scripted) Name() string { return "scripted" }
func (s *scripted) Call(context.Context, model.Request) (model.Response, error) {
	if len(s.responses) == 0 {
		return model.Response{}, errors.New("script exhausted")
	}
	r := s.responses[0]
	s.responses = s.responses[1:]
	return r, nil
}

func toolUse(id, name, input string) model.ToolCall {
	return model.ToolCall{ID: id, Name: name, Input: json.RawMessage(input)}
}

func testTransport(t *testing.T) func(string) (mcp.Transport, error) {
	return func(string) (mcp.Transport, error) {
		ct, st := mcp.NewInMemoryTransports()
		if _, err := testserver.New().Connect(context.Background(), st, nil); err != nil {
			return nil, err
		}
		return ct, nil
	}
}

// The loop runs three calls: the model asks for one tool, then for a denied
// tool and an allowed one, then answers. Each observation carries the id of
// the tool_use that made it, the guard's denial reaches the model through
// state.task, the model's turns are in the history, and the recorded run
// replays byte for byte.
func TestLoopRecordReplay(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	script := &scripted{responses: []model.Response{
		{StopReason: "tool_use", ToolCalls: []model.ToolCall{toolUse("toolu_1", "pods_table", `{}`)}, Usage: model.Usage{Input: 10, Output: 1}},
		{StopReason: "tool_use", Text: "Need the pod.", ToolCalls: []model.ToolCall{
			toolUse("toolu_2", "long_log", `{}`),
			toolUse("toolu_3", "resources_get", `{"apiVersion":"v1","kind":"Pod","namespace":"cwa-poc","name":"api-7f9c"}`),
		}},
		{StopReason: "end_turn", Text: "api-7f9c restarts because of the probe."},
	}}
	s := settings{Provider: "scripted", Model: "m", Effort: "low", MaxTokens: 100, Budget: 8000, MaxCalls: 5, Profile: "test"}
	a, err := newAgent(ctx, testRoute, testAllowed, &clock{}, &model.Recorder{Inner: script, Dir: dir}, dir, s, testTransport(t))
	if err != nil {
		t.Fatal(err)
	}
	a.log = io.Discard
	defer a.close()
	tk := task{Text: "Why is api-7f9c restarting?", Expect: []string{"probe"}}
	sum, err := a.run(ctx, tk)
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Calls) != 3 || sum.Stop != "end_turn" || !sum.Check.Pass || sum.Usage.Input != 10 {
		t.Fatalf("summary: %+v", sum)
	}
	if d := sum.Calls[1].Denied; len(d) != 1 || d[0] != "long_log" {
		t.Errorf("denied: %v", d)
	}
	read := func(n int, name string) string {
		raw, err := os.ReadFile(filepath.Join(model.CallDir(dir, n), name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if p := read(2, "payload.json"); !strings.Contains(p, `<observation id=\"toolu_1\">`) || !strings.Contains(p, `speaker=\"assistant\"`) || !strings.Contains(p, "tool_use toolu_1 pods_table") {
		t.Errorf("call 2 payload: %s", p)
	}
	if p := read(3, "payload.json"); !strings.Contains(p, "Denied by the guard: long_log") || !strings.Contains(p, `<observation id=\"toolu_3\">`) || !strings.Contains(p, `<observation id=\"toolu_1\">`) || !strings.Contains(p, "Model call 3 of at most 5") {
		t.Errorf("call 3 payload: %s", p)
	}
	var req model.Request
	if err := json.Unmarshal([]byte(read(1, "request.json")), &req); err != nil {
		t.Fatal(err)
	}
	if len(req.Tools) != 2 || len(req.System) != 1 || req.Model != "m" || !strings.HasSuffix(strings.TrimSpace(req.User), "</query>") {
		t.Errorf("request 1: %+v", req)
	}
	for _, name := range []string{"run.json", "answer.md", "clock.json", "mcp/test/tools.json", "mcp/test/calls.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Error(err)
		}
	}
	diffs, err := replayRun(ctx, dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(diffs) != 0 {
		t.Errorf("replay differs: %v", diffs)
	}
}

// A model that stops without an answer and without tools ends the run with
// the stop reason, and the recording still holds every call.
func TestLoopStops(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	script := &scripted{responses: []model.Response{
		{StopReason: "tool_use", ToolCalls: []model.ToolCall{toolUse("toolu_1", "pods_table", `{}`)}},
		{StopReason: "max_tokens", ToolCalls: []model.ToolCall{toolUse("toolu_2", "pods_table", `{}`)}},
	}}
	s := settings{Provider: "scripted", Model: "m", MaxTokens: 100, Budget: 8000, MaxCalls: 5}
	a, err := newAgent(ctx, testRoute, testAllowed, &clock{}, &model.Recorder{Inner: script, Dir: dir}, dir, s, testTransport(t))
	if err != nil {
		t.Fatal(err)
	}
	a.log = io.Discard
	defer a.close()
	sum, err := a.run(ctx, task{Text: "q"})
	if err == nil || sum.Stop != "max_tokens" || len(sum.Calls) != 2 {
		t.Fatalf("err=%v sum=%+v", err, sum)
	}
}

// Every run kept under runs/ replays byte for byte from its own files, with
// no model, server or network.
func TestRecordedRuns(t *testing.T) {
	dirs, _ := filepath.Glob(filepath.Join("runs", "*", "*", "run.json"))
	if len(dirs) == 0 {
		t.Skip("no recorded runs")
	}
	for _, runFile := range dirs {
		dir := filepath.Dir(runFile)
		t.Run(dir, func(t *testing.T) {
			diffs, err := replayRun(context.Background(), dir, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if len(diffs) != 0 {
				t.Errorf("replay differs: %v", diffs)
			}
		})
	}
}
