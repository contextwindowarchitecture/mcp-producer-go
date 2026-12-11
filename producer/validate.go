package producer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/dlclark/regexp2"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/contextwindowarchitecture/mcp-producer-go/internal/contract"
)

const (
	itemSchemaURL  = "https://contextwindowarchitecture.io/schema/context_item.schema.json"
	batchSchemaURL = "https://contextwindowarchitecture.io/schema/producer_batch.schema.json"
)

var (
	schemaOnce  sync.Once
	batchSchema *jsonschema.Schema
	schemaErr   error
)

// Validate checks a batch from this producer: it must be valid against the
// embedded producer_batch.schema.json, with format assertions on, and every
// item must be in one of the two evidence slots, the only slots an mcp
// producer may send (R-15). A tool definition in governance.capabilities is
// the capability policy's to emit, never this producer's, and is refused
// here before any assembler sees it. A batch that passes may still be
// excluded by an assembler on the route's rules.
func Validate(b *Batch) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return fmt.Errorf("producer: %w", err)
	}
	if err := ValidateJSON(raw); err != nil {
		return err
	}
	for _, item := range b.Items {
		if item.Slot != SlotToolResults && item.Slot != SlotKnowledge {
			return fmt.Errorf("producer: item %s is in slot %s, which an mcp producer may not send (R-15)", item.ID, item.Slot)
		}
	}
	return nil
}

// ValidateJSON checks a batch given as JSON bytes against the schema alone,
// without the slot rule, so a policy's items can be checked with it too.
func ValidateJSON(raw []byte) error {
	schemaOnce.Do(compile)
	if schemaErr != nil {
		return schemaErr
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("producer: %w", err)
	}
	if err := batchSchema.Validate(v); err != nil {
		return fmt.Errorf("producer: batch is not valid: %w", err)
	}
	return nil
}

func compile() {
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	// The published patterns use ECMAScript syntax, including lookahead,
	// which the standard library's regexp does not accept.
	c.UseRegexpEngine(func(pattern string) (jsonschema.Regexp, error) {
		re, err := regexp2.Compile(pattern, regexp2.ECMAScript)
		if err != nil {
			return nil, err
		}
		return ecmaRegexp{re}, nil
	})
	for name, url := range map[string]string{"context_item": itemSchemaURL, "producer_batch": batchSchemaURL} {
		body, err := contract.Schema(name)
		if err != nil {
			schemaErr = fmt.Errorf("producer: %w", err)
			return
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(body))
		if err != nil {
			schemaErr = fmt.Errorf("producer: %s: %w", name, err)
			return
		}
		if err := c.AddResource(url, doc); err != nil {
			schemaErr = fmt.Errorf("producer: %s: %w", name, err)
			return
		}
	}
	batchSchema, schemaErr = c.Compile(batchSchemaURL)
}

type ecmaRegexp struct{ re *regexp2.Regexp }

func (r ecmaRegexp) MatchString(s string) bool {
	ok, err := r.re.MatchString(s)
	return err == nil && ok
}

func (r ecmaRegexp) String() string { return r.re.String() }
