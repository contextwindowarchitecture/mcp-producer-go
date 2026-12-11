package producer

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/contextwindowarchitecture/mcp-producer-go/canon"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

// Mapper turns calls to one MCP server into items, under one Context.
type Mapper struct {
	Context Context
	Options Options
	Hooks   Hooks
}

// New returns a mapper for one server.
func New(ctx Context, opts Options, hooks Hooks) *Mapper {
	return &Mapper{Context: ctx, Options: opts, Hooks: hooks}
}

// MapCall maps one tools/call to its items: one for the call, plus one per
// embedded resource, and reports what it suppressed. A call that ended in a
// JSON-RPC error, or whose result is input_required, yields no item.
func (m *Mapper) MapCall(call Call) ([]Item, []Suppressed, error) {
	if err := m.check(call); err != nil {
		return nil, nil, err
	}
	if call.Error != nil {
		return nil, []Suppressed{{CallID: call.ID, Block: -1, Type: "result", Why: WhyRPCError}}, nil
	}
	if !call.Result.Complete() {
		return nil, []Suppressed{{CallID: call.ID, Block: -1, Type: "result", Why: WhyIncomplete}}, nil
	}

	var (
		items      []Item
		suppressed []Suppressed
		texts      []string
		lineage    = "verbatim"
	)
	for i, block := range call.Result.Content {
		if block.Annotations.UserOnly() {
			suppressed = append(suppressed, Suppressed{CallID: call.ID, Block: i, Type: block.Type, URI: blockURI(block), Why: WhyAudienceUser})
			continue
		}
		switch block.Type {
		case "text":
			texts = append(texts, block.Text)
		case "image", "audio":
			text, l := m.describe(call, block)
			if text == "" {
				suppressed = append(suppressed, Suppressed{CallID: call.ID, Block: i, Type: block.Type, Why: WhyNonText})
				continue
			}
			texts = append(texts, text)
			lineage = widen(lineage, l)
		case "resource":
			item, s, ok := m.embedded(call, i, block)
			if ok {
				items = append(items, item)
			} else {
				suppressed = append(suppressed, s)
			}
		case "resource_link":
			texts = append(texts, linkText(block))
			lineage = widen(lineage, "extracted")
		default:
			// An unknown block type has nothing the mapper can place.
			suppressed = append(suppressed, Suppressed{CallID: call.ID, Block: i, Type: block.Type, Why: WhyNonText})
		}
	}

	body, l, err := m.body(call, texts)
	if err != nil {
		return nil, nil, err
	}
	lineage = widen(lineage, l)
	if strings.TrimSpace(body) == "" {
		suppressed = append(suppressed, Suppressed{CallID: call.ID, Block: -1, Type: "result", Why: WhyEmptyResult})
		return items, suppressed, nil
	}
	if m.Hooks.Redactor != nil {
		if redacted, changed := m.Hooks.Redactor(call, body); changed {
			body, lineage = redacted, "redacted"
		}
	}

	item := m.item(call.ID, m.source(call), body, call.ReceivedAt, lineage)
	item.SourceVersion = m.version(call, body)
	item.Eligibility = m.eligibility(call)
	item.Variants = m.variants(call, item)
	return append([]Item{item}, items...), suppressed, nil
}

func (m *Mapper) check(call Call) error {
	switch {
	case strings.TrimSpace(call.ID) == "":
		return errors.New("producer: call has no id")
	case strings.TrimSpace(call.Tool) == "":
		return fmt.Errorf("producer: call %s names no tool", call.ID)
	case call.ReceivedAt.IsZero():
		return fmt.Errorf("producer: call %s has no ReceivedAt", call.ID)
	case (call.Result == nil) == (call.Error == nil):
		return fmt.Errorf("producer: call %s needs exactly one of Result and Error", call.ID)
	case strings.TrimSpace(m.Context.ProducerID) == "":
		return errors.New("producer: Context.ProducerID is empty")
	}
	return nil
}

// body applies the body rule: structuredContent canonical when present, else
// the text blocks joined by a blank line; both, text first, when isError is
// true (docs/decisions.md, row 8). The lineage returned is "extracted" when
// the body combines the two.
func (m *Mapper) body(call Call, texts []string) (string, string, error) {
	text := strings.Join(texts, "\n\n")
	if len(call.Result.StructuredContent) == 0 {
		return text, "verbatim", nil
	}
	structured, err := canon.JSON(call.Result.StructuredContent)
	if err != nil {
		return "", "", fmt.Errorf("producer: call %s structuredContent: %w", call.ID, err)
	}
	if call.Result.IsError && strings.TrimSpace(text) != "" {
		return text + "\n\n" + string(structured), "extracted", nil
	}
	return string(structured), "verbatim", nil
}

