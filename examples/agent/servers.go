package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/contextwindowarchitecture/mcp-producer-go/canon"
	"github.com/contextwindowarchitecture/mcp-producer-go/gosdk"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

// server is one MCP server the agent talks to: its producer id, the tools
// the policy may admit, the connection and the binding that turns its
// results into items.
type server struct {
	id      string
	allow   []string
	session *mcp.ClientSession
	binding *gosdk.Binding
	// tools is the last tools/list result, kept for the recording.
	tools *mcp.ListToolsResult
	// kept are the items of earlier batches. The binding hands each item out
	// once; the host carries the observations of earlier model calls into
	// every later batch itself (guides/mcp.md: one batch holds every
	// observation this model call should see, from this turn and earlier
	// ones), and the route's max_age_seconds, supersede and max_per_source
	// bound what the assembler keeps of them.
	kept []producer.Item
	// calls are the tools/call exchanges of the run, in order.
	calls []recordedCall
	// nextID is the id the binding gives the next call's items: the model's
	// tool_use id, so an observation carries the id of the call that made it.
	nextID string
}

// recordedCall is one tools/call and its result, as the recording keeps it.
type recordedCall struct {
	Name      string              `json:"name"`
	Arguments map[string]any      `json:"arguments"`
	Result    *mcp.CallToolResult `json:"result"`
}

// connect attaches the producer to a new client and opens the session over
// the transport.
func (s *server) connect(ctx context.Context, scope producer.Scope, now func() time.Time, transport mcp.Transport) error {
	client := mcp.NewClient(&mcp.Implementation{Name: "mcp-producer-example-agent", Version: producer.Version}, gosdk.ClientOptions(nil))
	s.binding = gosdk.Attach(client,
		producer.Context{ProducerID: s.id, Scope: scope},
		gosdk.Options{
			Hooks: producer.Hooks{Variants: head(headRunes)},
			Now:   now,
			ID: func(method string, n int) string {
				if method == "tools/call" && s.nextID != "" {
					return s.nextID
				}
				return fmt.Sprintf("%s_%d", strings.TrimPrefix(strings.ReplaceAll(method, "/", "_"), "tools_"), n)
			},
		})
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return fmt.Errorf("%s: connect: %w", s.id, err)
	}
	s.session = session
	return nil
}

// batch takes the binding's new items, adds them to the kept ones, and
// returns the whole as this call's batch. The excluded rows are the new
// batch's: the producer's own exclusions for this call.
func (s *server) batch() (*producer.Batch, producer.Report) {
	fresh, report := s.binding.Batch()
	s.kept = append(s.kept, fresh.Items...)
	return &producer.Batch{Items: append([]producer.Item{}, s.kept...), Excluded: fresh.Excluded}, report
}

// list runs tools/list and keeps the result.
func (s *server) list(ctx context.Context) error {
	res, err := s.session.ListTools(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: tools/list: %w", s.id, err)
	}
	s.tools = res
	return nil
}

// call runs one tools/call under the given item id and keeps the exchange.
// A JSON-RPC error is returned; a result with isError is a result.
func (s *server) call(ctx context.Context, id, name string, args map[string]any) (*mcp.CallToolResult, error) {
	s.nextID = id
	defer func() { s.nextID = "" }()
	res, err := s.session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return nil, err
	}
	s.calls = append(s.calls, recordedCall{Name: name, Arguments: args, Result: res})
	return res, nil
}

// save writes the server's exchanges under dir/mcp/<id>/.
func (s *server) save(dir string) error {
	d := filepath.Join(dir, "mcp", s.id)
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(d, "tools.json"), s.tools); err != nil {
		return err
	}
	return writeJSON(filepath.Join(d, "calls.json"), s.calls)
}

