// Package cwa holds what the example applications bring to a snapshot and
// the producer does not: the route policy, the placement profile, the
// governance items, the conversation items and the frozen snapshot itself.
// The host (examples/host) and the agent (examples/agent) share it so the two
// freeze the same shape; a real application has its own versions of these,
// read from configuration and from the authenticated request.
package cwa

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/contextwindowarchitecture/mcp-producer-go/capability"
	"github.com/contextwindowarchitecture/mcp-producer-go/capability/allowlist"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

// Object is the generic JSON object a snapshot is built from.
type Object = map[string]any

// Producer is one MCP server the route lists, under the id the application
// authenticated. Slots are the slots the route lets it send to; Verified is
// the route's verified: true, which lets its items claim injection_risk none.
type Producer struct {
	ID       string
	Slots    []string
	Verified bool
}

// Route is one route of the application: who it serves, what it tells the
// model and which producers it lists.
type Route struct {
	// Name and Version identify the route policy.
	Name, Version string
	// Tenant, User and Task are the scope every item the application writes
	// carries, and the scope the producer Context gets.
	Tenant, User, Task string
	// Instructions is the body of the one governance.instructions item.
	Instructions string
	// Producers are the MCP servers, in the order their batches are frozen.
	Producers []Producer
	// ProfileID names the placement profile.
	ProfileID string
}

// Scope is the producer Scope for the route.
func (r Route) Scope() producer.Scope {
	return producer.Scope{Tenant: r.Tenant, User: r.User, Task: r.Task}
}

// Policy is the route policy: the odh-agent-loop draft from mapping.md,
// section 5.1, with one mcp producer per server. The producer ids are
// application keys.
func (r Route) Policy() Object {
	producers := Object{
		"policy-registry":   Object{"kind": "policy", "slots": []string{"governance.instructions", "governance.output_contract"}},
		"capability-policy": Object{"kind": "capability_policy", "slots": []string{"governance.capabilities"}},
		"state-svc":         Object{"kind": "state", "slots": []string{"state.task"}},
		"conversation":      Object{"kind": "interaction", "slots": []string{"interaction.history", "interaction.query"}},
	}
	for _, p := range r.Producers {
		mcp := Object{"kind": "mcp", "slots": p.Slots}
		if p.Verified {
			mcp["verified"] = true
		}
		producers[p.ID] = mcp
	}
	return Object{
		"route":              r.Name,
		"version":            r.Version,
		"clock_skew_seconds": 5,
		"producers":          producers,
		"slots": Object{
			"state.task": Object{"max_age_seconds": 60, "required_scope": []string{"task"}},
			"evidence.tool_results": Object{
				"max_age_seconds": 3600,
				"required_scope":  []string{"user"},
				"supersede":       "source",
				"max_per_source":  3,
				"order_by":        []string{"-freshness"},
			},
			"evidence.knowledge": Object{"min_relevance": 0.5, "dedupe": "exact"},
		},
	}
}

// Profile is the specification's tool-agent placement for the route:
// instructions in the system channel, admitted tools in the tools channel,
// everything else escaped into the user message.
func (r Route) Profile() Object {
	placement := []Object{}
	for _, p := range [][2]string{
		{"governance.instructions", "system"},
		{"governance.capabilities", "tools"},
		{"state.user", "xml:user_profile"},
		{"evidence.knowledge", "xml:evidence"},
		{"interaction.memory", "xml:memory"},
		{"interaction.history", "xml:history"},
		{"state.task", "xml:task"},
		{"evidence.tool_results", "xml:observation"},
		{"governance.output_contract", "xml:format"},
		{"interaction.query", "xml:query"},
	} {
		placement = append(placement, Object{"slot": p[0], "wrap": p[1]})
	}
	return Object{
		"spec":                 "cwa/draft",
		"id":                   r.ProfileID,
		"version":              1,
		"route":                r.Name,
		"model_family":         nil,
		"route_policy_version": r.Version,
		"placement":            placement,
		"evaluation":           Object{"status": "unevaluated", "suite": nil, "date": nil, "result": nil, "artifact": nil},
	}
}

// AllowList is the stub capability policy: an allow-list of tool names per
// producer id, for the route's user. The entries are keyed by proposal id,
// tool:<producer>/<name>, and pin no hash.
func (r Route) AllowList(allowed map[string][]string) (capability.Policy, error) {
	tools := map[string]allowlist.Entry{}
	for id, names := range allowed {
		for _, name := range names {
			if name = strings.TrimSpace(name); name != "" {
				tools["tool:"+id+"/"+name] = allowlist.Entry{}
			}
		}
	}
	return allowlist.New(allowlist.File{
		Producer: "capability-policy",
		Version:  r.Version,
		Source:   "allowlist:" + r.Name,
		Routes:   map[string]allowlist.Route{r.Name: {Users: []string{r.User}, Tools: tools}},
	})
}

// Turn is one earlier turn of the conversation. A turn the model produced
// has Generated set: it renders with speaker="assistant", carries
// lineage: generated and untrusted authority, so nothing it says can direct
// the model (R-7). Every other turn is the user's.
type Turn struct {
	ID        string
	Body      string
	Generated bool
	At        time.Time
}

