// Package testserver is an in-process MCP server, built on the official Go
// SDK, that returns the result shapes the reference server never emits:
// embedded resources, resource links, annotated blocks, images, audio, a
// Kubernetes-style error with structuredContent, paged tables, cache hints
// on reads and a prompt with an embedded resource. The producer's fixtures
// and the middleware tests record from it.
package testserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Name and Version identify the server in its initialize result.
const (
	Name    = "mcp-producer-testserver"
	Version = "0.1.0"
)

// LastModified is the lastModified annotation the embedded resources carry.
const LastModified = "2026-01-02T03:04:05Z"

// tinyPNG is a 1x1 transparent PNG.
var tinyPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 0x49, 0x48, 0x44, 0x52, 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89, 0, 0, 0, 0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0, 1, 0, 0, 5, 0, 1, 0x0d, 0x0a, 0x2d, 0xb4, 0, 0, 0, 0, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82}

// New builds the server with every tool, resource and prompt.
func New() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: Name, Version: Version}, &mcp.ServerOptions{
		Instructions: "Test shapes for the CWA MCP producer.",
		SetCacheable: cacheable,
		// Subscriptions are accepted so that resources/updated can be tested.
		SubscribeHandler:   func(context.Context, *mcp.SubscribeRequest) error { return nil },
		UnsubscribeHandler: func(context.Context, *mcp.UnsubscribeRequest) error { return nil },
	})
	addTools(s)
	addResources(s)
	addPrompts(s)
	return s
}

// cacheable sets ttlMs and cacheScope per request: tools/list is fresh for
// an hour; reads under test://static/ are public for an hour, under
// test://private/ private for a minute, and anything else uncached.
func cacheable(ctx context.Context, req mcp.Request, c *mcp.Cacheable) {
	switch p := req.GetParams().(type) {
	case *mcp.ListToolsParams:
		c.TTLMs, c.CacheScope = 3600000, "public"
	case *mcp.ReadResourceParams:
		switch {
		case strings.HasPrefix(p.URI, "test://static/"):
			c.TTLMs, c.CacheScope = 3600000, "public"
		case strings.HasPrefix(p.URI, "test://private/"):
			c.TTLMs, c.CacheScope = 60000, "private"
		}
	}
}

func text(s string) *mcp.TextContent { return &mcp.TextContent{Text: s} }

