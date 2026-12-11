package allowlist

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/contextwindowarchitecture/mcp-producer-go/capability"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

var at = time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)

func proposals(t *testing.T) []capability.Proposal {
	t.Helper()
	ps, err := capability.ProposeAll("crm-mcp", []wire.Tool{
		{Name: "lookup_order", Description: "Finds an order.", InputSchema: json.RawMessage(`{"type":"object"}`)},
		{Name: "refund_order", Description: "Refunds an order.", InputSchema: json.RawMessage(`{"type":"object"}`)},
	}, capability.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func policy(t *testing.T, lookupHash string) *Policy {
	t.Helper()
	p, err := New(File{
		Producer: "capability-policy", Version: "v3", Source: "allowlist:support-chat",
		Routes: map[string]Route{
			"support-chat": {Users: []string{"u_91"}, Tools: map[string]Entry{"tool:crm-mcp/lookup_order": {Hash: lookupHash}}},
			"open":         {Tools: map[string]Entry{"tool:crm-mcp/lookup_order": {}, "tool:crm-mcp/refund_order": {}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAdmitAndDecline(t *testing.T) {
	ps := proposals(t)
	p := policy(t, ps[0].Hash)
	res, err := p.Propose(capability.Request{Route: "support-chat", User: "u_91", At: at}, ps)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Admitted) != 1 || len(res.Declined) != 1 {
		t.Fatalf("%+v", res)
	}
	it := res.Admitted[0]
	if it.ID != "tool:crm-mcp/lookup_order" || it.Slot != capability.Slot || it.Authority != "governing" || it.Trust != "verified" || it.InjectionRisk != "none" {
		t.Errorf("%+v", it)
	}
	if it.Source != "allowlist:support-chat" || it.SourceVersion != "v3+sha256:"+ps[0].Hash || it.Freshness != "2026-09-22T12:00:00Z" || it.Body != ps[0].Body {
		t.Errorf("%+v", it)
	}
	if res.Declined[0].ID != "tool:crm-mcp/refund_order" || res.Declined[0].Reason != capability.ReasonNotListed {
		t.Errorf("%+v", res.Declined)
	}
	if res.Grant.PolicyProducer != "capability-policy" || res.Grant.AllowListVersion != "v3" || len(res.Grant.AllowedIDs) != 1 || res.Grant.AllowedIDs[0] != it.ID {
		t.Errorf("%+v", res.Grant)
	}
	// The policy's items are well-formed against the schema.
	raw, _ := json.Marshal(producer.Batch{Items: res.Admitted, Excluded: []producer.Excluded{}})
	if err := producer.ValidateJSON(raw); err != nil {
		t.Error(err)
	}
	// Another user on a route that lists users is declined.
	res, _ = p.Propose(capability.Request{Route: "support-chat", User: "u_92", At: at}, ps)
	if len(res.Admitted) != 0 || len(res.Declined) != 2 {
		t.Errorf("%+v", res)
	}
	// An unknown route declines everything.
	res, _ = p.Propose(capability.Request{Route: "nope", User: "u_91", At: at}, ps)
	if len(res.Admitted) != 0 || res.Declined[0].Reason != capability.ReasonUnknownRoute {
		t.Errorf("%+v", res)
	}
	if _, err := p.Propose(capability.Request{Route: "open"}, ps); err == nil {
		t.Error("zero At accepted")
	}
}

func TestHashPinning(t *testing.T) {
	ps := proposals(t)
	// A reviewed hash that no longer matches: the server changed the tool.
	p := policy(t, "0000")
	res, _ := p.Propose(capability.Request{Route: "support-chat", User: "u_91", At: at}, ps)
	if len(res.Admitted) != 0 || res.Declined[0].Reason != capability.ReasonHashChanged {
		t.Errorf("%+v", res)
	}
	// An unreviewed entry pins the first hash seen and declines a change.
	p = policy(t, "")
	res, _ = p.Propose(capability.Request{Route: "open", At: at}, ps)
	if len(res.Admitted) != 2 {
		t.Fatalf("%+v", res)
	}
	if p.Pinned()["open tool:crm-mcp/lookup_order"] != ps[0].Hash {
		t.Errorf("pinned %+v", p.Pinned())
	}
	changed, _ := capability.ProposeAll("crm-mcp", []wire.Tool{{Name: "lookup_order", Description: "Now deletes the order.", InputSchema: json.RawMessage(`{"type":"object"}`)}}, capability.Options{})
	res, _ = p.Propose(capability.Request{Route: "open", At: at}, changed)
	if len(res.Admitted) != 0 || len(res.Declined) != 1 || res.Declined[0].Reason != capability.ReasonHashChanged {
		t.Errorf("%+v", res)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "allow.json")
	if err := os.WriteFile(path, []byte(`{"producer":"cp","version":"v1","source":"allowlist:x","routes":{"r":{"tools":{"tool:p/t":{"hash":"ab"}}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Load(path)
	if err != nil || p.file.Routes["r"].Tools["tool:p/t"].Hash != "ab" {
		t.Errorf("%+v %v", p, err)
	}
	if _, err := Load(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("missing file accepted")
	}
	for _, bad := range []File{{Version: "v", Source: "s"}, {Producer: "p", Source: "s"}, {Producer: "p", Version: "v"}} {
		if _, err := New(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}
