// Package conformance runs the producer fixtures under cases/: each case's
// input.json through the mapper and the stub policy, compared with its
// expected files as canonical JSON. docs/fixtures.md defines the files.
package conformance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/contextwindowarchitecture/mcp-producer-go/capability"
	"github.com/contextwindowarchitecture/mcp-producer-go/capability/allowlist"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

// Case is case.json.
type Case struct {
	ID          string   `json:"id"`
	Rules       []string `json:"rules"`
	Description string   `json:"description"`
}

// Input is input.json.
type Input struct {
	RecordedFrom json.RawMessage `json:"recorded_from,omitempty"`
	Context      InputContext    `json:"context"`
	Options      InputOptions    `json:"options"`
	Calls        []InputCall     `json:"calls"`
	Reads        []InputRead     `json:"reads"`
	Prompts      []InputPrompt   `json:"prompts"`
	Tools        *InputTools     `json:"tools,omitempty"`
}

// InputContext is producer.Context with a default receipt time.
type InputContext struct {
	ProducerID string         `json:"producer_id"`
	Scope      producer.Scope `json:"scope"`
	Verified   bool           `json:"verified"`
	ReceivedAt string         `json:"received_at"`
}

// InputOptions holds producer and capability options and the built-in hooks.
type InputOptions struct {
	KeyByCall                bool            `json:"key_by_call"`
	KeyByCallFromAnnotations bool            `json:"key_by_call_from_annotations"`
	NoVariants               []string        `json:"no_variants"`
	PublicScope              *producer.Scope `json:"public_scope"`
	TokenBudgets             map[string]int  `json:"token_budgets"`
	IncludeOutputSchema      bool            `json:"include_output_schema"`
	SourceTemplate           string          `json:"source_template"`
	ReadSourceTemplate       string          `json:"read_source_template"`
	EligibilityTemplate      string          `json:"eligibility_template"`
	Redact                   []Redaction     `json:"redact"`
	Head                     int             `json:"head"`
	Describe                 string          `json:"describe"`
	Rerank                   *float64        `json:"rerank"`
}

// Redaction is one literal replacement of the redact hook.
type Redaction struct {
	Find string `json:"find"`
	With string `json:"with"`
}

// InputCall is one recorded tools/call.
type InputCall struct {
	ID           string               `json:"id"`
	Tool         string               `json:"tool"`
	Arguments    json.RawMessage      `json:"arguments,omitempty"`
	ReadOnlyHint *bool                `json:"read_only_hint,omitempty"`
	ReceivedAt   string               `json:"received_at,omitempty"`
	Result       *wire.CallToolResult `json:"result,omitempty"`
	Error        *wire.Error          `json:"error,omitempty"`
}

// InputRead is one recorded resources/read.
type InputRead struct {
	ID      string `json:"id"`
	URI     string `json:"uri"`
	Purpose string `json:"purpose,omitempty"`
	Query   string `json:"query,omitempty"`
	// LastModified is the resource's lastModified annotation from
	// resources/list, as the host would pass it.
	LastModified string                   `json:"last_modified,omitempty"`
	ReceivedAt   string                   `json:"received_at,omitempty"`
	Result       *wire.ReadResourceResult `json:"result,omitempty"`
	Error        *wire.Error              `json:"error,omitempty"`
}

// InputPrompt is one recorded prompts/get.
type InputPrompt struct {
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	ReceivedAt string                `json:"received_at,omitempty"`
	Result     *wire.GetPromptResult `json:"result"`
}

// InputTools is a tools/list result with the allow-list and request the stub
// policy decides with.
type InputTools struct {
	List      []wire.Tool    `json:"list"`
	Allowlist allowlist.File `json:"allowlist"`
	Request   struct {
		Route string `json:"route"`
		User  string `json:"user"`
		At    string `json:"at"`
	} `json:"request"`
}

// Report is expected.report.json.
type Report struct {
	Suppressed []producer.Suppressed `json:"suppressed"`
	Proposals  *Proposals            `json:"proposals,omitempty"`
}

// Proposals is the stub policy's result for the input's tools.
type Proposals struct {
	Admitted []producer.Item       `json:"admitted"`
	Declined []capability.Declined `json:"declined"`
	Grant    capability.Grant      `json:"grant"`
}

// Dir is one case directory.
type Dir struct {
	Path     string
	Case     Case
	Input    Input
	Expected *producer.Batch
	Report   *Report
}

// Load reads a case directory. Expected files are optional, for a case being
// written.
func Load(path string) (*Dir, error) {
	d := &Dir{Path: path}
	if err := readJSON(filepath.Join(path, "case.json"), &d.Case); err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(path, "input.json"), &d.Input); err != nil {
		return nil, err
	}
	if d.Case.ID != filepath.Base(path) {
		return nil, fmt.Errorf("%s: case.json id %q is not the directory name", path, d.Case.ID)
	}
	for _, f := range []struct {
		name string
		into any
	}{{"expected.batch.json", &d.Expected}, {"expected.report.json", &d.Report}} {
		p := filepath.Join(path, f.name)
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if err := readJSON(p, f.into); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// LoadAll reads every case under root, in id order.
func LoadAll(root string) ([]*Dir, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var dirs []*Dir
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		d, err := Load(filepath.Join(root, e.Name()))
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Case.ID < dirs[j].Case.ID })
	return dirs, nil
}

func readJSON(path string, into any) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func parseTime(s, fallback, what string) (time.Time, error) {
	if s == "" {
		s = fallback
	}
	if s == "" {
		return time.Time{}, fmt.Errorf("%s has no received_at and context sets no default", what)
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", what, err)
	}
	return t, nil
}

// fill renders a template: {name} placeholders from the values map. A
// placeholder with no value yields "", so the mapper's default applies.
func fill(template string, values map[string]string) string {
	out := template
	for strings.Contains(out, "{") {
		start := strings.Index(out, "{")
		end := strings.Index(out[start:], "}")
		if end < 0 {
			break
		}
		key := out[start+1 : start+end]
		v, ok := values[key]
		if !ok {
			return ""
		}
		out = out[:start] + v + out[start+end+1:]
	}
	return out
}

// argumentValues flattens a call's top-level arguments to strings.
func argumentValues(args json.RawMessage) map[string]string {
	values := map[string]string{}
	if len(args) == 0 {
		return values
	}
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return values
	}
	for k, v := range m {
		switch x := v.(type) {
		case string:
			values[k] = x
		case float64:
			values[k] = strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", x), "0"), ".")
		case bool:
			values[k] = fmt.Sprint(x)
		}
	}
	return values
}
