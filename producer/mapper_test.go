package producer

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/contextwindowarchitecture/mcp-producer-go/canon"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

var received = time.Date(2026, 9, 22, 11, 59, 30, 0, time.UTC)

func result(t *testing.T, src string) *wire.CallToolResult {
	t.Helper()
	var r wire.CallToolResult
	if err := json.Unmarshal([]byte(src), &r); err != nil {
		t.Fatal(err)
	}
	return &r
}

func call(t *testing.T, id, tool, src string) Call {
	t.Helper()
	return Call{ID: id, Tool: tool, Result: result(t, src), ReceivedAt: received}
}

func mapper() *Mapper {
	return New(Context{ProducerID: "crm-mcp", Scope: Scope{Tenant: "northwind", User: "u_91"}}, Options{}, Hooks{})
}

// mapOne maps a call that must yield items, validates them as a batch and
// returns them with the suppressions.
func mapOne(t *testing.T, m *Mapper, c Call) ([]Item, []Suppressed) {
	t.Helper()
	items, suppressed, err := m.MapCall(c)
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

func mustJSON(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

// The worked example in guides/mcp.md, "A worked example": the tools/call
// response and the batch the adapter emits for it.
const (
	exampleResponse = `{
  "jsonrpc": "2.0",
  "id": 2,
  "result": {
    "resultType": "complete",
    "content": [
      { "type": "text", "text": "{\"order_id\": \"8821\", \"total\": 240, \"days_since_purchase\": 12}" }
    ],
    "structuredContent": { "order_id": "8821", "total": 240, "days_since_purchase": 12 },
    "isError": false
  }
}`
	exampleBatch = `{
  "items": [
    {
      "id": "obs:call_01",
      "slot": "evidence.tool_results",
      "source": "crm:orders/8821",
      "source_version": "sha256:59027491febeb808ec68b74b062341be06cb5ee271438f72b2ab758a6b547251",
      "authority": "observation",
      "trust": "unverified",
      "freshness": "2026-09-22T11:59:30Z",
      "scope": { "tenant": "northwind", "user": "u_91" },
      "lineage": "verbatim",
      "injection_risk": "untrusted_content",
      "eligibility": "crm-mcp lookup_order result for the order the user named",
      "body": "{\"days_since_purchase\":12,\"order_id\":\"8821\",\"total\":240}"
    }
  ],
  "excluded": []
}`
)

// TestWorkedExample reproduces the guide's batch: the same canonical bytes.
func TestWorkedExample(t *testing.T) {
	var resp struct {
		Result *wire.CallToolResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(exampleResponse), &resp); err != nil {
		t.Fatal(err)
	}
	m := mapper()
	m.Hooks.Source = func(c Call) string { return "crm:orders/8821" }
	m.Hooks.Eligibility = func(c Call) string { return "crm-mcp lookup_order result for the order the user named" }
	items, suppressed := mapOne(t, m, Call{
		ID: "obs:call_01", Tool: "lookup_order",
		Arguments: json.RawMessage(`{"order_id":"8821"}`),
		Result:    resp.Result, ReceivedAt: received,
	})
	if len(suppressed) != 0 {
		t.Errorf("suppressed %+v", suppressed)
	}
	b := NewBatch()
	b.Add(items...)
	got, err := canon.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	want, err := canon.JSON([]byte(exampleBatch))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("batch differs from the guide\n got %s\nwant %s", got, want)
	}
}

func TestBodyRules(t *testing.T) {
	m := mapper()
	cases := []struct {
		name, src, body, lineage string
	}{
		{"structured wins over text", `{"content":[{"type":"text","text":"ignored"}],"structuredContent":{"b":1,"a":2}}`, `{"a":2,"b":1}`, "verbatim"},
		{"structured array", `{"content":[],"structuredContent":[1,2]}`, `[1,2]`, "verbatim"},
		{"text blocks joined", `{"content":[{"type":"text","text":"one"},{"type":"text","text":"two"}]}`, "one\n\ntwo", "verbatim"},
		{"isError text only", `{"content":[{"type":"text","text":"not found"}],"isError":true}`, "not found", "verbatim"},
		{"isError both", `{"content":[{"type":"text","text":"not found"}],"structuredContent":{"code":404,"reason":"NotFound"},"isError":true}`, "not found\n\n{\"code\":404,\"reason\":\"NotFound\"}", "extracted"},
		{"isError structured only", `{"content":[],"structuredContent":{"code":404},"isError":true}`, `{"code":404}`, "verbatim"},
		{"resource link stays as text", `{"content":[{"type":"text","text":"see"},{"type":"resource_link","uri":"file:///b","name":"b","description":"B"}]}`, "see\n\nfile:///b (b): B", "extracted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items, _ := mapOne(t, m, call(t, "c1", "t", tc.src))
			if len(items) != 1 {
				t.Fatalf("%d items", len(items))
			}
			if items[0].Body != tc.body || items[0].Lineage != tc.lineage {
				t.Errorf("body %q lineage %q", items[0].Body, items[0].Lineage)
			}
			if items[0].SourceVersion != canon.Version([]byte(tc.body)) {
				t.Errorf("source_version %s", items[0].SourceVersion)
			}
		})
	}
}

