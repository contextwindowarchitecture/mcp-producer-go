package main

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/contextwindowarchitecture/mcp-producer-go/capability"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

// The route, the caller and the cluster the example runs for. A real host
// takes them from the authenticated request and its configuration.
const (
	route     = "odh-agent-loop"
	tenant    = "acme"
	user      = "u_91"
	task      = "diagnose"
	cluster   = "prod-east"
	headRunes = 200
)

type object = map[string]any

// routePolicy is the odh-agent-loop draft from mapping.md, section 5.1. The
// producer ids are application keys; the mcp producer's slots come from the
// host so a test can narrow them.
func (h *host) routePolicy() object {
	mcp := object{"kind": "mcp", "slots": h.slots}
	if h.routeVerified {
		mcp["verified"] = true
	}
	return object{
		"route":              route,
		"version":            "poc/v1",
		"clock_skew_seconds": 5,
		"producers": object{
			"policy-registry":   object{"kind": "policy", "slots": []string{"governance.instructions", "governance.output_contract"}},
			"capability-policy": object{"kind": "capability_policy", "slots": []string{"governance.capabilities"}},
			"state-svc":         object{"kind": "state", "slots": []string{"state.task"}},
			h.producerID:        mcp,
			"conversation":      object{"kind": "interaction", "slots": []string{"interaction.history", "interaction.query"}},
		},
		"slots": object{
			"state.task": object{"max_age_seconds": 60, "required_scope": []string{"task"}},
			"evidence.tool_results": object{
				"max_age_seconds": 3600,
				"required_scope":  []string{"user"},
				"supersede":       "source",
				"max_per_source":  3,
				"order_by":        []string{"-freshness"},
			},
			"evidence.knowledge": object{"min_relevance": 0.5, "dedupe": "exact"},
		},
	}
}

// profile is the specification's tool-agent placement for this route:
// instructions in the system channel, admitted tools in the tools channel,
// everything else escaped into the user message.
func profile() object {
	placement := []object{}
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
		placement = append(placement, object{"slot": p[0], "wrap": p[1]})
	}
	return object{
		"spec":                 "cwa/draft",
		"id":                   "odh-tool-agent",
		"version":              1,
		"route":                route,
		"model_family":         nil,
		"route_policy_version": "poc/v1",
		"placement":            placement,
		"evaluation":           object{"status": "unevaluated", "suite": nil, "date": nil, "result": nil, "artifact": nil},
	}
}

// snapshot freezes one request. The producer's batch goes in under the
// identity the host authenticated, producer { id, kind: "mcp" }; the
// capability policy's admitted tools go in under its own identity with the
// grant; the host writes the instructions and the query itself.
func (h *host) snapshot(batch *producer.Batch, caps capability.Result, query string, budget int) (object, error) {
	now := h.now().UTC().Format(time.RFC3339Nano)
	mcpBatch, err := toObject(batch)
	if err != nil {
		return nil, err
	}
	mcpBatch["producer"] = object{"id": h.producerID, "kind": "mcp"}
	admitted, err := toObject(object{"items": caps.Admitted})
	if err != nil {
		return nil, err
	}
	return object{
		"assembly_time": now,
		"scope":         object{"tenant": h.scope.Tenant, "user": h.scope.User, "task": h.scope.Task},
		"budget":        object{"input": budget, "reserved_output": 1024, "margin_percent": 10},
		"profile":       profile(),
		"route_policy":  h.routePolicy(),
		"tokenizer":     "estimate-utf8/v1",
		"renderer":      "cwa-messages/v1",
		"batches": []object{
			{"producer": object{"id": "policy-registry", "kind": "policy"}, "excluded": []any{}, "items": []object{
				governed("policy:odh-agent", "governance.instructions",
					"You operate an OpenShift cluster for the user. Answer from the observations; call a tool when they do not cover the question; never run a tool the user did not ask for.", now),
			}},
			{"producer": object{"id": "capability-policy", "kind": "capability_policy"}, "excluded": []any{}, "items": admitted["items"]},
			mcpBatch,
			{"producer": object{"id": "conversation", "kind": "interaction"}, "excluded": []any{}, "items": []object{{
				"id": "turn:1", "slot": "interaction.query", "source": "turn:1", "source_version": "1",
				"authority": "user", "trust": "unverified", "freshness": now,
				"scope": object{"tenant": h.scope.Tenant, "user": h.scope.User, "task": h.scope.Task}, "body": query,
			}}},
		},
		"capabilities": object{
			"policy_producer":    caps.Grant.PolicyProducer,
			"allow_list_version": caps.Grant.AllowListVersion,
			"allowed_ids":        caps.Grant.AllowedIDs,
		},
		"conflicts": []any{},
	}, nil
}

// governed is a verified governance item the host owns.
func governed(id, slot, body, now string) object {
	return object{"id": id, "slot": slot, "source": "registry:" + id, "source_version": "1",
		"authority": "governing", "trust": "verified", "freshness": now, "body": body}
}

// toObject turns a typed value into the generic object the snapshot holds.
func toObject(v any) (object, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out object
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	return out, nil
}
