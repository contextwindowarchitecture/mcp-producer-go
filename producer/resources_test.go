package producer

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/contextwindowarchitecture/mcp-producer-go/canon"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

func readResult(t *testing.T, src string) *wire.ReadResourceResult {
	t.Helper()
	var r wire.ReadResourceResult
	if err := json.Unmarshal([]byte(src), &r); err != nil {
		t.Fatal(err)
	}
	return &r
}

func read(t *testing.T, id, uri, src string) Read {
	t.Helper()
	return Read{ID: id, URI: uri, Result: readResult(t, src), ReceivedAt: received}
}

func mapRead(t *testing.T, m *Mapper, r Read) ([]Item, []Suppressed) {
	t.Helper()
	items, suppressed, err := m.MapResource(r)
	if err != nil {
		t.Fatal(err)
	}
	b := NewBatch()
	b.Add(items...)
	if err := Validate(b); err != nil {
		t.Fatalf("batch not valid: %v\n%s", err, mustJSON(b))
	}
	return items, suppressed
}

func TestReadDefaults(t *testing.T) {
	m := mapper()
	items, suppressed := mapRead(t, m, read(t, "r1", "file:///a.md", `{"contents":[{"uri":"file:///a.md","mimeType":"text/markdown","text":"# A"}]}`))
	if len(items) != 1 || len(suppressed) != 0 {
		t.Fatalf("%s %+v", mustJSON(items), suppressed)
	}
	it := items[0]
	if it.ID != "r1#0" || it.Slot != SlotToolResults || it.Authority != "observation" || it.Source != "file:///a.md" {
		t.Errorf("%+v", it)
	}
	if it.SourceVersion != canon.Version([]byte("# A")) || it.Freshness != "2026-09-22T11:59:30Z" || it.Expires != "" || it.Relevance != nil {
		t.Errorf("%+v", it)
	}
	if it.Eligibility != "crm-mcp resource file:///a.md" || it.Scope == nil || it.Scope.User != "u_91" || it.InjectionRisk != "untrusted_content" {
		t.Errorf("%+v", it)
	}
}

func TestReadTTLAndLastModified(t *testing.T) {
	m := mapper()
	items, _ := mapRead(t, m, read(t, "r1", "u", `{"ttlMs":1500,"contents":[{"uri":"u","text":"a"},{"uri":"u","text":"b"}]}`))
	if len(items) != 2 || items[0].ID != "r1#0" || items[1].ID != "r1#1" {
		t.Fatalf("%s", mustJSON(items))
	}
	if items[0].Expires != "2026-09-22T11:59:31.5Z" || items[1].Expires != items[0].Expires {
		t.Errorf("expires %q %q", items[0].Expires, items[1].Expires)
	}
	if items[0].SourceVersion != canon.Version([]byte("a")) || items[1].SourceVersion != canon.Version([]byte("b")) {
		t.Errorf("versions %q %q", items[0].SourceVersion, items[1].SourceVersion)
	}
	// The listing's lastModified, which the host passes, replaces the hash.
	r := read(t, "r3", "u", `{"contents":[{"uri":"u","text":"a"}]}`)
	r.LastModified = "2026-01-02T03:04:05Z"
	items, _ = mapRead(t, m, r)
	if items[0].SourceVersion != "2026-01-02T03:04:05Z" {
		t.Errorf("version %q", items[0].SourceVersion)
	}
	// ttlMs 0 means re-read before each freeze, not an expired item.
	items, _ = mapRead(t, m, read(t, "r2", "u", `{"ttlMs":0,"contents":[{"uri":"u","text":"a"}]}`))
	if items[0].Expires != "" {
		t.Errorf("expires %q", items[0].Expires)
	}
}

