package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/contextwindowarchitecture/mcp-producer-go/conformance/testserver"
	"github.com/contextwindowarchitecture/mcp-producer-go/gosdk"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

// runProbe connects to a live MCP server, makes one request and prints its
// JSON-RPC result. With -record it also appends the request and result to a
// case's input.json, as docs/fixtures.md lays it out.
//
//	probe [-url URL | -cmd "command args" | -testserver] tools|resources|prompts
//	probe ... call <tool> [arguments JSON]
//	probe ... read <uri>
//	probe ... prompt <name> [arguments JSON]
//	probe ... -record <input.json> -id <entry id> call ...
//	probe ... -batch call ...   also prints the batch the binding mapped
func runProbe(args []string) error {
	fs := flag.NewFlagSet("probe", flag.ExitOnError)
	url := fs.String("url", "", "a Streamable HTTP endpoint")
	cmd := fs.String("cmd", "", "a command to run as a stdio server")
	inProcess := fs.Bool("testserver", false, "use the in-process test server")
	record := fs.String("record", "", "an input.json to append the request and result to")
	id := fs.String("id", "", "the entry id to record under")
	purpose := fs.String("purpose", "", "for a recorded read: tool_results or knowledge")
	query := fs.String("query", "", "for a recorded knowledge read: the query")
	timeout := fs.Duration("timeout", 30*time.Second, "request timeout")
	batch := fs.Bool("batch", false, "attach the producer as middleware and print the batch, report and proposals after the request")
	producerID := fs.String("producer", "probe-mcp", "with -batch: the producer id")
	tokenFile := fs.String("token-file", "", "with -url: a file holding the bearer token to send as Authorization, such as the caller's token for a passthrough server")
	caFile := fs.String("ca-file", "", "with -url: a PEM file with the CA that signed the server's certificate")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) == 0 {
		return errors.New("probe needs tools, resources, prompts, call, read or prompt")
	}
	if *record != "" && *id == "" {
		return errors.New("-record needs -id")
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "mcp-producer-probe", Version: "0.1.0"}, gosdk.ClientOptions(nil))
	var binding *gosdk.Binding
	if *batch {
		binding = gosdk.Attach(client, producer.Context{ProducerID: *producerID}, gosdk.Options{})
	}
	var session *mcp.ClientSession
	var err error
	switch {
	case *inProcess:
		session, err = testserver.Connect(ctx, client)
	case *url != "":
		httpClient, cerr := httpClientFor(*tokenFile, *caFile)
		if cerr != nil {
			return cerr
		}
		session, err = client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: *url, HTTPClient: httpClient}, nil)
	case *cmd != "":
		parts := strings.Fields(*cmd)
		session, err = client.Connect(ctx, &mcp.CommandTransport{Command: exec.Command(parts[0], parts[1:]...)}, nil)
	default:
		return errors.New("probe needs -url, -cmd or -testserver")
	}
	if err != nil {
		return err
	}
	defer session.Close()

	var result any
	var rpcErr *jsonrpc.Error
	var entry any
	var list string
	received := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
	switch rest[0] {
	case "tools":
		res, err := session.ListTools(ctx, nil)
		if err != nil {
			return err
		}
		result = res
		list = "tools"
		entry = res.Tools
	case "resources":
		res, err := session.ListResources(ctx, nil)
		if err != nil {
			return err
		}
		result = res
	case "prompts":
		res, err := session.ListPrompts(ctx, nil)
		if err != nil {
			return err
		}
		result = res
	case "call":
		if len(rest) < 2 {
			return errors.New("call needs a tool name")
		}
		// MCP servers expect an arguments object; send {} when none is given.
		arguments := json.RawMessage(`{}`)
		if len(rest) > 2 {
			arguments = json.RawMessage(rest[2])
		}
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: rest[1], Arguments: arguments})
		if err != nil {
			if !errors.As(err, &rpcErr) {
				return err
			}
		}
		result = res
		list = "calls"
		entry = recordedCall(*id, rest[1], arguments, received, res, rpcErr)
	case "read":
		if len(rest) < 2 {
			return errors.New("read needs a uri")
		}
		res, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: rest[1]})
		if err != nil {
			if !errors.As(err, &rpcErr) {
				return err
			}
		}
		result = res
		list = "reads"
		entry = recordedRead(*id, rest[1], *purpose, *query, lastModified(ctx, session, rest[1]), received, res, rpcErr)
	case "prompt":
		if len(rest) < 2 {
			return errors.New("prompt needs a name")
		}
		arguments := map[string]string{}
		if len(rest) > 2 {
			if err := json.Unmarshal([]byte(rest[2]), &arguments); err != nil {
				return err
			}
		}
		res, err := session.GetPrompt(ctx, &mcp.GetPromptParams{Name: rest[1], Arguments: arguments})
		if err != nil {
			return err
		}
		result = res
		list = "prompts"
		entry = map[string]any{"id": *id, "name": rest[1], "received_at": received, "result": res}
	default:
		return fmt.Errorf("unknown request %q", rest[0])
	}

	out := map[string]any{"result": result}
	if rpcErr != nil {
		out = map[string]any{"error": map[string]any{"code": rpcErr.Code, "message": rpcErr.Message, "data": rpcErr.Data}}
	}
	pretty, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(pretty))
	if binding != nil {
		if err := printBatch(binding); err != nil {
			return err
		}
	}
	if *record == "" || entry == nil {
		return nil
	}
	return appendRecord(*record, list, entry, session.InitializeResult().ServerInfo)
}

