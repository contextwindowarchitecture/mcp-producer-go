package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	assembler "github.com/contextwindowarchitecture/assembler-go"

	"github.com/contextwindowarchitecture/mcp-producer-go/capability"
	"github.com/contextwindowarchitecture/mcp-producer-go/examples/agent/model"
	"github.com/contextwindowarchitecture/mcp-producer-go/examples/internal/cwa"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

const headRunes = 4000

// settings are the provider settings and the loop's limits. They are part
// of run.json so a replay runs the same loop.
type settings struct {
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	Effort    string `json:"effort"`
	MaxTokens int    `json:"max_tokens"`
	Budget    int    `json:"budget"`
	MaxCalls  int    `json:"max_calls"`
	// Profile names the profile (profiles.go); empty is checkout. For the
	// cluster profile, ProducerID, User and Tenant rebuild its route on
	// replay.
	Profile    string `json:"profile,omitempty"`
	ProducerID string `json:"producer_id,omitempty"`
	User       string `json:"user,omitempty"`
	Tenant     string `json:"tenant,omitempty"`
}

// agent is the host with a model in the loop.
type agent struct {
	route    cwa.Route
	policy   capability.Policy
	servers  []*server
	model    model.Model
	clock    *clock
	dir      string
	settings settings
	log      io.Writer

	history []cwa.Turn
	// state is what the application tells the model about the loop itself,
	// in state.task: the call count and what the guard did last.
	state []string
	// byTool maps a tool name to its server; names are unique across the
	// servers or the agent refuses to start.
	byTool map[string]*server
}

// callSummary is one model call in run.json.
type callSummary struct {
	N            int         `json:"n"`
	AssemblyTime time.Time   `json:"assembly_time"`
	InputTokens  int         `json:"input_tokens"`
	Included     int         `json:"included"`
	Excluded     int         `json:"excluded"`
	Compressed   int         `json:"compressed"`
	Refused      string      `json:"refused,omitempty"`
	StopReason   string      `json:"stop_reason,omitempty"`
	Usage        model.Usage `json:"usage"`
	ToolCalls    []string    `json:"tool_calls,omitempty"`
	Denied       []string    `json:"denied,omitempty"`
	Failed       []string    `json:"failed,omitempty"`
}

// runSummary is run.json.
type runSummary struct {
	Task     task          `json:"task"`
	Settings settings      `json:"settings"`
	Started  time.Time     `json:"started"`
	Finished time.Time     `json:"finished"`
	Calls    []callSummary `json:"calls"`
	Stop     string        `json:"stop"`
	Answer   string        `json:"answer"`
	Usage    model.Usage   `json:"usage"`
	Check    checkResult   `json:"check"`
}

// errRefused is returned when the assembler refused a snapshot.
var errRefused = errors.New("assembler refused")

// run drives the loop until the model answers without a tool call, the
// model stops for another reason, the assembler refuses, or MaxCalls is
// reached. Every call's snapshot, payload and trace are written under dir.
func (a *agent) run(ctx context.Context, t task) (*runSummary, error) {
	sum := &runSummary{Task: t, Settings: a.settings, Started: a.clock.now()}
	a.byTool = map[string]*server{}
	defer func() {
		sum.Finished = a.clock.now()
		sum.Check = t.check(sum.Answer)
		_ = a.save(sum)
	}()
	for n := 1; n <= a.settings.MaxCalls; n++ {
		cs := callSummary{N: n}
		sum.Calls = append(sum.Calls, cs)
		call, err := a.call(ctx, n, t.Text, &sum.Calls[n-1])
		sum.Usage.Input += call.Usage.Input
		sum.Usage.Output += call.Usage.Output
		sum.Usage.CacheRead += call.Usage.CacheRead
		sum.Usage.CacheWrite += call.Usage.CacheWrite
		if err != nil {
			sum.Stop = err.Error()
			return sum, err
		}
		if !call.WantsTools() {
			sum.Answer = call.Text
			sum.Stop = call.StopReason
			return sum, nil
		}
		if call.StopReason != "tool_use" && call.StopReason != "tool_calls" {
			sum.Stop = call.StopReason
			return sum, fmt.Errorf("model stopped with %s while asking for tools", call.StopReason)
		}
	}
	sum.Stop = "max_calls"
	return sum, fmt.Errorf("no answer after %d calls", a.settings.MaxCalls)
}

