package gosdk

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

// TestEverything runs against @modelcontextprotocol/server-everything over
// Streamable HTTP when MCP_EVERYTHING_URL names its endpoint, for example
// http://localhost:3001/mcp after
//
//	npx -y @modelcontextprotocol/server-everything@2.4.1 streamableHttp
//
// It checks the cross-server behaviour the in-process server cannot: the
// server's own list_changed and resources/updated notifications reach the
// binding, and a batch taken before them does not change.
func TestEverything(t *testing.T) {
	url := os.Getenv("MCP_EVERYTHING_URL")
	if url == "" {
		t.Skip("MCP_EVERYTHING_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "host", Version: "0"}, ClientOptions(nil))
	b := Attach(client, producer.Context{ProducerID: "everything"}, Options{})
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	if _, err := session.ListTools(ctx, nil); err != nil {
		t.Fatal(err)
	}
	proposals, fresh, err := b.Proposals()
	if err != nil || !fresh || len(proposals) == 0 {
		t.Fatalf("proposals %d fresh %v err %v", len(proposals), fresh, err)
	}
	if _, err := session.ListResources(ctx, nil); err != nil {
		t.Fatal(err)
	}
	const doc = "demo://resource/static/document/structure.md"
	if _, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: doc}); err != nil {
		t.Fatal(err)
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get-structured-content", Arguments: map[string]any{"location": "Chicago"}}); err != nil {
		t.Fatal(err)
	}
	frozen, report := b.Batch()
	if err := producer.Validate(frozen); err != nil {
		t.Fatal(err)
	}
	if len(frozen.Items) != 2 || frozen.Items[0].Expires == "" || len(report.Suppressed) != 0 {
		t.Fatalf("items %d suppressed %d", len(frozen.Items), len(report.Suppressed))
	}
	before := frozen.Items[0].SourceVersion

	// trigger-list-changed makes the server send tools/list_changed.
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "trigger-list-changed", Arguments: map[string]any{"list": "tools"}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		_, fresh, _ := b.Proposals()
		return !fresh
	})
	if _, err := session.ListTools(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, fresh, _ := b.Proposals(); !fresh {
		t.Error("not fresh after re-listing")
	}

	// trigger-resource-update makes the server send resources/updated for a
	// subscribed URI; the kept read is dropped and the next read is sent.
	if err := session.Subscribe(ctx, &mcp.SubscribeParams{URI: doc}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "trigger-resource-update", Arguments: map[string]any{"uri": doc}}); err != nil {
			t.Fatal(err)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		_, kept := b.kept[doc]
		return !kept
	})
	b.Batch() // drop the trigger calls' items
	if _, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: doc}); err != nil {
		t.Fatal(err)
	}
	after, _ := b.Batch()
	if len(after.Items) != 1 || after.Items[0].ID == frozen.Items[0].ID {
		t.Errorf("read after update: %+v", after.Items)
	}
	// The frozen batch is a value the binding no longer holds.
	if frozen.Items[0].SourceVersion != before || len(frozen.Items) != 2 {
		t.Error("frozen batch changed")
	}
}