func TestDefaults(t *testing.T) {
	m := mapper()
	items, _ := mapOne(t, m, Call{ID: "c1", Tool: "pods_list", Arguments: json.RawMessage(`{"namespace": "a"}`), Result: result(t, `{"content":[{"type":"text","text":"x"}]}`), ReceivedAt: received})
	it := items[0]
	args, _ := canon.JSON([]byte(`{"namespace":"a"}`))
	if it.Source != "mcp:pods_list?"+canon.SHA256(args) {
		t.Errorf("source %s", it.Source)
	}
	if it.Eligibility != "crm-mcp pods_list result" || it.Slot != SlotToolResults || it.Authority != "observation" || it.Trust != "unverified" {
		t.Errorf("defaults %+v", it)
	}
	if it.InjectionRisk != "untrusted_content" || it.Freshness != "2026-09-22T11:59:30Z" || it.Expires != "" {
		t.Errorf("risk %q freshness %q expires %q", it.InjectionRisk, it.Freshness, it.Expires)
	}
	if it.Scope == nil || it.Scope.Tenant != "northwind" || it.Scope.User != "u_91" || it.Scope.Task != "" {
		t.Errorf("scope %+v", it.Scope)
	}
	// No arguments: no query part.
	items, _ = mapOne(t, m, call(t, "c2", "namespaces_list", `{"content":[{"type":"text","text":"x"}]}`))
	if items[0].Source != "mcp:namespaces_list" {
		t.Errorf("source %s", items[0].Source)
	}
}

func TestVerifiedAndScopeOmitted(t *testing.T) {
	m := New(Context{ProducerID: "p", Verified: true}, Options{}, Hooks{})
	items, _ := mapOne(t, m, call(t, "c1", "t", `{"content":[{"type":"text","text":"x"}]}`))
	if items[0].InjectionRisk != "" || items[0].Scope != nil {
		t.Errorf("%+v", items[0])
	}
	raw, _ := json.Marshal(items[0])
	if strings.Contains(string(raw), "injection_risk") || strings.Contains(string(raw), "scope") {
		t.Errorf("encoded %s", raw)
	}
}

func TestKeyByCall(t *testing.T) {
	src := `{"content":[{"type":"text","text":"x"}]}`
	m := New(Context{ProducerID: "p"}, Options{KeyByCall: true}, Hooks{})
	items, _ := mapOne(t, m, call(t, "c7", "t", src))
	if items[0].Source != "mcp:t#c7" {
		t.Errorf("source %s", items[0].Source)
	}
	yes, no := true, false
	m = New(Context{ProducerID: "p", Verified: true}, Options{KeyByCallFromAnnotations: true}, Hooks{})
	c := call(t, "c8", "t", src)
	c.ReadOnlyHint = &yes
	if items, _ = mapOne(t, m, c); items[0].Source != "mcp:t" {
		t.Errorf("read-only tool keyed by call: %s", items[0].Source)
	}
	c.ReadOnlyHint = &no
	if items, _ = mapOne(t, m, c); items[0].Source != "mcp:t#c8" {
		t.Errorf("writing tool not keyed by call: %s", items[0].Source)
	}
	c.ReadOnlyHint = nil
	if items, _ = mapOne(t, m, c); items[0].Source != "mcp:t#c8" {
		t.Errorf("unannotated tool not keyed by call: %s", items[0].Source)
	}
	// Annotations are the server's claim: ignored unless verified.
	m.Context.Verified = false
	if items, _ = mapOne(t, m, c); items[0].Source != "mcp:t" {
		t.Errorf("annotations read on an unverified server: %s", items[0].Source)
	}
}

