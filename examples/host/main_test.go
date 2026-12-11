package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	assembler "github.com/contextwindowarchitecture/assembler-go"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/contextwindowarchitecture/mcp-producer-go/conformance/testserver"
	"github.com/contextwindowarchitecture/mcp-producer-go/gosdk"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

var start = time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)

// fixture is the host connected to the in-process test server, with a clock
// the test moves.
type fixture struct {
	ctx     context.Context
	h       *host
	session *mcp.ClientSession
	clock   time.Time
}

func connect(t *testing.T, h *host) *fixture {
	t.Helper()
	f := &fixture{ctx: context.Background(), h: h, clock: start}
	h.now = func() time.Time { return f.clock }
	client := mcp.NewClient(&mcp.Implementation{Name: "host-test", Version: "0"}, gosdk.ClientOptions(nil))
	h.attach(client)
	session, err := testserver.Connect(f.ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	f.session = session
	return f
}

func (f *fixture) call(t *testing.T, name string, args map[string]any) {
	t.Helper()
	if _, err := f.session.CallTool(f.ctx, &mcp.CallToolParams{Name: name, Arguments: args}); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

// freeze proposes, takes the batch and builds the snapshot.
func (f *fixture) freeze(t *testing.T) (object, *producer.Batch) {
	t.Helper()
	caps, _, err := f.h.propose(f.ctx, f.session)
	if err != nil {
		t.Fatal(err)
	}
	batch, _ := f.h.binding.Batch()
	if err := producer.Validate(batch); err != nil {
		t.Fatalf("batch: %v", err)
	}
	snap, err := f.h.snapshot(batch, caps, "Why is api-7f9c restarting?", 8000)
	if err != nil {
		t.Fatal(err)
	}
	return snap, batch
}

func assemble(t *testing.T, snap object) assembler.Result {
	t.Helper()
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	res, err := assembler.Assemble(raw, assembler.Options{})
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	return res
}

func excludedRows(res assembler.Result) []map[string]any { return rows(res.Trace["excluded"]) }

func reasons(rs []map[string]any) string {
	var out []string
	for _, r := range rs {
		out = append(out, r["stage"].(string)+":"+r["reason"].(string)+":"+r["item_id"].(string))
	}
	return strings.Join(out, " ")
}

var podArgs = map[string]any{"apiVersion": "v1", "kind": "Pod", "namespace": "cwa-poc", "name": "api-7f9c"}

func TestRoundTrip(t *testing.T) {
	f := connect(t, newHost(defaultProducer, []string{"resources_get", "pods_table", "long_log"}))
	raw, res, err := f.h.run(f.ctx, f.session, "resources_get", podArgs, "Why is api-7f9c restarting?", 8000, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if raw == nil || res.Payload == nil {
		t.Fatalf("no payload: %v", res.Trace["refused"])
	}
	var payload struct {
		Tools    []struct{ ID string }
		Messages []struct{ Content string }
	}
	if err := json.Unmarshal(res.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Tools) != 3 || payload.Tools[0].ID != "tool:"+defaultProducer+"/long_log" {
		t.Errorf("tools: %+v", payload.Tools)
	}
	if len(payload.Messages) != 1 || !strings.Contains(payload.Messages[0].Content, `<observation id="call_1">`) {
		t.Errorf("messages: %+v", payload.Messages)
	}
	if rs := excludedRows(res); len(rs) != 0 {
		t.Errorf("excluded: %s", reasons(rs))
	}
	// A snapshot is replayable: assembling the frozen bytes again gives the same payload.
	again, err := assembler.Assemble(raw, assembler.Options{})
	if err != nil || string(again.Payload) != string(res.Payload) {
		t.Errorf("replay differs: %v", err)
	}
}

// Producer rows come first in the trace, ahead of every assembler row. The
// producer row here is a read from an earlier model call that the SDK may
// still serve from its cache and whose ttlMs elapsed before this freeze; the
// assembler row is the earlier of two identical calls.
func TestProducerRowsPrecedeAssemblerRows(t *testing.T) {
	f := connect(t, newHost(defaultProducer, []string{"pods_table"}))
	if _, err := f.session.ReadResource(f.ctx, &mcp.ReadResourceParams{URI: "test://private/profile.json"}); err != nil {
		t.Fatal(err)
	}
	if first, _ := f.h.binding.Batch(); len(first.Items) != 1 { // the earlier model call takes the read as a candidate
		t.Fatalf("first batch: %d items", len(first.Items))
	}
	f.clock = start.Add(2 * time.Minute) // past the read's one-minute ttlMs
	f.call(t, "pods_table", map[string]any{})
	f.clock = start.Add(3 * time.Minute)
	f.call(t, "pods_table", map[string]any{})
	snap, batch := f.freeze(t)
	if len(batch.Excluded) != 1 || batch.Excluded[0].Reason != "expired" || batch.Excluded[0].ItemID != "read_1#0" {
		t.Fatalf("producer excluded: %+v", batch.Excluded)
	}
	res := assemble(t, snap)
	got := reasons(excludedRows(res))
	if got != "producer:expired:read_1#0 assembler:superseded:call_1" {
		t.Errorf("trace excluded: %s", got)
	}
}

func TestNegative(t *testing.T) {
	t.Run("producer_slot_not_allowed", func(t *testing.T) {
		h := newHost(defaultProducer, []string{"resources_get"})
		h.slots = []string{producer.SlotKnowledge} // the route lists the producer for knowledge only
		f := connect(t, h)
		f.call(t, "resources_get", podArgs)
		snap, _ := f.freeze(t)
		if got := reasons(excludedRows(assemble(t, snap))); got != "assembler:producer_slot_not_allowed:call_1" {
			t.Error(got)
		}
	})
	t.Run("untrusted_content_unmarked", func(t *testing.T) {
		// A verified Context leaves injection_risk off, and the assembler
		// fills the slot default, untrusted_content, for an absent field: the
		// item is treated as the unverified one. Only an explicit none claims
		// otherwise, and the producer never writes it. This is what the
		// assembler does to a batch that claims none without the route's
		// verified: true, and with it.
		h := newHost(defaultProducer, []string{"resources_get"})
		h.verified = true
		f := connect(t, h)
		f.call(t, "resources_get", podArgs)
		snap, batch := f.freeze(t)
		if batch.Items[0].InjectionRisk != "" {
			t.Fatalf("verified context marked the item: %q", batch.Items[0].InjectionRisk)
		}
		if got := reasons(excludedRows(assemble(t, snap))); got != "" {
			t.Errorf("absent injection_risk: %s", got)
		}
		mcpBatch := snap["batches"].([]object)[2]
		mcpBatch["items"].([]any)[0].(map[string]any)["injection_risk"] = "none"
		if got := reasons(excludedRows(assemble(t, snap))); got != "assembler:untrusted_content_unmarked:call_1" {
			t.Error(got)
		}
		h.routeVerified = true
		snap["route_policy"] = h.routePolicy()
		if got := reasons(excludedRows(assemble(t, snap))); got != "" {
			t.Errorf("route verified: %s", got)
		}
	})
	t.Run("tier_upgrade_not_allowed", func(t *testing.T) {
		// The producer never sets tier. This is what the assembler does to a batch that claims one.
		f := connect(t, newHost(defaultProducer, []string{"resources_get"}))
		f.call(t, "resources_get", podArgs)
		snap, _ := f.freeze(t)
		mcpBatch := snap["batches"].([]object)[2]
		mcpBatch["items"].([]any)[0].(map[string]any)["tier"] = "protected"
		if got := reasons(excludedRows(assemble(t, snap))); got != "assembler:tier_upgrade_not_allowed:call_1" {
			t.Error(got)
		}
	})
	t.Run("second batch rejects the snapshot", func(t *testing.T) {
		f := connect(t, newHost(defaultProducer, []string{"resources_get"}))
		f.call(t, "resources_get", podArgs)
		snap, _ := f.freeze(t)
		batches := snap["batches"].([]object)
		snap["batches"] = append(batches, batches[2])
		raw, _ := json.Marshal(snap)
		_, err := assembler.Assemble(raw, assembler.Options{})
		var rejected *assembler.SnapshotRejectedError
		if !errors.As(err, &rejected) || !strings.Contains(rejected.Problem, "two batches") {
			t.Errorf("err = %v", err)
		}
	})
}

// Two reads of one object share a source, so the later supersedes the
// earlier; two pages of one list have different arguments and both stay.
func TestSupersession(t *testing.T) {
	f := connect(t, newHost(defaultProducer, []string{"resources_get", "pods_table"}))
	f.call(t, "resources_get", podArgs)
	f.clock = start.Add(time.Minute)
	f.call(t, "resources_get", podArgs)
	f.call(t, "pods_table", map[string]any{})
	f.call(t, "pods_table", map[string]any{"continue": "page2"})
	snap, batch := f.freeze(t)
	if src := batch.Items[0].Source; src != "k8s:prod-east/v1/Pod/cwa-poc/api-7f9c" || batch.Items[1].Source != src {
		t.Errorf("sources: %s %s", batch.Items[0].Source, batch.Items[1].Source)
	}
	if batch.Items[2].Source == batch.Items[3].Source {
		t.Errorf("pages share a source: %s", batch.Items[2].Source)
	}
	res := assemble(t, snap)
	rs := excludedRows(res)
	if reasons(rs) != "assembler:superseded:call_1" || rs[0]["superseded_by"] != "call_2" {
		t.Errorf("excluded: %s %v", reasons(rs), rs)
	}
	if n := len(rows(res.Trace["included"])); n != 3+2+2 { // instructions, two tools, query, three observations
		t.Errorf("%d included", n)
	}
}

// A token_budget the full body exceeds makes the assembler take the head
// variant; one the head exceeds too omits the item as over_budget.
func TestBudget(t *testing.T) {
	h := newHost(defaultProducer, []string{"long_log"})
	h.budgets = map[string]int{"long_log": 60} // 200 characters of head estimate to 50 tokens
	f := connect(t, h)
	f.call(t, "long_log", map[string]any{})
	snap, batch := f.freeze(t)
	if batch.Items[0].TokenBudget == nil || *batch.Items[0].TokenBudget != 60 || len(batch.Items[0].Variants) != 1 {
		t.Fatalf("item: budget %v, %d variants", batch.Items[0].TokenBudget, len(batch.Items[0].Variants))
	}
	res := assemble(t, snap)
	compressed := rows(res.Trace["compressed"])
	if len(compressed) != 1 || compressed[0]["item_id"] != "call_1" || len(excludedRows(res)) != 0 {
		t.Errorf("compressed %v, excluded %s", compressed, reasons(excludedRows(res)))
	}
	if !strings.Contains(string(res.Payload), "line 1:") || strings.Contains(string(res.Payload), "line 40:") {
		t.Error("payload does not hold the head alone")
	}

	h = newHost(defaultProducer, []string{"long_log"})
	h.budgets = map[string]int{"long_log": 20}
	f = connect(t, h)
	f.call(t, "long_log", map[string]any{})
	snap, _ = f.freeze(t)
	res = assemble(t, snap)
	if got := reasons(excludedRows(res)); got != "assembler:over_budget:call_1" {
		t.Error(got)
	}
	if strings.Contains(string(res.Payload), "line 1:") {
		t.Error("payload still holds the log")
	}
}