func TestReadKnowledge(t *testing.T) {
	m := mapper()
	r := read(t, "r1", "u", `{"contents":[{"uri":"u","text":"policy text"}]}`)
	r.Purpose, r.Query = PurposeKnowledge, "refunds"

	// Without a reranker the item falls back to tool_results and the
	// fallback is reported.
	items, suppressed := mapRead(t, m, r)
	if items[0].Slot != SlotToolResults || items[0].Relevance != nil || len(suppressed) != 1 || suppressed[0].Why != WhyNoRerank {
		t.Errorf("%s %+v", mustJSON(items), suppressed)
	}

	m.Hooks.Rerank = func(rd Read, c wire.ResourceContents, body string) (float64, bool) {
		if rd.Query != "refunds" || body != "policy text" {
			t.Errorf("rerank got %q %q", rd.Query, body)
		}
		return 0.91, true
	}
	items, suppressed = mapRead(t, m, r)
	it := items[0]
	if it.Slot != SlotKnowledge || it.Authority != "reference_only" || it.Relevance == nil || *it.Relevance != 0.91 || len(suppressed) != 0 {
		t.Errorf("%s %+v", mustJSON(items), suppressed)
	}

	m.Hooks.Rerank = func(Read, wire.ResourceContents, string) (float64, bool) { return 0, false }
	items, suppressed = mapRead(t, m, r)
	if items[0].Slot != SlotToolResults || len(suppressed) != 1 {
		t.Errorf("declined rerank: %s %+v", mustJSON(items), suppressed)
	}
}

func TestReadCacheScope(t *testing.T) {
	m := mapper()
	items, _ := mapRead(t, m, read(t, "r1", "u", `{"cacheScope":"private","contents":[{"uri":"u","text":"a"}]}`))
	if items[0].Scope == nil || items[0].Scope.Tenant != "northwind" {
		t.Errorf("private scope %+v", items[0].Scope)
	}
	// Private content with no tenant or user in the context is an error.
	if _, _, err := New(Context{ProducerID: "p", Scope: Scope{Task: "t"}}, Options{}, Hooks{}).MapResource(read(t, "r2", "u", `{"cacheScope":"private","contents":[{"uri":"u","text":"a"}]}`)); err == nil {
		t.Error("private read without tenant or user accepted")
	}
	// Public content carries the full scope unless the host sets PublicScope.
	items, _ = mapRead(t, m, read(t, "r3", "u", `{"cacheScope":"public","contents":[{"uri":"u","text":"a"}]}`))
	if items[0].Scope == nil || items[0].Scope.User != "u_91" {
		t.Errorf("public scope %+v", items[0].Scope)
	}
	m.Options.PublicScope = &Scope{Tenant: "northwind"}
	items, _ = mapRead(t, m, read(t, "r4", "u", `{"cacheScope":"public","contents":[{"uri":"u","text":"a"}]}`))
	if items[0].Scope == nil || items[0].Scope.Tenant != "northwind" || items[0].Scope.User != "" {
		t.Errorf("public scope %+v", items[0].Scope)
	}
	m.Options.PublicScope = &Scope{}
	items, _ = mapRead(t, m, read(t, "r5", "u", `{"cacheScope":"public","contents":[{"uri":"u","text":"a"}]}`))
	if items[0].Scope != nil {
		t.Errorf("public scope %+v", items[0].Scope)
	}
}

func TestReadSuppression(t *testing.T) {
	m := mapper()
	// Read contents carry no annotations in the MCP schema, so nothing in a
	// read is audience-gated; a blob without a describer is the one drop.
	items, suppressed := mapRead(t, m, read(t, "r1", "u", `{"contents":[
	  {"uri":"u/a","text":"a"},
	  {"uri":"u/b","blob":"AAAA","mimeType":"application/pdf"},
	  {"uri":"u/c","text":"c"}]}`))
	if len(items) != 2 || items[0].ID != "r1#0" || items[1].ID != "r1#2" {
		t.Errorf("%s", mustJSON(items))
	}
	if len(suppressed) != 1 || suppressed[0].Why != WhyNonText || suppressed[0].URI != "u/b" || suppressed[0].ReadID != "r1" || suppressed[0].Block != 1 {
		t.Errorf("%+v", suppressed)
	}
	m.Hooks.DescribeResource = func(Read, wire.ResourceContents) (string, string) { return "a two-page invoice", "extracted" }
	items, _ = mapRead(t, m, read(t, "r2", "u", `{"contents":[{"uri":"u/b","blob":"AAAA"}]}`))
	if len(items) != 1 || items[0].Body != "a two-page invoice" || items[0].Lineage != "extracted" {
		t.Errorf("%s", mustJSON(items))
	}

	_, suppressed, err := m.MapResource(Read{ID: "r3", URI: "u", Error: &wire.Error{Code: -32002, Message: "not found"}, ReceivedAt: received})
	if err != nil || len(suppressed) != 1 || suppressed[0].Why != WhyRPCError || suppressed[0].URI != "u" {
		t.Errorf("%+v %v", suppressed, err)
	}
	_, suppressed, err = m.MapResource(read(t, "r4", "u", `{"contents":[]}`))
	if err != nil || len(suppressed) != 1 || suppressed[0].Why != WhyEmptyResult {
		t.Errorf("%+v %v", suppressed, err)
	}
	for _, bad := range []Read{
		{URI: "u", Result: readResult(t, `{"contents":[]}`), ReceivedAt: received},
		{ID: "r", Result: readResult(t, `{"contents":[]}`), ReceivedAt: received},
		{ID: "r", URI: "u", Result: readResult(t, `{"contents":[]}`)},
		{ID: "r", URI: "u", ReceivedAt: received},
		{ID: "r", URI: "u", Purpose: "other", Result: readResult(t, `{"contents":[]}`), ReceivedAt: received},
	} {
		if _, _, err := m.MapResource(bad); err == nil {
			t.Errorf("no error for %+v", bad)
		}
	}
}