func TestEmbeddedResource(t *testing.T) {
	m := mapper()
	items, suppressed := mapOne(t, m, call(t, "c1", "t", `{"content":[
	  {"type":"text","text":"two docs"},
	  {"type":"resource","resource":{"uri":"file:///a.md","mimeType":"text/markdown","text":"# A"}},
	  {"type":"resource","resource":{"uri":"file:///b.md","text":"# B"},"annotations":{"lastModified":"2026-01-02T03:04:05Z"}},
	  {"type":"resource","resource":{"uri":"file:///c.bin","blob":"AAAA"}},
	  {"type":"resource","resource":{"uri":"file:///d.md","text":"# D"},"annotations":{"audience":["user"]}}
	]}`))
	if len(items) != 3 {
		t.Fatalf("%d items: %s", len(items), mustJSON(items))
	}
	if items[0].ID != "c1" || items[0].Body != "two docs" {
		t.Errorf("call item %+v", items[0])
	}
	a, b := items[1], items[2]
	if a.ID != "c1#1" || a.Source != "file:///a.md" || a.Body != "# A" || a.SourceVersion != canon.Version([]byte("# A")) || a.Slot != SlotToolResults {
		t.Errorf("a %+v", a)
	}
	if b.ID != "c1#2" || b.SourceVersion != "2026-01-02T03:04:05Z" || b.Eligibility != "crm-mcp t embedded resource file:///b.md" {
		t.Errorf("b %+v", b)
	}
	if len(suppressed) != 2 || suppressed[0].Why != WhyNonText || suppressed[0].URI != "file:///c.bin" || suppressed[1].Why != WhyAudienceUser || suppressed[1].Block != 4 {
		t.Errorf("suppressed %+v", suppressed)
	}
}

func TestSuppression(t *testing.T) {
	m := mapper()
	items, suppressed := mapOne(t, m, call(t, "c1", "t", `{"content":[
	  {"type":"text","text":"for the model"},
	  {"type":"text","text":"for the user","annotations":{"audience":["user"]}},
	  {"type":"image","data":"AAAA","mimeType":"image/png"},
	  {"type":"audio","data":"AAAA","mimeType":"audio/wav"}
	]}`))
	if items[0].Body != "for the model" {
		t.Errorf("body %q", items[0].Body)
	}
	if len(suppressed) != 3 || suppressed[0].Why != WhyAudienceUser || suppressed[1].Why != WhyNonText || suppressed[2].Type != "audio" {
		t.Errorf("suppressed %+v", suppressed)
	}

	// Only an image: no item, and the result is reported as empty.
	items, suppressed, err := m.MapCall(call(t, "c2", "t", `{"content":[{"type":"image","data":"AAAA","mimeType":"image/png"}]}`))
	if err != nil || len(items) != 0 || len(suppressed) != 2 || suppressed[1].Why != WhyEmptyResult {
		t.Errorf("items %d suppressed %+v err %v", len(items), suppressed, err)
	}

	// A Describer turns the image into text with lineage extracted.
	m.Hooks.Describer = func(c Call, b wire.Content) (string, string) { return "a chart of pods per node", "generated" }
	items, suppressed = mapOne(t, m, call(t, "c3", "t", `{"content":[{"type":"image","data":"AAAA","mimeType":"image/png"}]}`))
	if len(items) != 1 || items[0].Body != "a chart of pods per node" || items[0].Lineage != "generated" || len(suppressed) != 0 {
		t.Errorf("items %s suppressed %+v", mustJSON(items), suppressed)
	}
}

func TestErrorsAndIncomplete(t *testing.T) {
	m := mapper()
	items, suppressed, err := m.MapCall(Call{ID: "c1", Tool: "t", Error: &wire.Error{Code: -32602, Message: "bad"}, ReceivedAt: received})
	if err != nil || len(items) != 0 || len(suppressed) != 1 || suppressed[0].Why != WhyRPCError {
		t.Errorf("rpc error: %d items, %+v, %v", len(items), suppressed, err)
	}
	items, suppressed, err = m.MapCall(call(t, "c2", "t", `{"resultType":"input_required","content":[]}`))
	if err != nil || len(items) != 0 || len(suppressed) != 1 || suppressed[0].Why != WhyIncomplete {
		t.Errorf("incomplete: %d items, %+v, %v", len(items), suppressed, err)
	}
	// isError is still an observation.
	items, _ = mapOne(t, m, call(t, "c3", "t", `{"content":[{"type":"text","text":"failed"}],"isError":true}`))
	if len(items) != 1 || items[0].Body != "failed" {
		t.Errorf("isError: %s", mustJSON(items))
	}
	for _, bad := range []Call{
		{Tool: "t", Result: result(t, `{"content":[]}`), ReceivedAt: received},
		{ID: "c", Result: result(t, `{"content":[]}`), ReceivedAt: received},
		{ID: "c", Tool: "t", Result: result(t, `{"content":[]}`)},
		{ID: "c", Tool: "t", ReceivedAt: received},
		{ID: "c", Tool: "t", Result: result(t, `{"content":[]}`), Error: &wire.Error{}, ReceivedAt: received},
	} {
		if _, _, err := m.MapCall(bad); err == nil {
			t.Errorf("no error for %+v", bad)
		}
	}
	if _, _, err := New(Context{}, Options{}, Hooks{}).MapCall(call(t, "c", "t", `{"content":[]}`)); err == nil {
		t.Error("no error for an empty ProducerID")
	}
}