// call is one model call: gather, freeze, assemble, send, then run what the
// model asked for so the next call sees it.
func (a *agent) call(ctx context.Context, n int, query string, cs *callSummary) (model.Response, error) {
	caps, err := a.propose(ctx)
	if err != nil {
		return model.Response{}, err
	}
	batches := map[string]*producer.Batch{}
	for _, s := range a.servers {
		batch, report := s.batch()
		if err := producer.Validate(batch); err != nil {
			return model.Response{}, fmt.Errorf("%s: batch: %w", s.id, err)
		}
		for _, sup := range report.Suppressed {
			fmt.Fprintf(a.log, "call %d: %s suppressed %s block %d: %s\n", n, s.id, sup.CallID+sup.ReadID+sup.PromptID, sup.Block, sup.Why)
		}
		batches[s.id] = batch
	}
	now := a.clock.now()
	cs.AssemblyTime = now
	state := fmt.Sprintf("Model call %d of at most %d.", n, a.settings.MaxCalls)
	if len(a.state) > 0 {
		state += " " + strings.Join(a.state, " ")
	}
	a.state = nil
	snap, err := a.route.Snapshot(cwa.Input{
		Now:            now,
		Budget:         a.settings.Budget,
		ReservedOutput: a.settings.MaxTokens,
		MarginPercent:  10,
		Batches:        batches,
		Capabilities:   caps,
		Query:          query,
		History:        a.history,
		State:          state,
	})
	if err != nil {
		return model.Response{}, err
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return model.Response{}, err
	}
	dir := model.CallDir(a.dir, n)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return model.Response{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "snapshot.json"), raw, 0o644); err != nil {
		return model.Response{}, err
	}
	res, err := assembler.Assemble(raw, assembler.Options{})
	var rejected *assembler.SnapshotRejectedError
	if errors.As(err, &rejected) {
		return model.Response{}, fmt.Errorf("call %d: snapshot rejected: %s", n, rejected.Problem)
	}
	if err != nil {
		return model.Response{}, fmt.Errorf("call %d: assemble: %w", n, err)
	}
	if err := writeJSON(filepath.Join(dir, "trace.json"), res.Trace); err != nil {
		return model.Response{}, err
	}
	cs.Included = len(rows(res.Trace["included"]))
	cs.Excluded = len(rows(res.Trace["excluded"]))
	cs.Compressed = len(rows(res.Trace["compressed"]))
	if res.Payload == nil {
		refused, _ := res.Trace["refused"].(map[string]any)
		cs.Refused = fmt.Sprint(refused["reason"])
		return model.Response{}, fmt.Errorf("call %d: %w: %s (recovery %v)", n, errRefused, cs.Refused, res.Trace["recovery"])
	}
	if err := os.WriteFile(filepath.Join(dir, "payload.json"), res.Payload, 0o644); err != nil {
		return model.Response{}, err
	}
	if result, ok := res.Trace["result"].(map[string]any); ok {
		cs.InputTokens, _ = asInt(result["input_tokens"])
	}
	req, err := buildRequest(res.Payload, a.settings)
	if err != nil {
		return model.Response{}, fmt.Errorf("call %d: %w", n, err)
	}
	fmt.Fprintf(a.log, "call %d: %d included, %d excluded, %d tokens counted; sending %d system entries, %d tools\n", n, cs.Included, cs.Excluded, cs.InputTokens, len(req.System), len(req.Tools))
	resp, err := a.model.Call(ctx, req)
	if err != nil {
		return model.Response{}, fmt.Errorf("call %d: model: %w", n, err)
	}
	cs.StopReason = resp.StopReason
	cs.Usage = resp.Usage
	a.history = append(a.history, cwa.Turn{ID: fmt.Sprintf("turn:%d", n+1), Body: turnBody(resp), Generated: true, At: a.clock.now()})
	for _, tc := range resp.ToolCalls {
		cs.ToolCalls = append(cs.ToolCalls, tc.Name)
		if err := a.execute(ctx, caps, tc, cs); err != nil {
			return model.Response{}, fmt.Errorf("call %d: %w", n, err)
		}
	}
	return resp, nil
}

// propose lists every server's tools, re-listing once when a binding's
// proposals are not fresh, and asks the policy which the model may call.
// It also refreshes the tool-name map.
func (a *agent) propose(ctx context.Context) (capability.Result, error) {
	var all []capability.Proposal
	for _, s := range a.servers {
		var (
			proposals []capability.Proposal
			fresh     bool
			err       error
		)
		for attempt := 0; attempt < 2 && !fresh; attempt++ {
			if err = s.list(ctx); err != nil {
				return capability.Result{}, err
			}
			if proposals, fresh, err = s.binding.Proposals(); err != nil {
				return capability.Result{}, err
			}
		}
		for _, p := range proposals {
			if other, ok := a.byTool[p.Name]; ok && other != s {
				return capability.Result{}, fmt.Errorf("tool %s is served by both %s and %s", p.Name, other.id, s.id)
			}
			a.byTool[p.Name] = s
		}
		all = append(all, proposals...)
	}
	// A server lists its tools in an order of its own, and the grant's items
	// would follow it into the snapshot. Sorting by id keeps the frozen bytes
	// independent of that order and of paging.
	slices.SortFunc(all, func(x, y capability.Proposal) int { return strings.Compare(x.ID, y.ID) })
	return a.policy.Propose(capability.Request{Route: a.route.Name, User: a.route.User, At: a.clock.now()}, all)
}

