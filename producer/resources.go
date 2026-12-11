package producer

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/contextwindowarchitecture/mcp-producer-go/canon"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

// MapResource maps one resources/read to its items: one per contents entry,
// as guides/mcp.md, "Resources", lays out. A read for knowledge needs a
// relevance score from Hooks.Rerank; without one its items go to
// evidence.tool_results and the fallback is reported.
func (m *Mapper) MapResource(read Read) ([]Item, []Suppressed, error) {
	if err := m.checkRead(read); err != nil {
		return nil, nil, err
	}
	whole := Suppressed{ReadID: read.ID, Block: -1, Type: "result", URI: read.URI}
	if read.Error != nil {
		whole.Why = WhyRPCError
		return nil, []Suppressed{whole}, nil
	}
	if len(read.Result.Contents) == 0 {
		whole.Why = WhyEmptyResult
		return nil, []Suppressed{whole}, nil
	}

	scope, err := m.readScope(read)
	if err != nil {
		return nil, nil, err
	}
	expires := ""
	if ttl := read.Result.TTLMs; ttl != nil && *ttl > 0 {
		expires = read.ReceivedAt.Add(time.Duration(*ttl) * time.Millisecond).UTC().Format(time.RFC3339Nano)
	}

	var items []Item
	var suppressed []Suppressed
	for i, contents := range read.Result.Contents {
		s := Suppressed{ReadID: read.ID, Block: i, Type: "contents", URI: contents.URI}
		if contents.Annotations.UserOnly() {
			s.Why = WhyAudienceUser
			suppressed = append(suppressed, s)
			continue
		}
		body, lineage := contents.Text, "verbatim"
		if body == "" {
			body, lineage = m.describeResource(read, contents)
			if body == "" {
				s.Why = WhyNonText
				suppressed = append(suppressed, s)
				continue
			}
		}
		source := contents.URI
		if m.Hooks.ReadSource != nil {
			if v := m.Hooks.ReadSource(read, contents); v != "" {
				source = v
			}
		}
		item := m.item(fmt.Sprintf("%s#%d", read.ID, i), source, body, read.ReceivedAt, lineage)
		item.Scope = scope
		item.Expires = expires
		item.SourceVersion = canon.Version([]byte(body))
		if a := lastModified(contents.Annotations); a != "" {
			item.SourceVersion = a
		}
		item.Eligibility = fmt.Sprintf("%s resource %s", m.Context.ProducerID, contents.URI)
		if read.Purpose == PurposeKnowledge {
			if relevance, ok := m.rerank(read, contents, body); ok {
				item.Slot, item.Authority, item.Relevance = SlotKnowledge, "reference_only", &relevance
			} else {
				s.Why = WhyNoRerank
				suppressed = append(suppressed, s)
			}
		}
		items = append(items, item)
	}
	return items, suppressed, nil
}

// ResourceItems emits the embedded resources in a prompts/get result as
// evidence, one item per resource block. The messages themselves are the
// application's to carry (guides/mcp.md, "Prompts"); the producer emits
// nothing for them.
func (m *Mapper) ResourceItems(prompt Prompt) ([]Item, []Suppressed, error) {
	switch {
	case strings.TrimSpace(prompt.ID) == "":
		return nil, nil, errors.New("producer: prompt has no id")
	case prompt.Result == nil:
		return nil, nil, fmt.Errorf("producer: prompt %s has no result", prompt.ID)
	case prompt.ReceivedAt.IsZero():
		return nil, nil, fmt.Errorf("producer: prompt %s has no ReceivedAt", prompt.ID)
	case strings.TrimSpace(m.Context.ProducerID) == "":
		return nil, nil, errors.New("producer: Context.ProducerID is empty")
	}
	var items []Item
	var suppressed []Suppressed
	for mi, msg := range prompt.Result.Messages {
		blocks, err := msg.Blocks()
		if err != nil {
			return nil, nil, fmt.Errorf("producer: prompt %s message %d: %w", prompt.ID, mi, err)
		}
		for bi, block := range blocks {
			if block.Type != "resource" || block.Resource == nil {
				continue
			}
			res := block.Resource
			s := Suppressed{PromptID: prompt.ID, Block: bi, Type: block.Type, URI: res.URI}
			if block.Annotations.UserOnly() || res.Annotations.UserOnly() {
				s.Why = WhyAudienceUser
				suppressed = append(suppressed, s)
				continue
			}
			if res.Text == "" {
				s.Why = WhyNonText
				suppressed = append(suppressed, s)
				continue
			}
			item := m.item(fmt.Sprintf("%s#%d.%d", prompt.ID, mi, bi), res.URI, res.Text, prompt.ReceivedAt, "verbatim")
			item.SourceVersion = canon.Version([]byte(res.Text))
			if a := lastModified(block.Annotations, res.Annotations); a != "" {
				item.SourceVersion = a
			}
			item.Eligibility = fmt.Sprintf("%s prompt %s embedded resource %s", m.Context.ProducerID, prompt.Name, res.URI)
			items = append(items, item)
		}
	}
	return items, suppressed, nil
}

func (m *Mapper) checkRead(read Read) error {
	switch {
	case strings.TrimSpace(read.ID) == "":
		return errors.New("producer: read has no id")
	case strings.TrimSpace(read.URI) == "":
		return fmt.Errorf("producer: read %s names no uri", read.ID)
	case read.ReceivedAt.IsZero():
		return fmt.Errorf("producer: read %s has no ReceivedAt", read.ID)
	case (read.Result == nil) == (read.Error == nil):
		return fmt.Errorf("producer: read %s needs exactly one of Result and Error", read.ID)
	case read.Purpose != "" && read.Purpose != PurposeToolResults && read.Purpose != PurposeKnowledge:
		return fmt.Errorf("producer: read %s has unknown purpose %q", read.ID, read.Purpose)
	case strings.TrimSpace(m.Context.ProducerID) == "":
		return errors.New("producer: Context.ProducerID is empty")
	}
	return nil
}

// readScope is the scope a read's items carry. Private content depends on
// the caller's authorization and must carry tenant or user; public content
// carries Options.PublicScope when the host set one.
func (m *Mapper) readScope(read Read) (*Scope, error) {
	switch read.Result.CacheScope {
	case "private":
		if m.Context.Scope.Tenant == "" && m.Context.Scope.User == "" {
			return nil, fmt.Errorf("producer: read %s is private but Context.Scope has neither tenant nor user", read.ID)
		}
	case "public":
		if m.Options.PublicScope != nil {
			if m.Options.PublicScope.IsZero() {
				return nil, nil
			}
			scope := *m.Options.PublicScope
			return &scope, nil
		}
	}
	if m.Context.Scope.IsZero() {
		return nil, nil
	}
	scope := m.Context.Scope
	return &scope, nil
}

func (m *Mapper) rerank(read Read, contents wire.ResourceContents, body string) (float64, bool) {
	if m.Hooks.Rerank == nil {
		return 0, false
	}
	return m.Hooks.Rerank(read, contents, body)
}

func (m *Mapper) describeResource(read Read, contents wire.ResourceContents) (string, string) {
	if m.Hooks.DescribeResource == nil {
		return "", ""
	}
	text, lineage := m.Hooks.DescribeResource(read, contents)
	if text == "" {
		return "", ""
	}
	if lineage != "generated" {
		lineage = "extracted"
	}
	return text, lineage
}
