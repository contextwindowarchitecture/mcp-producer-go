// Command host is the example application around the producer. It connects
// to one MCP server, lists its tools and lets a capability policy decide
// which the model may call, makes one tool call, freezes a snapshot with the
// producer's batch under producer { id, kind: "mcp" }, and runs assembler-go
// on it. It prints the payload the assembler rendered and the trace rows.
//
//	go run ./examples/host
//	go run ./examples/host -url http://localhost:3001/mcp -allow get-structured-content -call get-structured-content -args '{"location":"Chicago"}'
//	go run ./examples/host -cmd "npx -y @modelcontextprotocol/server-everything@2.4.1" -allow echo -call echo -args '{"message":"hi"}'
//
// Without -url or -cmd it runs against the in-process test server, and the
// defaults name that server's tools. The route policy is the odh-agent-loop
// draft in mapping.md; the placement profile is the specification's
// tool-agent example.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	assembler "github.com/contextwindowarchitecture/assembler-go"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/contextwindowarchitecture/mcp-producer-go/capability"
	"github.com/contextwindowarchitecture/mcp-producer-go/capability/allowlist"
	"github.com/contextwindowarchitecture/mcp-producer-go/conformance/testserver"
	"github.com/contextwindowarchitecture/mcp-producer-go/gosdk"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

func main() {
	var (
		url      = flag.String("url", "", "Streamable HTTP endpoint of the MCP server")
		cmd      = flag.String("cmd", "", "command that serves MCP over stdio")
		prod     = flag.String("producer", defaultProducer, "producer id the route policy lists for the server")
		allow    = flag.String("allow", "resources_get,pods_table,long_log", "tool names the capability policy admits, comma-separated")
		call     = flag.String("call", "resources_get", "tool to call once")
		args     = flag.String("args", `{"apiVersion":"v1","kind":"Pod","namespace":"cwa-poc","name":"api-7f9c"}`, "arguments of the call, as JSON")
		query    = flag.String("query", "Why is api-7f9c restarting?", "the user's question")
		budget   = flag.Int("budget", 8000, "budget.input in tokens")
		timeout  = flag.Duration("timeout", 30*time.Second, "time limit for the whole run")
		snapshot = flag.String("snapshot", "", "write the frozen snapshot to this file")
	)
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	var arguments map[string]any
	if err := json.Unmarshal([]byte(*args), &arguments); err != nil {
		fmt.Fprintln(os.Stderr, "-args:", err)
		os.Exit(2)
	}
	h := newHost(*prod, strings.Split(*allow, ","))
	client := mcp.NewClient(&mcp.Implementation{Name: "mcp-producer-example-host", Version: producer.Version}, gosdk.ClientOptions(nil))
	h.attach(client)
	var (
		session *mcp.ClientSession
		err     error
	)
	switch {
	case *url != "":
		session, err = client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: *url}, nil)
	case *cmd != "":
		parts := strings.Fields(*cmd)
		session, err = client.Connect(ctx, &mcp.CommandTransport{Command: exec.Command(parts[0], parts[1:]...)}, nil)
	default:
		session, err = testserver.Connect(ctx, client)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect:", err)
		os.Exit(1)
	}
	defer session.Close()

	raw, res, err := h.run(ctx, session, *call, arguments, *query, *budget, os.Stdout)
	if *snapshot != "" && raw != nil {
		if werr := os.WriteFile(*snapshot, raw, 0o644); werr != nil {
			fmt.Fprintln(os.Stderr, werr)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	printResult(os.Stdout, res)
}

// defaultProducer is the id mapping.md's route policy gives the reference
// server. The route policy, not the server, is where the id lives: the host
// authenticates the connection and binds the id to every batch it freezes.
const defaultProducer = "odh/openshift-mcp-server"

// host holds what the application brings: the producer id it authenticated,
// the request scope, the capability policy and the clock.
type host struct {
	producerID string
	scope      producer.Scope
	policy     capability.Policy
	now        func() time.Time
	// slots the route lists for the producer; the two the guide allows by default.
	slots []string
	// verified is the producer Context's flag: items then carry no
	// injection_risk. routeVerified is the route policy's matching
	// verified: true for the producer; the assembler excludes the items as
	// untrusted_content_unmarked when the first is set without the second.
	verified, routeVerified bool
	binding                 *gosdk.Binding
	budgets                 map[string]int
}

// newHost builds the host for one route and user. The allow-list stub stands
// in for the application's capability policy and names the tools by their
// proposal ids, tool:<producer>/<name>.
func newHost(producerID string, allow []string) *host {
	tools := map[string]allowlist.Entry{}
	for _, name := range allow {
		if name = strings.TrimSpace(name); name != "" {
			tools["tool:"+producerID+"/"+name] = allowlist.Entry{}
		}
	}
	policy, err := allowlist.New(allowlist.File{
		Producer: "capability-policy",
		Version:  "poc/v1",
		Source:   "allowlist:" + route,
		Routes:   map[string]allowlist.Route{route: {Users: []string{user}, Tools: tools}},
	})
	if err != nil {
		panic(err) // the literals above are complete
	}
	return &host{
		producerID: producerID,
		scope:      producer.Scope{Tenant: tenant, User: user, Task: task},
		policy:     policy,
		now:        time.Now,
		slots:      []string{producer.SlotToolResults, producer.SlotKnowledge},
		budgets:    map[string]int{"long_log": 600, "pods_table": 600},
	}
}

// attach adds the producer to the client. The hooks are the host's: the
// Kubernetes source for one-object tools, a head variant on every long body,
// and the per-tool budgets, so the assembler can shorten a log before it
// drops it.
func (h *host) attach(client *mcp.Client) {
	h.binding = gosdk.Attach(client,
		producer.Context{ProducerID: h.producerID, Scope: h.scope, Verified: h.verified},
		gosdk.Options{
			Producer: producer.Options{TokenBudgets: h.budgets},
			Hooks:    producer.Hooks{Source: kubernetesSource(cluster), Variants: head(headRunes)},
			Now:      h.now,
		})
}

// propose lists the server's tools, re-listing once when the snapshot behind
// the proposals is not fresh, and asks the policy which the model may call.
func (h *host) propose(ctx context.Context, session *mcp.ClientSession) (capability.Result, []capability.Proposal, error) {
	var (
		proposals []capability.Proposal
		fresh     bool
		err       error
	)
	for attempt := 0; attempt < 2 && !fresh; attempt++ {
		if _, err = session.ListTools(ctx, nil); err != nil {
			return capability.Result{}, nil, fmt.Errorf("tools/list: %w", err)
		}
		if proposals, fresh, err = h.binding.Proposals(); err != nil {
			return capability.Result{}, nil, err
		}
	}
	res, err := h.policy.Propose(capability.Request{Route: route, User: user, At: h.now()}, proposals)
	return res, proposals, err
}

// run is one model call: propose, call the tool, take the batch, freeze and
// assemble. It returns the frozen snapshot and the assembler's result.
func (h *host) run(ctx context.Context, session *mcp.ClientSession, tool string, args map[string]any, query string, budget int, log io.Writer) ([]byte, assembler.Result, error) {
	caps, proposals, err := h.propose(ctx, session)
	if err != nil {
		return nil, assembler.Result{}, err
	}
	fmt.Fprintf(log, "proposed %d tools, admitted %d, declined %d\n", len(proposals), len(caps.Admitted), len(caps.Declined))
	for _, d := range caps.Declined {
		fmt.Fprintf(log, "  declined %s: %s\n", d.ID, d.Reason)
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args}); err != nil {
		return nil, assembler.Result{}, fmt.Errorf("tools/call %s: %w", tool, err)
	}
	batch, report := h.binding.Batch()
	if err := producer.Validate(batch); err != nil {
		return nil, assembler.Result{}, fmt.Errorf("batch: %w", err)
	}
	fmt.Fprintf(log, "batch: %d items, %d excluded, %d suppressed\n", len(batch.Items), len(batch.Excluded), len(report.Suppressed))
	for _, s := range report.Suppressed {
		fmt.Fprintf(log, "  suppressed %s block %d: %s\n", s.CallID+s.ReadID+s.PromptID, s.Block, s.Why)
	}
	snap, err := h.snapshot(batch, caps, query, budget)
	if err != nil {
		return nil, assembler.Result{}, err
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return nil, assembler.Result{}, err
	}
	res, err := assembler.Assemble(raw, assembler.Options{})
	var rejected *assembler.SnapshotRejectedError
	if errors.As(err, &rejected) {
		return raw, res, fmt.Errorf("snapshot rejected: %s", rejected.Problem)
	}
	return raw, res, err
}