// printBatch prints what the binding mapped from the request: the batch,
// the report and, after a tools/list, the proposals with their freshness.
func printBatch(b *gosdk.Binding) error {
	batch, report := b.Batch()
	if err := producer.Validate(batch); err != nil {
		return fmt.Errorf("batch does not validate: %w", err)
	}
	out := map[string]any{"batch": batch, "report": report}
	if proposals, fresh, err := b.Proposals(); err != nil {
		return err
	} else if proposals != nil {
		out["proposals"] = map[string]any{"fresh": fresh, "proposals": proposals}
	}
	pretty, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(pretty))
	return nil
}

func rpcError(e *jsonrpc.Error) map[string]any {
	m := map[string]any{"code": e.Code, "message": e.Message}
	if len(e.Data) > 0 {
		m["data"] = e.Data
	}
	return m
}

func recordedCall(id, tool string, arguments json.RawMessage, received string, res *mcp.CallToolResult, e *jsonrpc.Error) map[string]any {
	m := map[string]any{"id": id, "tool": tool, "received_at": received}
	if len(arguments) > 0 {
		m["arguments"] = arguments
	}
	if e != nil {
		m["error"] = rpcError(e)
	} else {
		m["result"] = res
	}
	return m
}

// lastModified finds the resource's lastModified annotation in resources/list,
// which the host has at read time and the read result does not carry.
func lastModified(ctx context.Context, session *mcp.ClientSession, uri string) string {
	for r, err := range session.Resources(ctx, nil) {
		if err != nil {
			return ""
		}
		if r.URI == uri && r.Annotations != nil {
			return r.Annotations.LastModified
		}
	}
	return ""
}

func recordedRead(id, uri, purpose, query, modified, received string, res *mcp.ReadResourceResult, e *jsonrpc.Error) map[string]any {
	m := map[string]any{"id": id, "uri": uri, "received_at": received}
	if purpose != "" {
		m["purpose"] = purpose
	}
	if query != "" {
		m["query"] = query
	}
	if modified != "" {
		m["last_modified"] = modified
	}
	if e != nil {
		m["error"] = rpcError(e)
	} else {
		m["result"] = res
	}
	return m
}

// recordedFrom adds this server to recorded_from: one object for one
// server, a list once entries come from more than one.
func recordedFrom(existing any, server map[string]any) any {
	var servers []any
	switch e := existing.(type) {
	case map[string]any:
		servers = []any{e}
	case []any:
		servers = e
	}
	for _, s := range servers {
		if m, ok := s.(map[string]any); ok && m["server"] == server["server"] && m["version"] == server["version"] {
			return existing
		}
	}
	servers = append(servers, server)
	if len(servers) == 1 {
		return servers[0]
	}
	return servers
}

// appendRecord adds entry to the named list of an input.json, creating the
// file with an empty context when it does not exist, and notes the server in
// recorded_from.
func appendRecord(path, list string, entry any, server *mcp.Implementation) error {
	doc := map[string]any{
		"context": map[string]any{"producer_id": "", "scope": map[string]any{}, "verified": false, "received_at": ""},
		"options": map[string]any{},
		"calls":   []any{}, "reads": []any{}, "prompts": []any{},
	}
	if body, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(body, &doc); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	if server != nil {
		doc["recorded_from"] = recordedFrom(doc["recorded_from"], map[string]any{"server": server.Name, "version": server.Version})
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return err
	}
	if list == "tools" {
		tools, _ := doc["tools"].(map[string]any)
		if tools == nil {
			tools = map[string]any{"allowlist": map[string]any{}, "request": map[string]any{}}
		}
		tools["list"] = generic
		doc["tools"] = tools
	} else {
		items, _ := doc[list].([]any)
		doc[list] = append(items, generic)
	}
	pretty, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(pretty, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "recorded %s into %s\n", list, path)
	return nil
}

// httpClientFor builds the HTTP client for -url: the bearer token from
// tokenFile on every request, and the CA from caFile trusted for TLS. Both
// are optional; with neither it returns nil and the SDK uses its default.
func httpClientFor(tokenFile, caFile string) (*http.Client, error) {
	if tokenFile == "" && caFile == "" {
		return nil, nil
	}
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
	return &http.Client{Transport: rt}, nil
}

// bearer adds the Authorization header to every request.
type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(req)
}