func addTools(s *mcp.Server) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	obj := map[string]any{"type": "object", "properties": map[string]any{}}
	textArg := map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}, "required": []string{"text"}}
	pageArg := map[string]any{"type": "object", "properties": map[string]any{"continue": map[string]any{"type": "string"}}}

	s.AddTool(&mcp.Tool{Name: "echo_structured", Description: "Echoes text as structured content.", InputSchema: textArg, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var in struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &in)
			structured := map[string]any{"echo": in.Text, "length": len(in.Text)}
			b, _ := json.Marshal(structured)
			return &mcp.CallToolResult{Content: []mcp.Content{text(string(b))}, StructuredContent: structured}, nil
		})

	s.AddTool(&mcp.Tool{Name: "embedded_resource", Description: "Returns two documents and a binary as embedded resources.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{
				text("Two documents and one binary follow."),
				&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "test://docs/a.md", MIMEType: "text/markdown", Text: "# A\n\nFirst document."}, Annotations: &mcp.Annotations{LastModified: LastModified}},
				&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "test://docs/b.md", MIMEType: "text/markdown", Text: "# B\n\nSecond document."}},
				&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "test://blob/pixel.png", MIMEType: "image/png", Blob: tinyPNG}},
			}}, nil
		})

	s.AddTool(&mcp.Tool{Name: "resource_links", Description: "Returns links to resources without their content.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			size := int64(42)
			return &mcp.CallToolResult{Content: []mcp.Content{
				text("See the linked resources."),
				&mcp.ResourceLink{URI: "test://static/doc.md", Name: "doc.md", Description: "The static document", MIMEType: "text/markdown", Size: &size},
				&mcp.ResourceLink{URI: "test://private/profile.json", Name: "profile.json"},
			}}, nil
		})

	s.AddTool(&mcp.Tool{Name: "annotated", Description: "Returns blocks for the user, for the model, and for both.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			high := 0.9
			return &mcp.CallToolResult{Content: []mcp.Content{
				&mcp.TextContent{Text: "Shown to the user only.", Annotations: &mcp.Annotations{Audience: []mcp.Role{"user"}}},
				&mcp.TextContent{Text: "For the model.", Annotations: &mcp.Annotations{Audience: []mcp.Role{"assistant"}, Priority: high}},
				&mcp.TextContent{Text: "For both.", Annotations: &mcp.Annotations{Audience: []mcp.Role{"user", "assistant"}}},
			}}, nil
		})

	s.AddTool(&mcp.Tool{Name: "image", Description: "Returns a caption and an image.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{text("Pods per node."), &mcp.ImageContent{Data: tinyPNG, MIMEType: "image/png"}}}, nil
		})

	s.AddTool(&mcp.Tool{Name: "image_only", Description: "Returns an image and nothing else.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: tinyPNG, MIMEType: "image/png"}}}, nil
		})

	s.AddTool(&mcp.Tool{Name: "audio", Description: "Returns a transcript and audio.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{text("Transcript: all pods ready."), &mcp.AudioContent{Data: []byte{0x52, 0x49, 0x46, 0x46}, MIMEType: "audio/wav"}}}, nil
		})

	s.AddTool(&mcp.Tool{Name: "is_error_text", Description: "Fails with a text error.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{text("failed to get pod: pods \"api-7f9c\" not found")}}, nil
		})

	s.AddTool(&mcp.Tool{Name: "is_error_structured", Description: "Fails like a Kubernetes Status error: text plus {code, reason}.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: true,
				Content:           []mcp.Content{text("failed to get pod: pods \"api-7f9c\" not found")},
				StructuredContent: map[string]any{"code": 404, "reason": "NotFound"}}, nil
		})

	s.AddTool(&mcp.Tool{Name: "pods_table", Description: "Lists pods as a table, in pages of two, like the reference server's pods_list.", InputSchema: pageArg, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var in struct {
				Continue string `json:"continue"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &in)
			columns := []string{"NAMESPACE", "NAME", "READY", "STATUS"}
			pages := map[string][][]string{
				"":      {{"cwa-poc", "api-7f9c", "1/1", "Running"}, {"cwa-poc", "db-0", "1/1", "Running"}},
				"page2": {{"cwa-poc", "worker-5d", "0/1", "Pending"}},
			}
			rows, ok := pages[in.Continue]
			if !ok {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{text("continue token is not valid")}}, nil
			}
			items := make([]map[string]any, 0, len(rows))
			var lines []string
			lines = append(lines, strings.Join(columns, "\t"))
			for _, r := range rows {
				row := map[string]any{}
				for i, c := range columns {
					row[c] = r[i]
				}
				items = append(items, row)
				lines = append(lines, strings.Join(r, "\t"))
			}
			structured := map[string]any{"columns": columns, "items": items}
			if in.Continue == "" {
				structured["continue"] = "page2"
			}
			return &mcp.CallToolResult{Content: []mcp.Content{text(strings.Join(lines, "\n"))}, StructuredContent: structured}, nil
		})

	s.AddTool(&mcp.Tool{Name: "text_blocks", Description: "Returns three text blocks.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{text("Namespace cwa-poc has 3 pods."), text("2 are Running."), text("1 is Pending: worker-5d, unschedulable, insufficient cpu.")}}, nil
		})

	getArg := map[string]any{"type": "object", "properties": map[string]any{
		"apiVersion": map[string]any{"type": "string"}, "kind": map[string]any{"type": "string"},
		"namespace": map[string]any{"type": "string"}, "name": map[string]any{"type": "string"},
	}, "required": []string{"apiVersion", "kind", "name"}}
	s.AddTool(&mcp.Tool{Name: "resources_get", Description: "Gets one object as YAML, like the reference server's resources_get.", InputSchema: getArg, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var in struct {
				APIVersion string `json:"apiVersion"`
				Kind       string `json:"kind"`
				Namespace  string `json:"namespace"`
				Name       string `json:"name"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &in)
			if in.Name != "api-7f9c" {
				return &mcp.CallToolResult{IsError: true,
					Content:           []mcp.Content{text(fmt.Sprintf("failed to get %s: %s %q not found", strings.ToLower(in.Kind), strings.ToLower(in.Kind)+"s", in.Name))},
					StructuredContent: map[string]any{"code": 404, "reason": "NotFound"}}, nil
			}
			yaml := "apiVersion: v1\nkind: Pod\nmetadata:\n  name: api-7f9c\n  namespace: cwa-poc\n  resourceVersion: \"48213907\"\nstatus:\n  phase: Running\n"
			structured := map[string]any{"apiVersion": "v1", "kind": "Pod",
				"metadata": map[string]any{"name": "api-7f9c", "namespace": "cwa-poc", "resourceVersion": "48213907"},
				"status":   map[string]any{"phase": "Running"}}
			return &mcp.CallToolResult{Content: []mcp.Content{text(yaml)}, StructuredContent: structured}, nil
		})

	s.AddTool(&mcp.Tool{Name: "empty", Description: "Returns no content.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{}}, nil
		})

	s.AddTool(&mcp.Tool{Name: "secret", Description: "Returns text that carries a token.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{text("export TOKEN=s3cr3t-token-9f1e\nconnected as u_91")}}, nil
		})

	s.AddTool(&mcp.Tool{Name: "long_log", Description: "Returns 40 log lines.", InputSchema: obj, Annotations: readOnly},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var lines []string
			for i := 1; i <= 40; i++ {
				lines = append(lines, fmt.Sprintf("2026-09-22T11:%02d:00Z api-7f9c line %d: request served", i, i))
			}
			return &mcp.CallToolResult{Content: []mcp.Content{text(strings.Join(lines, "\n"))}}, nil
		})

	s.AddTool(&mcp.Tool{Name: "add_to_basket", Description: "Adds an item to the basket. Not read-only.", InputSchema: textArg, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), IdempotentHint: false}},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var in struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &in)
			return &mcp.CallToolResult{Content: []mcp.Content{text("added " + in.Text)}, StructuredContent: map[string]any{"added": in.Text, "basket_size": 1}}, nil
		})
}