// printResult writes the payload and the trace rows a reader checks first.
func printResult(w io.Writer, res assembler.Result) {
	if res.Payload == nil {
		refused, _ := res.Trace["refused"].(map[string]any)
		fmt.Fprintf(w, "refused: %v\n", refused["reason"])
	} else {
		var payload map[string]any
		if err := json.Unmarshal(res.Payload, &payload); err == nil {
			enc := json.NewEncoder(w)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")
			_ = enc.Encode(payload)
		}
	}
	if result, ok := res.Trace["result"].(map[string]any); ok {
		fmt.Fprintf(w, "\n%v tokens\n", result["input_tokens"])
	}
	fmt.Fprintln(w, "included:")
	for _, row := range rows(res.Trace["included"]) {
		fmt.Fprintf(w, "  %-28s %-32s %v tokens\n", row["slot"], row["item_id"], row["tokens"])
	}
	if compressed := rows(res.Trace["compressed"]); len(compressed) > 0 {
		fmt.Fprintln(w, "compressed:")
		for _, row := range compressed {
			fmt.Fprintf(w, "  %-28s %-32s %v\n", row["slot"], row["item_id"], row["variant"])
		}
	}
	excluded := rows(res.Trace["excluded"])
	fmt.Fprintf(w, "excluded (%d):\n", len(excluded))
	for _, row := range excluded {
		fmt.Fprintf(w, "  %-9s %-28s %s\n", row["stage"], row["reason"], row["item_id"])
	}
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