// commandTransport runs a stdio server from a command line. {root} in the
// line is replaced by the checkout path.
func commandTransport(line, root string) (*mcp.CommandTransport, error) {
	parts := strings.Fields(strings.ReplaceAll(line, "{root}", root))
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty server command")
	}
	cmd := exec.Command(parts[0], parts[1:]...)
	cmd.Stderr = os.Stderr
	return &mcp.CommandTransport{Command: cmd}, nil
}

// httpTransport reaches a Streamable HTTP server. The bearer token read
// from tokenFile goes on every request, so a passthrough server runs each
// call as that caller; the CA from caFile is trusted for TLS. Both are
// optional.
func httpTransport(endpoint, tokenFile, caFile string) (*mcp.StreamableClientTransport, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s holds no certificate", caFile)
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	var rt http.RoundTripper = transport
	if tokenFile != "" {
		raw, err := os.ReadFile(tokenFile)
		if err != nil {
			return nil, err
		}
		rt = bearer{token: strings.TrimSpace(string(raw)), next: transport}
	}
	return &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: rt}}, nil
}

// bearer sets the Authorization header on every request.
type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(req)
}

// replayTransport serves a recorded server in memory: the recorded tools
// are listed, and a call is answered with the recorded result for the same
// tool and arguments, in recorded order when the same call was made more
// than once. A call the recording does not hold is a tool error, which the
// producer maps like any other, so the comparison of outputs reports it.
func replayTransport(ctx context.Context, dir, id string) (mcp.Transport, error) {
	d := filepath.Join(dir, "mcp", id)
	var tools mcp.ListToolsResult
	if err := readJSON(filepath.Join(d, "tools.json"), &tools); err != nil {
		return nil, err
	}
	var calls []recordedCall
	if err := readJSON(filepath.Join(d, "calls.json"), &calls); err != nil {
		return nil, err
	}
	byKey := map[string][]*mcp.CallToolResult{}
	for _, c := range calls {
		k, err := callKey(c.Name, c.Arguments)
		if err != nil {
			return nil, err
		}
		byKey[k] = append(byKey[k], c.Result)
	}
	// The recorded ttlMs and cacheScope are served again, so the SDK's cache
	// in front of the middleware behaves as it did and the binding sees the
	// same requests.
	srv := mcp.NewServer(&mcp.Implementation{Name: "replay:" + id, Version: "0"}, &mcp.ServerOptions{
		SetCacheable: func(_ context.Context, req mcp.Request, c *mcp.Cacheable) {
			if _, ok := req.GetParams().(*mcp.ListToolsParams); ok {
				*c = tools.Cacheable
			}
		},
	})
	for _, t := range tools.Tools {
		tool := *t
		srv.AddTool(&tool, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var args map[string]any
			if len(req.Params.Arguments) > 0 {
				if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
					return nil, err
				}
			}
			k, err := callKey(req.Params.Name, args)
			if err != nil {
				return nil, err
			}
			queue := byKey[k]
			if len(queue) == 0 {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "replay: no recorded result for " + req.Params.Name}}}, nil
			}
			if len(queue) > 1 {
				byKey[k] = queue[1:]
			}
			return queue[0], nil
		})
	}
	ct, st := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		return nil, err
	}
	return ct, nil
}

// callKey identifies a call by tool name and canonical arguments.
func callKey(name string, args map[string]any) (string, error) {
	if args == nil {
		args = map[string]any{}
	}
	raw, err := canon.Value(args)
	if err != nil {
		return "", err
	}
	return name + " " + string(raw), nil
}

// head gives every body longer than n characters one variant of its first
// n, the shorter body the assembler may take under budget pressure before
// it omits the item.
func head(n int) func(producer.Item) []producer.Variant {
	return func(item producer.Item) []producer.Variant {
		runes := []rune(item.Body)
		if len(runes) <= n {
			return nil
		}
		return []producer.Variant{{ID: item.ID + ".head", Body: string(runes[:n]), Method: "head", Lineage: "extracted"}}
	}
}

func writeJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}
