package main

import (
	"github.com/contextwindowarchitecture/mcp-producer-go/capability"
	"github.com/contextwindowarchitecture/mcp-producer-go/examples/internal/cwa"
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

type object = cwa.Object

// route is the host's route: one mcp producer, the slots and verified flag
// the host holds so a test can narrow them.
func (h *host) route() cwa.Route {
	return cwa.Route{
		Name: route, Version: "poc/v1",
		Tenant: tenant, User: user, Task: task,
		Instructions: "You operate an OpenShift cluster for the user. Answer from the observations; call a tool when they do not cover the question; never run a tool the user did not ask for.",
		Producers:    []cwa.Producer{{ID: h.producerID, Slots: h.slots, Verified: h.routeVerified}},
		ProfileID:    "odh-tool-agent",
	}
}

// routePolicy is the odh-agent-loop draft from mapping.md, section 5.1.
func (h *host) routePolicy() object { return h.route().Policy() }

// snapshot freezes one request with the producer's batch, the grant and the
// query.
func (h *host) snapshot(batch *producer.Batch, caps capability.Result, query string, budget int) (object, error) {
	return h.route().Snapshot(cwa.Input{
		Now:            h.now(),
		Budget:         budget,
		ReservedOutput: 1024,
		MarginPercent:  10,
		Batches:        map[string]*producer.Batch{h.producerID: batch},
		Capabilities:   caps,
		Query:          query,
	})
}