// embedded maps an embedded-resource block to its own item, with the
// resource's URI as source.
func (m *Mapper) embedded(call Call, index int, block wire.Content) (Item, Suppressed, bool) {
	res := block.Resource
	if res == nil {
		return Item{}, Suppressed{CallID: call.ID, Block: index, Type: block.Type, Why: WhyNonText}, false
	}
	s := Suppressed{CallID: call.ID, Block: index, Type: block.Type, URI: res.URI}
	if res.Annotations.UserOnly() {
		s.Why = WhyAudienceUser
		return Item{}, s, false
	}
	body, lineage := res.Text, "verbatim"
	if body == "" {
		body, lineage = m.describe(call, block)
		if body == "" {
			s.Why = WhyNonText
			return Item{}, s, false
		}
	}
	source := res.URI
	if m.Hooks.ResourceSource != nil {
		if v := m.Hooks.ResourceSource(call, *res); v != "" {
			source = v
		}
	}
	item := m.item(fmt.Sprintf("%s#%d", call.ID, index), source, body, call.ReceivedAt, lineage)
	item.SourceVersion = canon.Version([]byte(body))
	if a := lastModified(block.Annotations, res.Annotations); a != "" {
		item.SourceVersion = a
	}
	item.Eligibility = fmt.Sprintf("%s %s embedded resource %s", m.Context.ProducerID, call.Tool, res.URI)
	return item, Suppressed{}, true
}

// item fills the fields every item from this server shares.
func (m *Mapper) item(id, source, body string, received time.Time, lineage string) Item {
	item := Item{
		ID:        id,
		Slot:      SlotToolResults,
		Source:    source,
		Authority: "observation",
		Trust:     "unverified",
		Freshness: received.UTC().Format(time.RFC3339Nano),
		Lineage:   lineage,
		Body:      body,
	}
	if !m.Context.Scope.IsZero() {
		scope := m.Context.Scope
		item.Scope = &scope
	}
	if !m.Context.Verified {
		item.InjectionRisk = "untrusted_content"
	}
	return item
}

// source is the call's source: the host's domain source, else
// "mcp:<tool>?<sha256 of canonical arguments>", with "#<call id>" appended
// when the options key by call.
func (m *Mapper) source(call Call) string {
	source := ""
	if m.Hooks.Source != nil {
		source = m.Hooks.Source(call)
	}
	if source == "" {
		source = "mcp:" + call.Tool
		if len(call.Arguments) > 0 {
			if args, err := canon.JSON(call.Arguments); err == nil && string(args) != "null" {
				source += "?" + canon.SHA256(args)
			}
		}
	}
	if m.keyByCall(call) {
		source += "#" + call.ID
	}
	return source
}

func (m *Mapper) keyByCall(call Call) bool {
	if m.Options.KeyByCall {
		return true
	}
	if m.Options.KeyByCallFromAnnotations && m.Context.Verified {
		return call.ReadOnlyHint == nil || !*call.ReadOnlyHint
	}
	return false
}

func (m *Mapper) version(call Call, body string) string {
	if m.Hooks.Version != nil {
		if v := m.Hooks.Version(call, body); v != "" {
			return v
		}
	}
	return canon.Version([]byte(body))
}

func (m *Mapper) eligibility(call Call) string {
	if m.Hooks.Eligibility != nil {
		if v := m.Hooks.Eligibility(call); strings.TrimSpace(v) != "" {
			return v
		}
	}
	return fmt.Sprintf("%s %s result", m.Context.ProducerID, call.Tool)
}

func (m *Mapper) variants(call Call, item Item) []Variant {
	if m.Hooks.Variants == nil {
		return nil
	}
	for _, tool := range m.Options.NoVariants {
		if tool == call.Tool {
			return nil
		}
	}
	return m.Hooks.Variants(item)
}

func (m *Mapper) describe(call Call, block wire.Content) (string, string) {
	if m.Hooks.Describer == nil {
		return "", ""
	}
	text, lineage := m.Hooks.Describer(call, block)
	if text == "" {
		return "", ""
	}
	if lineage != "generated" {
		lineage = "extracted"
	}
	return text, lineage
}

// linkText renders a resource_link as text for the call's body: the URI,
// then the name in parentheses, then the description after a colon, each
// only when present.
func linkText(block wire.Content) string {
	s := block.URI
	if block.Name != "" {
		s += " (" + block.Name + ")"
	}
	if block.Description != "" {
		s += ": " + block.Description
	}
	return s
}

func blockURI(block wire.Content) string {
	if block.Resource != nil {
		return block.Resource.URI
	}
	return block.URI
}

func lastModified(as ...*wire.Annotations) string {
	for _, a := range as {
		if a != nil && a.LastModified != "" {
			return a.LastModified
		}
	}
	return ""
}

// widen keeps the lineage furthest from verbatim: generated over extracted
// over verbatim.
func widen(current, next string) string {
	rank := map[string]int{"verbatim": 0, "extracted": 1, "generated": 2}
	if rank[next] > rank[current] {
		return next
	}
	return current
}
