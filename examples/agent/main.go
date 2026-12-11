// Command agent is the example application with a model in the loop. It
// connects to MCP servers over stdio, lets a capability policy decide which
// tools the model may call, and then, once per model call: takes each
// server's batch from the producer, freezes a snapshot with the grant, the
// task state, the earlier turns and the question, runs assembler-go, sends
// the payload to the model, checks every tool call it asks for against the
// grant and runs the allowed ones through the clients, so the next call
// sees their results as observations. It stops when the model answers
// without a tool call.
//
// Every snapshot, payload, trace, request and response is written under the
// run directory, with each server's tools/list and tools/call exchanges and
// the clock, so the run can be replayed without a model, a server or a
// network and compared byte for byte:
//
//	go run . -record runs/2026-12-11/anthropic
//	go run . -replay runs/2026-12-11/anthropic
//
// The default servers are the reference filesystem server over npx and the
// git server over uvx, both confined to the checkout -root names. The
// credentials for the model come from the operator's shell (ant auth login,
// or ANTHROPIC_API_KEY); the agent takes none.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/contextwindowarchitecture/mcp-producer-go/examples/agent/model"
	"github.com/contextwindowarchitecture/mcp-producer-go/examples/internal/cwa"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

// agentRoute is the route the example runs: two mcp producers, the
// filesystem server as fs and the git server as git, both limited to
// evidence.tool_results.
var agentRoute = cwa.Route{
	Name: "checkout-qa", Version: "poc/v1",
	Tenant: "example", User: "operator", Task: "answer",
	Instructions: "You answer questions about one Git checkout. The user message holds what earlier tool calls observed, under observation, each with the id of the call that made it; your own earlier turns, under history; the state of the loop, under task; and the question, under query. " +
		"Call a tool when the observations do not answer the question. When they do, answer in plain text and call no tool.",
	Producers: []cwa.Producer{
		{ID: "fs", Slots: []string{producer.SlotToolResults}},
		{ID: "git", Slots: []string{producer.SlotToolResults}},
	},
	ProfileID: "checkout-tool-agent",
}

// allowed are the tools the stub policy admits per producer: read-only
// tools of each server.
var allowed = map[string][]string{
	"fs":  {"list_allowed_directories", "list_directory", "directory_tree", "read_text_file", "search_files"},
	"git": {"git_log", "git_show"},
}

