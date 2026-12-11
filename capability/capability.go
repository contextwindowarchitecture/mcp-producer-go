// Package capability turns the tools an MCP server lists into proposals for
// the application's capability policy, and defines the interface such a
// policy presents. The producer never writes governance.capabilities itself
// (R-15): it proposes, the policy decides, and the policy's own items and
// grant go into the snapshot under the policy's identity.
package capability

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/contextwindowarchitecture/mcp-producer-go/canon"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

// Slot is the one slot a capability policy emits.
const Slot = "governance.capabilities"

// Proposal is one tool definition as the model would see it, offered to the
// policy. Body is the canonical JSON of name, description, inputSchema and,
// when the host sends it, outputSchema; title, icons and annotations are
// left out, since they are hints for the application, not text for the
// model (guides/mcp.md, "Tool definitions").
type Proposal struct {
	// ID is "tool:<producer id>/<tool name>": tool names are unique only
	// within a server.
	ID string
	// Producer is the id of the server the tool came from.
	Producer string
	// Name is the tool's name on its server.
	Name string
	// Body is the canonical definition.
	Body string
	// Hash is the SHA-256 of Body, which a policy pins.
	Hash string
	// Annotations are the server's hints, passed beside the body for a
	// policy that trusts the server. They are never part of Body.
	Annotations *wire.ToolAnnotations
}

// Options change how a proposal is built.
type Options struct {
	// IncludeOutputSchema puts the tool's outputSchema in the body when the
	// application sends it to the model.
	IncludeOutputSchema bool
}

// Propose builds the proposal for one tool.
func Propose(producerID string, tool wire.Tool, opts Options) (Proposal, error) {
	if strings.TrimSpace(producerID) == "" {
		return Proposal{}, errors.New("capability: producer id is empty")
	}
	if strings.TrimSpace(tool.Name) == "" {
		return Proposal{}, errors.New("capability: tool has no name")
	}
	def := map[string]any{"name": tool.Name}
	if tool.Description != "" {
		def["description"] = tool.Description
	}
	if len(tool.InputSchema) > 0 {
		var v any
		if err := json.Unmarshal(tool.InputSchema, &v); err != nil {
			return Proposal{}, fmt.Errorf("capability: %s inputSchema: %w", tool.Name, err)
		}
		def["inputSchema"] = v
	}
	if opts.IncludeOutputSchema && len(tool.OutputSchema) > 0 {
		var v any
		if err := json.Unmarshal(tool.OutputSchema, &v); err != nil {
			return Proposal{}, fmt.Errorf("capability: %s outputSchema: %w", tool.Name, err)
		}
		def["outputSchema"] = v
	}
	body, err := canon.Value(def)
	if err != nil {
		return Proposal{}, err
	}
	return Proposal{
		ID:          "tool:" + producerID + "/" + tool.Name,
		Producer:    producerID,
		Name:        tool.Name,
		Body:        string(body),
		Hash:        canon.SHA256(body),
		Annotations: tool.Annotations,
	}, nil
}

// ProposeAll builds a proposal for each tool of a tools/list result, in order.
func ProposeAll(producerID string, tools []wire.Tool, opts Options) ([]Proposal, error) {
	out := make([]Proposal, 0, len(tools))
	for _, tool := range tools {
		p, err := Propose(producerID, tool, opts)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// Request is the model call the policy decides for.
type Request struct {
	// Route is the route policy's id.
	Route string
	// User is the user the request runs for.
	User string
	// At is the assembly clock; admitted items take it as freshness.
	At time.Time
}

// Declined is one proposal the policy did not admit, with why.
type Declined struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

// Reasons a policy declines a proposal.
const (
	// ReasonNotListed: the allow-list for the route and user does not name
	// the tool.
	ReasonNotListed = "not_listed"
	// ReasonHashChanged: the definition's hash differs from the one the
	// policy approved, so the server changed the tool under its name.
	ReasonHashChanged = "hash_changed"
	// ReasonUnknownRoute: the policy has no allow-list for the route.
	ReasonUnknownRoute = "unknown_route"
)

// Grant is the snapshot's capability grant: the policy that decided, the
// allow-list version, and the ids it admitted (R-15).
type Grant struct {
	PolicyProducer   string   `json:"policy_producer"`
	AllowListVersion string   `json:"allow_list_version"`
	AllowedIDs       []string `json:"allowed_ids"`
}

// Result is a policy's answer: the governance.capabilities items for the
// admitted tools, under the policy's identity, the declined proposals and
// the grant.
type Result struct {
	Admitted []producer.Item
	Declined []Declined
	Grant    Grant
}

// Policy is the application's capability policy: it holds the versioned
// allow-list per route and user and decides which proposed tools the model
// may call. The library ships one stub, package allowlist, for tests and
// examples; an application brings its own.
type Policy interface {
	Propose(req Request, proposals []Proposal) (Result, error)
}