// Input is everything one freeze needs.
type Input struct {
	// Now is the assembly time, read once by the caller.
	Now time.Time
	// Budget is budget.input; ReservedOutput and MarginPercent the other two
	// budget fields.
	Budget, ReservedOutput, MarginPercent int
	// Tokenizer and Renderer name the assembler's. Empty means
	// estimate-utf8/v1 and cwa-messages/v1.
	Tokenizer, Renderer string
	// Batches holds each listed producer's batch by producer id. A listed
	// producer with no batch is frozen with an empty one.
	Batches map[string]*producer.Batch
	// Capabilities is the policy's result for this call.
	Capabilities capability.Result
	// QueryID and Query are the live user turn; QueryID defaults to turn:1.
	QueryID, Query string
	// History holds the earlier turns, in the order they were said.
	History []Turn
	// State is the body of the one state.task item, what the application's
	// own state machine says is true now; none when empty.
	State string
}

// Snapshot freezes one request. Each producer's batch goes in under the
// identity the application authenticated, producer { id, kind: "mcp" }; the
// capability policy's admitted tools go in under its own identity with the
// grant; the application writes the instructions, the task state, the
// history and the query itself.
func (r Route) Snapshot(in Input) (Object, error) {
	now := in.Now.UTC().Format(time.RFC3339Nano)
	scope := Object{"tenant": r.Tenant, "user": r.User, "task": r.Task}
	if in.Tokenizer == "" {
		in.Tokenizer = "estimate-utf8/v1"
	}
	if in.Renderer == "" {
		in.Renderer = "cwa-messages/v1"
	}
	if in.QueryID == "" {
		in.QueryID = "turn:1"
	}
	admitted, err := ToObject(Object{"items": in.Capabilities.Admitted})
	if err != nil {
		return nil, err
	}
	batches := []Object{
		{"producer": Object{"id": "policy-registry", "kind": "policy"}, "excluded": []any{}, "items": []Object{
			Governed("policy:"+r.Name, "governance.instructions", r.Instructions, now),
		}},
		{"producer": Object{"id": "capability-policy", "kind": "capability_policy"}, "excluded": []any{}, "items": admitted["items"]},
	}
	for _, p := range r.Producers {
		batch := in.Batches[p.ID]
		if batch == nil {
			batch = producer.NewBatch()
		}
		obj, err := ToObject(batch)
		if err != nil {
			return nil, err
		}
		obj["producer"] = Object{"id": p.ID, "kind": "mcp"}
		batches = append(batches, obj)
	}
	if in.State != "" {
		batches = append(batches, Object{"producer": Object{"id": "state-svc", "kind": "state"}, "excluded": []any{}, "items": []Object{{
			"id": "task:state", "slot": "state.task", "source": "state-svc:task", "source_version": "1",
			"authority": "state", "trust": "verified", "freshness": now, "lineage": "extracted",
			"scope": scope, "body": in.State,
		}}})
	}
	turns := []Object{}
	for _, t := range in.History {
		turn := Object{
			"id": t.ID, "slot": "interaction.history", "source": t.ID, "source_version": "1",
			"authority": "user", "trust": "unverified", "freshness": t.At.UTC().Format(time.RFC3339Nano),
			"scope": scope, "body": t.Body,
		}
		if t.Generated {
			turn["authority"] = "untrusted"
			turn["lineage"] = "generated"
		}
		turns = append(turns, turn)
	}
	turns = append(turns, Object{
		"id": in.QueryID, "slot": "interaction.query", "source": in.QueryID, "source_version": "1",
		"authority": "user", "trust": "unverified", "freshness": now,
		"scope": scope, "body": in.Query,
	})
	batches = append(batches, Object{"producer": Object{"id": "conversation", "kind": "interaction"}, "excluded": []any{}, "items": turns})
	return Object{
		"assembly_time": now,
		"scope":         scope,
		"budget":        Object{"input": in.Budget, "reserved_output": in.ReservedOutput, "margin_percent": in.MarginPercent},
		"profile":       r.Profile(),
		"route_policy":  r.Policy(),
		"tokenizer":     in.Tokenizer,
		"renderer":      in.Renderer,
		"batches":       batches,
		"capabilities": Object{
			"policy_producer":    in.Capabilities.Grant.PolicyProducer,
			"allow_list_version": in.Capabilities.Grant.AllowListVersion,
			"allowed_ids":        in.Capabilities.Grant.AllowedIDs,
		},
		"conflicts": []any{},
	}, nil
}

// Governed is a verified governance item the application owns.
func Governed(id, slot, body, now string) Object {
	return Object{"id": id, "slot": slot, "source": "registry:" + id, "source_version": "1",
		"authority": "governing", "trust": "verified", "freshness": now, "body": body}
}

// ToObject turns a typed value into the generic object the snapshot holds.
func ToObject(v any) (Object, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out Object
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	return out, nil
}
