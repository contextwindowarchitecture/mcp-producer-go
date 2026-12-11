package producer

import (
	"encoding/json"
	"time"

	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

// Slot names the two slots an mcp producer may send (R-15).
const (
	SlotToolResults = "evidence.tool_results"
	SlotKnowledge   = "evidence.knowledge"
)

// Context is what the host knows about one MCP server and the request the
// calls ran under. The host binds it; nothing in it comes from the server.
type Context struct {
	// ProducerID is the identity the application lists the server under in
	// its route policy, such as "crm-mcp". It prefixes default sources and
	// eligibility text.
	ProducerID string
	// Scope holds the request's scope keys. Every key set here is copied to
	// each item; a key left empty is not set on the item.
	Scope Scope
	// Verified reports that the route lists the server with verified: true.
	// Only then is injection_risk left off (R-10, R-15). It has no default.
	Verified bool
}

// Scope is an item's scope: the request keys the call ran under.
type Scope struct {
	Tenant  string `json:"tenant,omitempty"`
	User    string `json:"user,omitempty"`
	Session string `json:"session,omitempty"`
	Task    string `json:"task,omitempty"`
	Locale  string `json:"locale,omitempty"`
	Step    string `json:"step,omitempty"`
}

// IsZero reports whether no key is set.
func (s Scope) IsZero() bool { return s == Scope{} }

// Call is one tools/call the host made, with the response it received.
// Exactly one of Result and Error is set.
type Call struct {
	// ID is the host's id for the model's tool call, unique in the
	// application. It becomes the item's id.
	ID string
	// Tool is the tool name the call named.
	Tool string
	// Arguments is the call's arguments as sent, any JSON value or nil.
	Arguments json.RawMessage
	// Result is the JSON-RPC result; nil when the call ended in Error.
	Result *wire.CallToolResult
	// Error is the JSON-RPC error; nil when the call returned Result.
	Error *wire.Error
	// ReceivedAt is when the host received the response. It becomes
	// freshness, so the host supplies it.
	ReceivedAt time.Time
	// ReadOnlyHint is the tool's readOnlyHint annotation from tools/list,
	// when the host has it. Options.KeyByCallFromAnnotations reads it.
	ReadOnlyHint *bool
}

// Purpose says why the host read a resource, which decides its slot.
type Purpose string

const (
	// PurposeToolResults: the read observed the world's current state during
	// a tool loop. The item goes to evidence.tool_results with authority
	// observation.
	PurposeToolResults Purpose = "tool_results"
	// PurposeKnowledge: the user picked the resource, or the application
	// chose it as reference material. The item goes to evidence.knowledge
	// with authority reference_only and needs a relevance score from
	// Hooks.Rerank; without one it falls back to tool_results.
	PurposeKnowledge Purpose = "knowledge"
)

// Read is one resources/read the host made, with the response it received.
// Exactly one of Result and Error is set.
type Read struct {
	// ID is the host's id for the read, unique in the snapshot across
	// reads, since two reads of one URI can share a snapshot. Each contents
	// entry becomes the item ID + "#" + its index.
	ID string
	// URI is the resource the host asked for.
	URI string
	// Purpose decides the slot; empty means PurposeToolResults.
	Purpose Purpose
	// Query is the request the application reranks knowledge against, for
	// Hooks.Rerank.
	Query string
	// Result is the JSON-RPC result; nil when the read ended in Error.
	Result *wire.ReadResourceResult
	// Error is the JSON-RPC error; nil when the read returned Result.
	Error *wire.Error
	// LastModified is the lastModified annotation of the resource's entry in
	// resources/list, which the host has and the read result does not
	// carry. When set it becomes source_version of every item of the read.
	LastModified string
	// ReceivedAt is when the host received the response. It becomes
	// freshness, and with ttlMs the item's expires.
	ReceivedAt time.Time
}

// Prompt is one prompts/get the host made. Only the embedded resources in
// its messages are the producer's to emit; see ResourceItems.
type Prompt struct {
	// ID is the host's id for the prompt fetch, unique in the snapshot.
	ID string
	// Name is the prompt's name.
	Name string
	// Result is the JSON-RPC result.
	Result *wire.GetPromptResult
	// ReceivedAt is when the host received the response.
	ReceivedAt time.Time
}

// Options change the mapping in ways a host chooses per server.
type Options struct {
	// KeyByCall appends the call id to every default source, so two calls
	// with the same tool and arguments never supersede each other.
	KeyByCall bool
	// KeyByCallFromAnnotations keys by call when the tool's readOnlyHint is
	// absent or false. It applies only when Context.Verified is true, since
	// annotations are the server's claim.
	KeyByCallFromAnnotations bool
	// NoVariants lists tools whose items never get variants, whatever
	// Hooks.Variants returns.
	NoVariants []string
	// PublicScope, when set, is the scope items from a read with
	// cacheScope "public" carry in place of Context.Scope. Public content
	// does not depend on the caller, so the route may let it carry less.
	PublicScope *Scope
	// TokenBudgets caps the rendered body of a tool's item, by tool name,
	// as the item's token_budget. The assembler takes a shorter variant
	// within the cap when the item has one, and otherwise omits the item
	// as over_budget (R-16). A tool whose results are unbounded, such as a
	// log or a list, gets a budget and a head variant from Hooks.Variants.
	TokenBudgets map[string]int
}

// Hooks let a host refine fields the guide leaves to it. Each is optional,
// and a hook that returns the zero value leaves the default in place.
type Hooks struct {
	// Source returns the domain source of a call, such as "crm:orders/8821",
	// where the host knows one. Repeated reads of one thing should share it.
	Source func(call Call) string
	// ResourceSource returns the source for an embedded resource, in place
	// of its URI.
	ResourceSource func(call Call, resource wire.ResourceContents) string
	// Version returns the source_version of a call's body, where the result
	// names a version of its own.
	Version func(call Call, body string) string
	// Eligibility returns the item's eligibility text.
	Eligibility func(call Call) string
	// Redactor returns the body to emit in place of body, and whether it
	// changed it, in which case lineage becomes "redacted".
	Redactor func(call Call, body string) (string, bool)
	// Describer returns text to emit for an image, audio or blob block, and
	// the lineage that text has: "extracted" or "generated". An empty string
	// suppresses the block.
	Describer func(call Call, block wire.Content) (text, lineage string)
	// DescribeResource is Describer for a blob read with resources/read.
	DescribeResource func(read Read, contents wire.ResourceContents) (text, lineage string)
	// Rerank scores a knowledge resource against the read's Query, before
	// the freeze (R-13, R-18). ok false sends the item to tool_results
	// instead.
	Rerank func(read Read, contents wire.ResourceContents, body string) (relevance float64, ok bool)
	// ReadSource returns the source for a read's contents entry, in place
	// of its URI.
	ReadSource func(read Read, contents wire.ResourceContents) string
	// Variants returns shorter forms of an item, computed and cached by the
	// host (R-18).
	Variants func(item Item) []Variant
}

// Item is a CWA context item, with the fields an mcp producer sets. Field
// order follows the guide's worked example; canonical JSON reorders it.
type Item struct {
	ID            string    `json:"id"`
	Slot          string    `json:"slot"`
	Source        string    `json:"source"`
	SourceVersion string    `json:"source_version"`
	Authority     string    `json:"authority"`
	Trust         string    `json:"trust"`
	Freshness     string    `json:"freshness"`
	Expires       string    `json:"expires,omitempty"`
	Scope         *Scope    `json:"scope,omitempty"`
	Relevance     *float64  `json:"relevance,omitempty"`
	Lineage       string    `json:"lineage,omitempty"`
	InjectionRisk string    `json:"injection_risk,omitempty"`
	Eligibility   string    `json:"eligibility,omitempty"`
	TokenBudget   *int      `json:"token_budget,omitempty"`
	Variants      []Variant `json:"variants,omitempty"`
	Body          string    `json:"body"`
}

// Variant is a shorter body for an item (R-18).
type Variant struct {
	ID      string `json:"id"`
	Body    string `json:"body"`
	Method  string `json:"method"`
	Lineage string `json:"lineage"`
}

// Excluded is one row of a batch's excluded list: an entry the producer
// suppressed, with an exclusion code from contract/reasons.json (R-9).
type Excluded struct {
	ItemID       string `json:"item_id"`
	Reason       string `json:"reason"`
	Stage        string `json:"stage"`
	DuplicateOf  string `json:"duplicate_of,omitempty"`
	SupersededBy string `json:"superseded_by,omitempty"`
}

// Batch is one producer's handover for one model call.
type Batch struct {
	Items    []Item     `json:"items"`
	Excluded []Excluded `json:"excluded"`
}

// NewBatch returns an empty batch whose lists encode as [] rather than null.
func NewBatch() *Batch {
	return &Batch{Items: []Item{}, Excluded: []Excluded{}}
}

// Add appends items to the batch.
func (b *Batch) Add(items ...Item) { b.Items = append(b.Items, items...) }

// Suppressed records content the mapper did not turn into an item and for
// which no exclusion code exists, so it never enters excluded. Why is one of
// the Why constants.
type Suppressed struct {
	// CallID, ReadID or PromptID names the request the content came from.
	CallID   string `json:"call_id,omitempty"`
	ReadID   string `json:"read_id,omitempty"`
	PromptID string `json:"prompt_id,omitempty"`
	// Block is the index of the content block in the result, or -1 for the
	// whole result.
	Block int `json:"block"`
	// Type is the block's MCP content type, or "result".
	Type string `json:"type"`
	// URI is the resource's URI, for resource and resource_link blocks.
	URI string `json:"uri,omitempty"`
	Why string `json:"why"`
}

// Why values for Suppressed.
const (
	// WhyAudienceUser: the block is marked audience ["user"] alone.
	WhyAudienceUser = "audience_user"
	// WhyNonText: an image, audio or blob with no Describer text.
	WhyNonText = "non_text"
	// WhyEmptyResult: the result left no body to emit.
	WhyEmptyResult = "empty_result"
	// WhyRPCError: the call ended in a JSON-RPC error; nothing was observed.
	WhyRPCError = "rpc_error"
	// WhyIncomplete: the result is input_required, which the application
	// finishes before the freeze.
	WhyIncomplete = "incomplete"
	// WhyNoRerank: a knowledge read had no relevance score, so its items
	// went to tool_results. The item was emitted; this records the fallback.
	WhyNoRerank = "no_rerank"
)

// Report is what the mapper found beside the items: every suppression.
type Report struct {
	Suppressed []Suppressed `json:"suppressed"`
}