func TestReadSourceHook(t *testing.T) {
	m := mapper()
	m.Hooks.ReadSource = func(r Read, c wire.ResourceContents) string { return "k8s:in-cluster/v1/Pod/ns/" + c.URI }
	items, _ := mapRead(t, m, read(t, "r1", "api-1", `{"contents":[{"uri":"api-1","text":"a"}]}`))
	if items[0].Source != "k8s:in-cluster/v1/Pod/ns/api-1" {
		t.Errorf("source %s", items[0].Source)
	}
}

func TestResourceItems(t *testing.T) {
	m := mapper()
	var r wire.GetPromptResult
	if err := json.Unmarshal([]byte(`{"messages":[
	  {"role":"user","content":{"type":"text","text":"Summarise this"}},
	  {"role":"user","content":[
	    {"type":"resource","resource":{"uri":"file:///a.md","text":"# A"},"annotations":{"lastModified":"2026-01-02T03:04:05Z"}},
	    {"type":"resource","resource":{"uri":"file:///b.bin","blob":"AAAA"}},
	    {"type":"resource","resource":{"uri":"file:///c.md","text":"c"},"annotations":{"audience":["user"]}}]},
	  {"role":"assistant","content":{"type":"text","text":"Sure"}}
	]}`), &r); err != nil {
		t.Fatal(err)
	}
	items, suppressed, err := m.ResourceItems(Prompt{ID: "p1", Name: "summarise", Result: &r, ReceivedAt: received})
	if err != nil {
		t.Fatal(err)
	}
	b := NewBatch()
	b.Add(items...)
	if err := Validate(b); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("%s", mustJSON(items))
	}
	it := items[0]
	if it.ID != "p1#1.0" || it.Source != "file:///a.md" || it.SourceVersion != "2026-01-02T03:04:05Z" || it.Body != "# A" || it.Slot != SlotToolResults {
		t.Errorf("%+v", it)
	}
	if it.Eligibility != "crm-mcp prompt summarise embedded resource file:///a.md" {
		t.Errorf("eligibility %q", it.Eligibility)
	}
	if len(suppressed) != 2 || suppressed[0].Why != WhyNonText || suppressed[0].PromptID != "p1" || suppressed[1].Why != WhyAudienceUser {
		t.Errorf("%+v", suppressed)
	}
	for _, bad := range []Prompt{
		{Name: "n", Result: &r, ReceivedAt: received},
		{ID: "p", Name: "n", ReceivedAt: received},
		{ID: "p", Name: "n", Result: &r},
	} {
		if _, _, err := m.ResourceItems(bad); err == nil {
			t.Errorf("no error for %+v", bad)
		}
	}
	bad := wire.GetPromptResult{Messages: []wire.PromptMessage{{Role: "user", Content: json.RawMessage(`5`)}}}
	if _, _, err := m.ResourceItems(Prompt{ID: "p", Result: &bad, ReceivedAt: time.Now()}); err == nil {
		t.Error("malformed message accepted")
	}
}
