package gosdk

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/contextwindowarchitecture/mcp-producer-go/canon"
	"github.com/contextwindowarchitecture/mcp-producer-go/conformance/testserver"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

// clock is a settable Now for the binding.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

var start = time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)

type fixture struct {
	ctx     context.Context
	server  *mcp.Server
	session *mcp.ClientSession
	binding *Binding
	clock   *clock
}

func attach(t *testing.T, opts Options) *fixture {
	t.Helper()
	return attachWith(t, mcp.NewClient(&mcp.Implementation{Name: "host", Version: "0"}, nil), opts)
}

func attachWith(t *testing.T, client *mcp.Client, opts Options) *fixture {
	t.Helper()
	c := &clock{start}
	opts.Now = c.now
	ctx := context.Background()
	b := Attach(client, producer.Context{ProducerID: "test-mcp", Scope: producer.Scope{Tenant: "acme", User: "u_91"}}, opts)
	s := testserver.New()
	session, err := testserver.ConnectServer(ctx, s, client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return &fixture{ctx: ctx, server: s, session: session, binding: b, clock: c}
}

func (f *fixture) call(t *testing.T, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := f.session.CallTool(f.ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

func (f *fixture) batch(t *testing.T) (*producer.Batch, producer.Report) {
	t.Helper()
	batch, report := f.binding.Batch()
	if err := producer.Validate(batch); err != nil {
		t.Fatalf("batch does not validate: %v", err)
	}
	return batch, report
}

func TestProposalsFromToolsList(t *testing.T) {
	f := attach(t, Options{})
	if _, fresh, _ := f.binding.Proposals(); fresh {
		t.Error("fresh before any tools/list")
	}
	if _, err := f.session.ListTools(f.ctx, nil); err != nil {
		t.Fatal(err)
	}
	proposals, fresh, err := f.binding.Proposals()
	if err != nil || !fresh || len(proposals) != len(f.binding.Tools()) || len(proposals) == 0 {
		t.Fatalf("proposals %d fresh %v err %v", len(proposals), fresh, err)
	}
	if proposals[0].ID != "tool:test-mcp/"+proposals[0].Name || len(proposals[0].Hash) != 64 {
		t.Errorf("%+v", proposals[0])
	}
	// The test server lists tools for an hour.
	f.clock.t = start.Add(2 * time.Hour)
	if _, fresh, _ := f.binding.Proposals(); fresh {
		t.Error("fresh after ttlMs elapsed")
	}
}

func TestCallsBecomeItems(t *testing.T) {
	f := attach(t, Options{})
	if _, err := f.session.ListTools(f.ctx, nil); err != nil {
		t.Fatal(err)
	}
	f.call(t, "echo_structured", map[string]any{"text": "hat"})
	f.call(t, "text_blocks", nil)
	f.call(t, "is_error_structured", nil)
	f.call(t, "audio", nil)
	f.call(t, "image_only", nil)
	f.call(t, "embedded_resource", nil)
	if _, err := f.session.CallTool(f.ctx, &mcp.CallToolParams{Name: "no_such_tool", Arguments: map[string]any{}}); err == nil {
		t.Fatal("unknown tool did not fail")
	}
	batch, report := f.batch(t)
	ids := map[string]producer.Item{}
	for _, it := range batch.Items {
		ids[it.ID] = it
	}
	want := []string{"call_1", "call_2", "call_3", "call_4", "call_6", "call_6#1", "call_6#2"}
	for _, id := range want {
		if _, ok := ids[id]; !ok {
			t.Errorf("missing item %s in %v", id, keys(ids))
		}
	}
	if len(batch.Items) != len(want) {
		t.Errorf("%d items, want %d", len(batch.Items), len(want))
	}
	if ids["call_1"].Body != `{"echo":"hat","length":3}` || ids["call_1"].Source != "mcp:echo_structured?"+argsHash(t, `{"text":"hat"}`) {
		t.Errorf("%+v", ids["call_1"])
	}
	if !strings.Contains(ids["call_3"].Body, `{"code":404,"reason":"NotFound"}`) || ids["call_3"].Lineage != "extracted" {
		t.Errorf("%+v", ids["call_3"])
	}
	if ids["call_6#1"].SourceVersion != testserver.LastModified || ids["call_6#1"].Source != "test://docs/a.md" {
		t.Errorf("%+v", ids["call_6#1"])
	}
	for _, it := range batch.Items {
		if it.Freshness != start.Format(time.RFC3339Nano) || it.Scope == nil || it.Scope.Tenant != "acme" {
			t.Errorf("%s freshness %s scope %+v", it.ID, it.Freshness, it.Scope)
		}
	}
	whys := map[string]int{}
	for _, s := range report.Suppressed {
		whys[s.Why]++
	}
	// audio (1), image_only (1 + empty result), the blob embedded in call_6, the unknown tool.
	if whys[producer.WhyNonText] != 3 || whys[producer.WhyEmptyResult] != 1 || whys[producer.WhyRPCError] != 1 {
		t.Errorf("%+v", report.Suppressed)
	}
	if b2, r2 := f.binding.Batch(); len(b2.Items) != 0 || len(r2.Suppressed) != 0 {
		t.Error("Batch did not reset")
	}
}

func TestReadOnlyHintKeysSource(t *testing.T) {
	f := attach(t, Options{Producer: producer.Options{KeyByCallFromAnnotations: true}})
	f.binding.ctx.Verified = true
	f.binding.mapper = producer.New(f.binding.ctx, f.binding.opts.Producer, f.binding.opts.Hooks)
	if _, err := f.session.ListTools(f.ctx, nil); err != nil {
		t.Fatal(err)
	}
	f.call(t, "add_to_basket", map[string]any{"text": "hat"})
	f.call(t, "echo_structured", map[string]any{"text": "hat"})
	batch, _ := f.batch(t)
	if !strings.HasSuffix(batch.Items[0].Source, "#call_1") || strings.Contains(batch.Items[1].Source, "#") {
		t.Errorf("%s / %s", batch.Items[0].Source, batch.Items[1].Source)
	}
}

func TestReadsAndKeptItems(t *testing.T) {
	f := attach(t, Options{Hooks: producer.Hooks{
		Rerank: func(producer.Read, wire.ResourceContents, string) (float64, bool) { return 0.7, true },
	}})
	if _, err := f.session.ListResources(f.ctx, nil); err != nil {
		t.Fatal(err)
	}
	read := func(ctx context.Context, uri string) {
		if _, err := f.session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri}); err != nil {
			t.Fatalf("%s: %v", uri, err)
		}
	}
	read(f.ctx, "test://static/doc.md")                               // ttlMs one hour
	read(ForKnowledge(f.ctx, "plans"), "test://private/profile.json") // ttlMs one minute
	read(f.ctx, "test://live/status.txt")                             // ttlMs 0
	read(f.ctx, "test://blob/pixel.png")
	batch, report := f.batch(t)
	if len(batch.Items) != 3 {
		t.Fatalf("%d items: %s", len(batch.Items), ids(batch))
	}
	doc, knowledge, live := batch.Items[0], batch.Items[1], batch.Items[2]
	if doc.ID != "read_1#0" || doc.SourceVersion != testserver.LastModified || doc.Expires != start.Add(time.Hour).Format(time.RFC3339Nano) {
		t.Errorf("%+v", doc)
	}
	if knowledge.Slot != producer.SlotKnowledge || knowledge.Relevance == nil || *knowledge.Relevance != 0.7 || knowledge.Authority != "reference_only" {
		t.Errorf("%+v", knowledge)
	}
	if live.Expires != "" {
		t.Errorf("ttlMs 0 gave expires %s", live.Expires)
	}
	if len(report.Suppressed) != 1 || report.Suppressed[0].Why != producer.WhyNonText || report.Suppressed[0].URI != "test://blob/pixel.png" {
		t.Errorf("%+v", report.Suppressed)
	}

	// Ten minutes on, the SDK still serves doc.md from its cache and the
	// middleware does not see the read; the binding carries the item. The
	// profile's minute has elapsed, so its item is gone.
	f.clock.t = start.Add(10 * time.Minute)
	read(f.ctx, "test://static/doc.md")
	batch, _ = f.batch(t)
	if len(batch.Items) != 1 || batch.Items[0].ID != "read_1#0" || batch.Items[0].Freshness != start.Format(time.RFC3339Nano) {
		t.Errorf("kept items: %s", ids(batch))
	}
	// The expired read is excluded as expired in this batch and absent from the next.
	if len(batch.Excluded) != 1 || batch.Excluded[0] != (producer.Excluded{ItemID: "read_2#0", Reason: "expired", Stage: "producer"}) {
		t.Errorf("expired rows: %+v", batch.Excluded)
	}
	if batch, _ = f.batch(t); len(batch.Excluded) != 0 || len(batch.Items) != 1 {
		t.Errorf("after the expired row: %d items, %+v", len(batch.Items), batch.Excluded)
	}
	// resources/updated drops the kept items and empties the SDK cache. The
	// SDK's Subscribe returns before the server has registered the listen,
	// so the update is repeated until the binding has seen it.
	if err := f.session.Subscribe(f.ctx, &mcp.SubscribeParams{URI: "test://static/doc.md"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		if err := f.server.ResourceUpdated(f.ctx, &mcp.ResourceUpdatedNotificationParams{URI: "test://static/doc.md"}); err != nil {
			t.Fatal(err)
		}
		f.binding.mu.Lock()
		defer f.binding.mu.Unlock()
		_, kept := f.binding.kept["test://static/doc.md"]
		return !kept
	})
	// The next read is sent, mapped and kept again, with the new receipt time.
	read(f.ctx, "test://static/doc.md")
	batch, _ = f.batch(t)
	if len(batch.Items) != 1 || batch.Items[0].Freshness != f.clock.t.Format(time.RFC3339Nano) {
		t.Errorf("after update: %s", ids(batch))
	}
	f.clock.t = start.Add(20 * time.Minute)
	batch, _ = f.batch(t)
	if len(batch.Items) != 1 || batch.Items[0].Freshness != start.Add(10*time.Minute).Format(time.RFC3339Nano) {
		t.Errorf("kept after update: %s", ids(batch))
	}
}

func TestDropCachedReads(t *testing.T) {
	f := attach(t, Options{DropCachedReads: true})
	if _, err := f.session.ReadResource(f.ctx, &mcp.ReadResourceParams{URI: "test://static/doc.md"}); err != nil {
		t.Fatal(err)
	}
	if batch, _ := f.batch(t); len(batch.Items) != 1 {
		t.Fatalf("%s", ids(batch))
	}
	if batch, _ := f.batch(t); len(batch.Items) != 0 {
		t.Errorf("items carried with DropCachedReads: %s", ids(batch))
	}
}

func TestToolsListChanged(t *testing.T) {
	// The SDK subscribes to list_changed only with a handler set; ClientOptions supplies one.
	f := attachWith(t, mcp.NewClient(&mcp.Implementation{Name: "host", Version: "0"}, ClientOptions(nil)), Options{})
	first, err := f.session.ListTools(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The SDK serves the second list from its own cache within ttlMs; the
	// snapshot stays the first list.
	second, err := f.session.ListTools(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if second != first || len(f.binding.Tools()) != len(first.Tools) {
		t.Error("second tools/list within ttlMs was not the cached one")
	}
	// Adding a tool makes the server send tools/list_changed.
	f.server.AddTool(&mcp.Tool{Name: "late", Description: "Added after connect.", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "late"}}}, nil
		})
	waitFor(t, func() bool {
		_, fresh, _ := f.binding.Proposals()
		return !fresh
	})
	third, err := f.session.ListTools(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if third == first || len(third.Tools) != len(first.Tools)+1 {
		t.Errorf("stale list served: %d tools", len(third.Tools))
	}
	if proposals, fresh, _ := f.binding.Proposals(); !fresh || len(proposals) != len(first.Tools)+1 {
		t.Errorf("fresh %v proposals %d", fresh, len(proposals))
	}
}

func TestWithoutHandlersNoListChanged(t *testing.T) {
	f := attach(t, Options{})
	if _, err := f.session.ListTools(f.ctx, nil); err != nil {
		t.Fatal(err)
	}
	f.server.AddTool(&mcp.Tool{Name: "late", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		})
	time.Sleep(100 * time.Millisecond)
	if _, fresh, _ := f.binding.Proposals(); !fresh {
		t.Error("a client without handlers is not subscribed and must stay fresh")
	}
}

func TestPromptEmbeddedResource(t *testing.T) {
	f := attach(t, Options{})
	if _, err := f.session.GetPrompt(f.ctx, &mcp.GetPromptParams{Name: "review"}); err != nil {
		t.Fatal(err)
	}
	batch, _ := f.batch(t)
	if len(batch.Items) != 1 || batch.Items[0].ID != "prompt_1#1.0" || batch.Items[0].Source != "test://static/doc.md" {
		t.Errorf("%+v", batch.Items)
	}
}

func TestCustomIDs(t *testing.T) {
	f := attach(t, Options{ID: func(method string, n int) string {
		return "obs:" + method[strings.Index(method, "/")+1:] + "_" + string(rune('0'+n))
	}})
	f.call(t, "text_blocks", nil)
	batch, _ := f.batch(t)
	if batch.Items[0].ID != "obs:call_1" {
		t.Errorf("%s", batch.Items[0].ID)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in 5s")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func ids(b *producer.Batch) []string {
	var out []string
	for _, it := range b.Items {
		out = append(out, it.ID)
	}
	return out
}

func keys(m map[string]producer.Item) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func argsHash(t *testing.T, args string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(args), &v); err != nil {
		t.Fatal(err)
	}
	c, err := canon.Value(v)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(canon.Version(c), "sha256:")
}