// execute runs one tool call the model asked for, after the guard. A call
// the grant does not cover is denied and never reaches a server; the model
// learns of it through state.task on the next call. A JSON-RPC error means
// nothing was observed, and is reported the same way.
func (a *agent) execute(ctx context.Context, caps capability.Result, tc model.ToolCall, cs *callSummary) error {
	s := a.byTool[tc.Name]
	if s == nil {
		cs.Denied = append(cs.Denied, tc.Name)
		a.state = append(a.state, fmt.Sprintf("Denied: %s is not a tool of any server.", tc.Name))
		return nil
	}
	id := "tool:" + s.id + "/" + tc.Name
	if !slices.Contains(caps.Grant.AllowedIDs, id) {
		cs.Denied = append(cs.Denied, tc.Name)
		a.state = append(a.state, fmt.Sprintf("Denied by the guard: %s is not in the grant.", tc.Name))
		return nil
	}
	args := map[string]any{}
	if len(tc.Input) > 0 && string(tc.Input) != "null" {
		if err := json.Unmarshal(tc.Input, &args); err != nil {
			return fmt.Errorf("tool %s: input: %w", tc.Name, err)
		}
	}
	if _, err := s.call(ctx, tc.ID, tc.Name, args); err != nil {
		cs.Failed = append(cs.Failed, tc.Name)
		a.state = append(a.state, fmt.Sprintf("tools/call %s failed: %v.", tc.Name, err))
	}
	return nil
}

// save writes run.json, answer.md, the clock and each server's exchanges.
func (a *agent) save(sum *runSummary) error {
	if err := writeJSON(filepath.Join(a.dir, "run.json"), sum); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(a.dir, "answer.md"), []byte(sum.Answer+"\n"), 0o644); err != nil {
		return err
	}
	if err := a.clock.save(filepath.Join(a.dir, "clock.json")); err != nil {
		return err
	}
	for _, s := range a.servers {
		if err := s.save(a.dir); err != nil {
			return err
		}
	}
	return nil
}

// payload is the cwa-messages/v1 payload.
type payload struct {
	System []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"system"`
	Tools []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"tools"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

// buildRequest turns the payload into the model request: the system entries
// in order, the one user message as rendered, and the tools entries parsed
// back into definitions, since the API takes them natively. The renderer
// gives each tool as text; sending that text as well would show the model
// every definition twice.
func buildRequest(raw []byte, s settings) (model.Request, error) {
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return model.Request{}, fmt.Errorf("payload: %w", err)
	}
	if len(p.Messages) != 1 || p.Messages[0].Role != "user" {
		return model.Request{}, fmt.Errorf("payload: expected one user message, got %d", len(p.Messages))
	}
	req := model.Request{Model: s.Model, Effort: s.Effort, MaxTokens: s.MaxTokens, System: []string{}, Tools: []model.Tool{}, User: p.Messages[0].Content}
	for _, e := range p.System {
		req.System = append(req.System, e.Text)
	}
	for _, e := range p.Tools {
		var tool model.Tool
		if err := json.Unmarshal([]byte(e.Text), &tool); err != nil {
			return model.Request{}, fmt.Errorf("payload: tool %s: %w", e.ID, err)
		}
		req.Tools = append(req.Tools, tool)
	}
	return req, nil
}

// turnBody is how the model's own turn reads in the history: its text, then
// one line per tool call with the id the observation will carry.
func turnBody(resp model.Response) string {
	var b strings.Builder
	b.WriteString(resp.Text)
	for _, tc := range resp.ToolCalls {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		var input bytes.Buffer
		if err := json.Compact(&input, tc.Input); err != nil {
			input.Reset()
			input.Write(tc.Input)
		}
		fmt.Fprintf(&b, "tool_use %s %s %s", tc.ID, tc.Name, input.String())
	}
	return b.String()
}

func rows(v any) []map[string]any {
	list, _ := v.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, raw := range list {
		if row, ok := raw.(map[string]any); ok {
			out = append(out, row)
		}
	}
	return out
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	}
	return 0, false
}