func boolPtr(b bool) *bool { return &b }

func addResources(s *mcp.Server) {
	static := func(uri, mime, body string) mcp.ResourceHandler {
		return func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: mime, Text: body}}}, nil
		}
	}
	s.AddResource(&mcp.Resource{URI: "test://static/doc.md", Name: "doc.md", MIMEType: "text/markdown", Annotations: &mcp.Annotations{LastModified: LastModified}},
		static("test://static/doc.md", "text/markdown", "# Refund policy\n\nPro plans refund in full within 30 days of purchase."))
	s.AddResource(&mcp.Resource{URI: "test://private/profile.json", Name: "profile.json", MIMEType: "application/json"},
		static("test://private/profile.json", "application/json", `{"user":"u_91","plan":"pro"}`))
	s.AddResource(&mcp.Resource{URI: "test://live/status.txt", Name: "status.txt", MIMEType: "text/plain"},
		static("test://live/status.txt", "text/plain", "api-7f9c Running 1/1"))
	s.AddResource(&mcp.Resource{URI: "test://blob/pixel.png", Name: "pixel.png", MIMEType: "image/png"},
		func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "test://blob/pixel.png", MIMEType: "image/png", Blob: tinyPNG}}}, nil
		})
	s.AddResource(&mcp.Resource{URI: "test://multi/bundle", Name: "bundle", MIMEType: "text/plain"},
		func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{
				{URI: "test://multi/bundle/1.txt", MIMEType: "text/plain", Text: "part one"},
				{URI: "test://multi/bundle/2.txt", MIMEType: "text/plain", Text: "part two"},
			}}, nil
		})
}

func addPrompts(s *mcp.Server) {
	s.AddPrompt(&mcp.Prompt{Name: "review", Description: "Review the refund policy."},
		func(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			return &mcp.GetPromptResult{Description: "Review the refund policy.", Messages: []*mcp.PromptMessage{
				{Role: "user", Content: text("Review this policy for gaps.")},
				{Role: "user", Content: &mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "test://static/doc.md", MIMEType: "text/markdown", Text: "# Refund policy\n\nPro plans refund in full within 30 days of purchase."}, Annotations: &mcp.Annotations{LastModified: LastModified}}},
				{Role: "assistant", Content: text("I will look for gaps.")},
			}}, nil
		})
}

// Connect starts a new server over an in-memory transport and returns a
// connected client session, for tests and for the probe.
func Connect(ctx context.Context, client *mcp.Client) (*mcp.ClientSession, error) {
	return ConnectServer(ctx, New(), client)
}

// ConnectServer connects client to s over an in-memory transport. A test
// that needs the server handle, to add a tool or signal a resource update,
// builds the server with New and calls this.
func ConnectServer(ctx context.Context, s *mcp.Server, client *mcp.Client) (*mcp.ClientSession, error) {
	ct, st := mcp.NewInMemoryTransports()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		return nil, err
	}
	return client.Connect(ctx, ct, nil)
}
