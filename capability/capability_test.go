package capability

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/contextwindowarchitecture/mcp-producer-go/canon"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

func tool(t *testing.T, src string) wire.Tool {
	t.Helper()
	var tl wire.Tool
	if err := json.Unmarshal([]byte(src), &tl); err != nil {
		t.Fatal(err)
	}
	return tl
}

const lookupOrder = `{
  "name": "lookup_order",
  "title": "Look up an order",
  "description": "Finds an order by id.",
  "inputSchema": {"type": "object", "properties": {"order_id": {"type": "string"}}, "required": ["order_id"]},
  "outputSchema": {"type": "object", "properties": {"total": {"type": "number"}}},
  "annotations": {"readOnlyHint": true, "title": "Lookup"},
  "icons": [{"src": "https://example.test/i.png"}],
  "_meta": {"x": 1}
}`

func TestProposeBody(t *testing.T) {
	p, err := Propose("crm-mcp", tool(t, lookupOrder), Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"description":"Finds an order by id.","inputSchema":{"properties":{"order_id":{"type":"string"}},"required":["order_id"],"type":"object"},"name":"lookup_order"}`
	if p.Body != want {
		t.Errorf("body %s", p.Body)
	}
	if p.ID != "tool:crm-mcp/lookup_order" || p.Producer != "crm-mcp" || p.Name != "lookup_order" {
		t.Errorf("%+v", p)
	}
	if p.Hash != canon.SHA256([]byte(want)) || len(p.Hash) != 64 {
		t.Errorf("hash %s", p.Hash)
	}
	for _, dropped := range []string{"title", "icons", "annotations", "_meta", "Lookup", "outputSchema"} {
		if strings.Contains(p.Body, dropped) {
			t.Errorf("body carries %s", dropped)
		}
	}
	if p.Annotations == nil || !*p.Annotations.ReadOnlyHint {
		t.Error("annotations not passed beside the body")
	}
}

func TestProposeOutputSchema(t *testing.T) {
	p, err := Propose("crm-mcp", tool(t, lookupOrder), Options{IncludeOutputSchema: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Body, `"outputSchema":{"properties":{"total":{"type":"number"}},"type":"object"}`) {
		t.Errorf("body %s", p.Body)
	}
	without, _ := Propose("crm-mcp", tool(t, lookupOrder), Options{})
	if without.Hash == p.Hash {
		t.Error("hash unchanged by outputSchema")
	}
}

func TestProposeIsStableAcrossFormatting(t *testing.T) {
	a, _ := Propose("p", tool(t, `{"name":"t","inputSchema":{"type":"object","properties":{}}}`), Options{})
	b, _ := Propose("p", tool(t, `{"inputSchema": { "properties": {}, "type": "object" }, "name": "t"}`), Options{})
	if a.Body != b.Body || a.Hash != b.Hash {
		t.Errorf("%s != %s", a.Body, b.Body)
	}
	c, _ := Propose("p", tool(t, `{"name":"t","description":"changed","inputSchema":{"type":"object"}}`), Options{})
	if c.Hash == a.Hash {
		t.Error("hash unchanged by a description change")
	}
}

func TestProposeErrors(t *testing.T) {
	if _, err := Propose("", tool(t, lookupOrder), Options{}); err == nil {
		t.Error("empty producer accepted")
	}
	if _, err := Propose("p", wire.Tool{}, Options{}); err == nil {
		t.Error("unnamed tool accepted")
	}
	if _, err := Propose("p", wire.Tool{Name: "t", InputSchema: json.RawMessage(`{`)}, Options{}); err == nil {
		t.Error("broken schema accepted")
	}
	all, err := ProposeAll("p", []wire.Tool{{Name: "a"}, {Name: "b"}}, Options{})
	if err != nil || len(all) != 2 || all[1].ID != "tool:p/b" {
		t.Errorf("%+v %v", all, err)
	}
}