func main() {
	var (
		root     = flag.String("root", ".", "the checkout the servers are confined to")
		fsCmd    = flag.String("fs-cmd", "npx -y @modelcontextprotocol/server-filesystem {root}", "command serving the filesystem server over stdio")
		gitCmd   = flag.String("git-cmd", "uvx mcp-server-git --repository {root}", "command serving the git server over stdio")
		provider = flag.String("provider", "anthropic", "model provider: anthropic or openai")
		modelID  = flag.String("model", "claude-opus-5-5", "model id")
		effort   = flag.String("effort", "medium", "effort level; empty sends none")
		maxTok   = flag.Int("max-tokens", 16000, "max output tokens, also budget.reserved_output")
		budget   = flag.Int("budget", 60000, "budget.input in tokens")
		maxCalls = flag.Int("max-calls", 12, "model calls before the loop stops")
		baseURL  = flag.String("base-url", "http://localhost:8000/v1", "openai: API root")
		tokenEnv = flag.String("token-env", "", "openai: environment variable holding the bearer token")
		taskFile = flag.String("task", "", "task.json to run instead of the built-in task")
		record   = flag.String("record", "", "directory to write the run to; default runs/<date>/<provider>")
		replay   = flag.String("replay", "", "replay this recorded run without a model, servers or network, and compare")
		out      = flag.String("out", "", "replay: directory to write the replayed run to; default a temporary one")
		timeout  = flag.Duration("timeout", 15*time.Minute, "time limit for the whole run")
	)
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	if *replay != "" {
		diffs, err := replayRun(ctx, agentRoute, allowed, *replay, *out)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if len(diffs) > 0 {
			fmt.Fprintln(os.Stderr, "replay differs from the recording:")
			for _, d := range diffs {
				fmt.Fprintln(os.Stderr, " ", d)
			}
			os.Exit(1)
		}
		fmt.Println("replay matches the recording")
		return
	}

	t := defaultTask
	if *taskFile != "" {
		if err := readJSON(*taskFile, &t); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	absRoot, err := filepath.Abs(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	var m model.Model
	switch *provider {
	case "anthropic":
		m = model.NewAnthropic()
	case "openai":
		m = &model.OpenAI{BaseURL: *baseURL, TokenEnv: *tokenEnv}
	default:
		fmt.Fprintln(os.Stderr, "-provider must be anthropic or openai")
		os.Exit(2)
	}
	dir := *record
	if dir == "" {
		dir = filepath.Join("runs", time.Now().UTC().Format("2006-01-02"), *provider)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	a, err := newAgent(ctx, agentRoute, allowed, &clock{}, &model.Recorder{Inner: m, Dir: dir}, dir, settings{
		Provider: *provider, Model: *modelID, Effort: *effort, MaxTokens: *maxTok, Budget: *budget, MaxCalls: *maxCalls,
	}, func(id string) (mcp.Transport, error) {
		switch id {
		case "fs":
			return commandTransport(*fsCmd, absRoot)
		case "git":
			return commandTransport(*gitCmd, absRoot)
		}
		return nil, fmt.Errorf("no server %s", id)
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer a.close()
	sum, err := a.run(ctx, t)
	report(sum)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// newAgent builds the policy from the allow-list and connects one server per
// listed producer over the transport the function returns for its id.
func newAgent(ctx context.Context, route cwa.Route, allow map[string][]string, clk *clock, m model.Model, dir string, s settings, transport func(id string) (mcp.Transport, error)) (*agent, error) {
	policy, err := route.AllowList(allow)
	if err != nil {
		return nil, err
	}
	a := &agent{route: route, policy: policy, model: m, clock: clk, dir: dir, settings: s, log: os.Stderr}
	for _, p := range route.Producers {
		srv := &server{id: p.ID, allow: allow[p.ID]}
		tr, err := transport(p.ID)
		if err != nil {
			a.close()
			return nil, err
		}
		if err := srv.connect(ctx, route.Scope(), clk.now, tr); err != nil {
			a.close()
			return nil, err
		}
		a.servers = append(a.servers, srv)
	}
	return a, nil
}

func (a *agent) close() {
	for _, s := range a.servers {
		if s.session != nil {
			_ = s.session.Close()
		}
	}
}

// replayRun runs the recorded run again from its own files and returns the
// files that differ.
func replayRun(ctx context.Context, route cwa.Route, allow map[string][]string, recorded, out string) ([]string, error) {
	var sum runSummary
	if err := readJSON(filepath.Join(recorded, "run.json"), &sum); err != nil {
		return nil, err
	}
	clk, err := loadClock(filepath.Join(recorded, "clock.json"))
	if err != nil {
		return nil, err
	}
	rp, err := model.NewReplay(recorded)
	if err != nil {
		return nil, err
	}
	if out == "" {
		if out, err = os.MkdirTemp("", "agent-replay-"); err != nil {
			return nil, err
		}
	}
	a, err := newAgent(ctx, route, allow, clk, &model.Recorder{Inner: rp, Dir: out}, out, sum.Settings, func(id string) (mcp.Transport, error) {
		return replayTransport(ctx, recorded, id)
	})
	if err != nil {
		return nil, err
	}
	defer a.close()
	again, runErr := a.run(ctx, sum.Task)
	diffs := compareRuns(recorded, out, len(sum.Calls))
	if runErr != nil && sum.Stop != again.Stop {
		diffs = append(diffs, fmt.Sprintf("stop: recorded %q, replayed %q", sum.Stop, again.Stop))
	}
	fmt.Fprintf(os.Stderr, "replayed %d calls into %s\n", len(again.Calls), out)
	return diffs, nil
}

// compareRuns lists the per-call files whose bytes differ between two runs.
func compareRuns(recorded, replayed string, calls int) []string {
	var diffs []string
	for n := 1; n <= calls; n++ {
		for _, name := range []string{"snapshot.json", "payload.json", "trace.json", "request.json", "response.json"} {
			want, err1 := os.ReadFile(filepath.Join(model.CallDir(recorded, n), name))
			got, err2 := os.ReadFile(filepath.Join(model.CallDir(replayed, n), name))
			if os.IsNotExist(err1) && os.IsNotExist(err2) {
				continue
			}
			if err1 != nil || err2 != nil || string(want) != string(got) {
				diffs = append(diffs, fmt.Sprintf("calls/%02d/%s", n, name))
			}
		}
	}
	return diffs
}

func report(sum *runSummary) {
	if sum == nil {
		return
	}
	fmt.Printf("%d calls, stop %s; usage in %d out %d cache read %d write %d\n", len(sum.Calls), sum.Stop, sum.Usage.Input, sum.Usage.Output, sum.Usage.CacheRead, sum.Usage.CacheWrite)
	for _, c := range sum.Calls {
		line := fmt.Sprintf("  call %d: %d counted, %d included, %d excluded", c.N, c.InputTokens, c.Included, c.Excluded)
		if len(c.ToolCalls) > 0 {
			line += "; tools " + strings.Join(c.ToolCalls, ", ")
		}
		if len(c.Denied) > 0 {
			line += "; denied " + strings.Join(c.Denied, ", ")
		}
		if c.Refused != "" {
			line += "; refused " + c.Refused
		}
		fmt.Println(line)
	}
	fmt.Printf("check: pass=%v missing=%v\n", sum.Check.Pass, sum.Check.Missing)
	if sum.Answer != "" {
		fmt.Printf("\n%s\n", sum.Answer)
	}
}
