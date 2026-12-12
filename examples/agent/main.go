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
// Two profiles. checkout, the default: the reference filesystem server over
// npx and the git server over uvx, both confined to the checkout -root
// names. cluster: the openshift-mcp-server the MCP lifecycle operator
// deployed, over Streamable HTTP at -mcp-url with the caller's token from
// -mcp-token-file:
//
//	go run . -profile cluster -mcp-url http://localhost:18080/mcp -mcp-token-file /path/to/token -record runs/2026-12-12/cluster-anthropic
//
// The credentials for the model come from the operator's shell (ant auth
// login, or ANTHROPIC_API_KEY); the agent takes none.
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
)

func main() {
	var (
		prof     = flag.String("profile", "checkout", "checkout or cluster")
		root     = flag.String("root", ".", "checkout: the checkout the servers are confined to")
		fsCmd    = flag.String("fs-cmd", "npx -y @modelcontextprotocol/server-filesystem {root}", "checkout: command serving the filesystem server over stdio")
		gitCmd   = flag.String("git-cmd", "uvx mcp-server-git --repository {root}", "checkout: command serving the git server over stdio")
		mcpURL   = flag.String("mcp-url", "http://localhost:18080/mcp", "cluster: the server's Streamable HTTP endpoint, or a port-forward to it")
		mcpToken = flag.String("mcp-token-file", "", "cluster: a file holding the caller's bearer token, sent on every request")
		mcpCA    = flag.String("mcp-ca-file", "", "cluster: a PEM file with the CA that signed the server's certificate")
		mcpID    = flag.String("mcp-producer", "cwa-poc/openshift-mcp-server", "cluster: the producer id, the MCPServer's <namespace>/<name>")
		user     = flag.String("user", "caller", "cluster: scope.user, the caller whose token is forwarded")
		tenant   = flag.String("tenant", "", "cluster: scope.tenant; the producer's namespace when empty")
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
		diffs, err := replayRun(ctx, *replay, *out)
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

	var p profile
	switch *prof {
	case "checkout":
		p = checkoutProfile()
	case "cluster":
		p = clusterProfile(*mcpID, *user, *tenant)
	default:
		fmt.Fprintln(os.Stderr, "-profile must be checkout or cluster")
		os.Exit(2)
	}
	t := p.task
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
	s := settings{
		Provider: *provider, Model: *modelID, Effort: *effort, MaxTokens: *maxTok, Budget: *budget, MaxCalls: *maxCalls,
		Profile: *prof,
	}
	if *prof == "cluster" {
		s.ProducerID, s.User, s.Tenant = *mcpID, *user, p.route.Tenant
	}
	a, err := newAgent(ctx, p.route, p.allowed, &clock{}, &model.Recorder{Inner: m, Dir: dir}, dir, s, func(id string) (mcp.Transport, error) {
		switch {
		case *prof == "cluster":
			return httpTransport(*mcpURL, *mcpToken, *mcpCA)
		case id == "fs":
			return commandTransport(*fsCmd, absRoot)
		case id == "git":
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
// files that differ. The profile comes from run.json.
func replayRun(ctx context.Context, recorded, out string) ([]string, error) {
	var sum runSummary
	if err := readJSON(filepath.Join(recorded, "run.json"), &sum); err != nil {
		return nil, err
	}
	p, err := profileFor(sum.Settings)
	if err != nil {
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
	a, err := newAgent(ctx, p.route, p.allowed, clk, &model.Recorder{Inner: rp, Dir: out}, out, sum.Settings, func(id string) (mcp.Transport, error) {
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