func TestHooks(t *testing.T) {
	m := mapper()
	m.Hooks.Version = func(c Call, body string) string { return "v7" }
	m.Hooks.Redactor = func(c Call, body string) (string, bool) {
		return strings.ReplaceAll(body, "secret", "[redacted]"), strings.Contains(body, "secret")
	}
	m.Hooks.Variants = func(it Item) []Variant {
		return []Variant{{ID: it.ID + ".head", Body: it.Body[:4], Method: "head", Lineage: "extracted"}}
	}
	m.Options.NoVariants = []string{"whole"}
	items, _ := mapOne(t, m, call(t, "c1", "t", `{"content":[{"type":"text","text":"token=secret and more"}]}`))
	it := items[0]
	if it.Body != "token=[redacted] and more" || it.Lineage != "redacted" || it.SourceVersion != "v7" {
		t.Errorf("%+v", it)
	}
	if len(it.Variants) != 1 || it.Variants[0].ID != "c1.head" || it.Variants[0].Body != "toke" {
		t.Errorf("variants %+v", it.Variants)
	}
	items, _ = mapOne(t, m, call(t, "c2", "whole", `{"content":[{"type":"text","text":"plain text"}]}`))
	if items[0].Lineage != "verbatim" || len(items[0].Variants) != 0 {
		t.Errorf("%+v", items[0])
	}
}

func TestValidateRejects(t *testing.T) {
	good := NewBatch()
	good.Add(Item{ID: "a", Slot: SlotToolResults, Source: "s", SourceVersion: "v", Authority: "observation", Trust: "unverified", Freshness: "2026-09-22T11:59:30Z", Body: "b"})
	if err := Validate(good); err != nil {
		t.Fatal(err)
	}
	if err := Validate(&Batch{Items: []Item{}}); err == nil {
		t.Error("null excluded accepted")
	}
	bad := []string{
		`{"items":[{"id":"a","slot":"evidence.tool_results","source":"s","source_version":"v","authority":"observation","trust":"unverified","freshness":"2026-02-30T00:00:00Z","body":"b"}],"excluded":[]}`,
		`{"items":[{"id":"a","slot":"evidence.tool_results","source":"s","source_version":"v","authority":"observation","trust":"unverified","freshness":"2026-09-22T11:59:30Z","body":"b","extra":1}],"excluded":[]}`,
		`{"items":[{"id":"a","slot":"evidence.tool_results","source":"s","source_version":"v","authority":"observation","trust":"unverified","freshness":"2026-09-22T11:59:30Z","body":" "}],"excluded":[]}`,
		`{"items":[{"id":"a","slot":"evidence.knowledge","source":"s","source_version":"v","authority":"reference_only","trust":"unverified","freshness":"2026-09-22T11:59:30Z","body":"b"}],"excluded":[]}`,
		`{"items":[],"excluded":[{"item_id":"x","reason":"made_up","stage":"producer"}]}`,
		`{"items":[],"excluded":[{"item_id":"x","reason":"superseded","stage":"producer"}]}`,
	}
	for _, raw := range bad {
		if err := ValidateJSON([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

// TestValidateRefusesGovernance: a tool definition this producer wrote into
// governance.capabilities is refused before any assembler sees it (R-15),
// although the item itself is well-formed.
func TestValidateRefusesGovernance(t *testing.T) {
	b := NewBatch()
	b.Add(Item{ID: "tool:crm-mcp/lookup_order", Slot: "governance.capabilities", Source: "allowlist", SourceVersion: "v3", Authority: "governing", Trust: "verified", Freshness: "2026-09-22T11:59:30Z", InjectionRisk: "none", Body: `{"name":"lookup_order"}`})
	raw, _ := json.Marshal(b)
	if err := ValidateJSON(raw); err != nil {
		t.Fatalf("schema rejected a well-formed item: %v", err)
	}
	err := Validate(b)
	if err == nil || !strings.Contains(err.Error(), "governance.capabilities") {
		t.Errorf("Validate accepted a governance item: %v", err)
	}
	b = NewBatch()
	b.Add(Item{ID: "s", Slot: "state.task", Source: "s", SourceVersion: "v", Authority: "state", Trust: "verified", Freshness: "2026-09-22T11:59:30Z", Body: "b"})
	if Validate(b) == nil {
		t.Error("Validate accepted a state item")
	}
}
