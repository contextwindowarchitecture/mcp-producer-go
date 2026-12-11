// Package allowlist is a capability policy for tests and examples: a JSON
// allow-list of tool ids per route and user, with the hash of each
// definition it approved. It is a stub for the application's own policy,
// which R-15 places with the application.
package allowlist

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/contextwindowarchitecture/mcp-producer-go/capability"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

// File is the allow-list document.
type File struct {
	// Producer is the policy's own producer id in the route policy, listed
	// with kind capability_policy.
	Producer string `json:"producer"`
	// Version is the allow-list version, the first part of each item's
	// source_version.
	Version string `json:"version"`
	// Source is the items' source, such as "allowlist:support-chat".
	Source string `json:"source"`
	// Routes maps a route id to its rules.
	Routes map[string]Route `json:"routes"`
}

// Route is the allow-list for one route.
type Route struct {
	// Users lists who may use the route's tools; empty means everyone.
	Users []string `json:"users,omitempty"`
	// Tools maps a proposal id, "tool:<producer>/<name>", to its entry.
	Tools map[string]Entry `json:"tools"`
}

// Entry is one allowed tool.
type Entry struct {
	// Hash is the SHA-256 of the definition that was reviewed. Empty means
	// not yet reviewed: the policy pins the first hash it sees and declines
	// any later change.
	Hash string `json:"hash,omitempty"`
}

// Policy is the stub. It is safe for concurrent use.
type Policy struct {
	file   File
	mu     sync.Mutex
	pinned map[string]string // route + " " + id -> hash pinned at first sight
}

// Load reads an allow-list file.
func Load(path string) (*Policy, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("allowlist: %w", err)
	}
	var f File
	if err := json.Unmarshal(body, &f); err != nil {
		return nil, fmt.Errorf("allowlist: %s: %w", path, err)
	}
	return New(f)
}

// New builds the policy from a document.
func New(f File) (*Policy, error) {
	switch {
	case strings.TrimSpace(f.Producer) == "":
		return nil, fmt.Errorf("allowlist: producer is empty")
	case strings.TrimSpace(f.Version) == "":
		return nil, fmt.Errorf("allowlist: version is empty")
	case strings.TrimSpace(f.Source) == "":
		return nil, fmt.Errorf("allowlist: source is empty")
	}
	return &Policy{file: f, pinned: map[string]string{}}, nil
}

// Propose admits each proposal the route's list names for the user whose
// hash equals the one approved, pinning hashes not yet recorded.
func (p *Policy) Propose(req capability.Request, proposals []capability.Proposal) (capability.Result, error) {
	if req.At.IsZero() {
		return capability.Result{}, fmt.Errorf("allowlist: request has no At")
	}
	res := capability.Result{
		Admitted: []producer.Item{},
		Declined: []capability.Declined{},
		Grant:    capability.Grant{PolicyProducer: p.file.Producer, AllowListVersion: p.file.Version, AllowedIDs: []string{}},
	}
	route, ok := p.file.Routes[req.Route]
	if !ok {
		for _, pr := range proposals {
			res.Declined = append(res.Declined, capability.Declined{ID: pr.ID, Reason: capability.ReasonUnknownRoute, Detail: req.Route})
		}
		return res, nil
	}
	userAllowed := len(route.Users) == 0
	for _, u := range route.Users {
		userAllowed = userAllowed || u == req.User
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pr := range proposals {
		entry, listed := route.Tools[pr.ID]
		if !listed || !userAllowed {
			res.Declined = append(res.Declined, capability.Declined{ID: pr.ID, Reason: capability.ReasonNotListed})
			continue
		}
		approved := entry.Hash
		if approved == "" {
			key := req.Route + " " + pr.ID
			if approved = p.pinned[key]; approved == "" {
				p.pinned[key] = pr.Hash
				approved = pr.Hash
			}
		}
		if approved != pr.Hash {
			res.Declined = append(res.Declined, capability.Declined{ID: pr.ID, Reason: capability.ReasonHashChanged, Detail: "approved " + approved})
			continue
		}
		res.Admitted = append(res.Admitted, producer.Item{
			ID:            pr.ID,
			Slot:          capability.Slot,
			Source:        p.file.Source,
			SourceVersion: p.file.Version + "+sha256:" + pr.Hash,
			Authority:     "governing",
			Trust:         "verified",
			Freshness:     req.At.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
			Lineage:       "verbatim",
			InjectionRisk: "none",
			Eligibility:   fmt.Sprintf("allow-list %s route %s admits %s", p.file.Version, req.Route, pr.ID),
			Body:          pr.Body,
		})
		res.Grant.AllowedIDs = append(res.Grant.AllowedIDs, pr.ID)
	}
	sort.Strings(res.Grant.AllowedIDs)
	return res, nil
}

// Pinned returns the hashes pinned at first sight, keyed "<route> <id>", so
// a host can write them back into the file after review.
func (p *Policy) Pinned() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]string, len(p.pinned))
	for k, v := range p.pinned {
		out[k] = v
	}
	return out
}
