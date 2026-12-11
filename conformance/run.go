package conformance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/contextwindowarchitecture/mcp-producer-go/canon"
	"github.com/contextwindowarchitecture/mcp-producer-go/capability"
	"github.com/contextwindowarchitecture/mcp-producer-go/capability/allowlist"
	"github.com/contextwindowarchitecture/mcp-producer-go/internal/contract"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

// Run maps an input with this implementation and returns the batch and
// report it produces. The batch is validated.
func Run(in Input) (*producer.Batch, *Report, error) {
	m := producer.New(
		producer.Context{ProducerID: in.Context.ProducerID, Scope: in.Context.Scope, Verified: in.Context.Verified},
		producer.Options{
			KeyByCall:                in.Options.KeyByCall,
			KeyByCallFromAnnotations: in.Options.KeyByCallFromAnnotations,
			NoVariants:               in.Options.NoVariants,
			TokenBudgets:             in.Options.TokenBudgets,
			PublicScope:              in.Options.PublicScope,
		},
		hooks(in),
	)
	batch := producer.NewBatch()
	report := &Report{Suppressed: []producer.Suppressed{}}

	for _, c := range in.Calls {
		at, err := parseTime(c.ReceivedAt, in.Context.ReceivedAt, "call "+c.ID)
		if err != nil {
			return nil, nil, err
		}
		items, suppressed, err := m.MapCall(producer.Call{
			ID: c.ID, Tool: c.Tool, Arguments: c.Arguments, ReadOnlyHint: c.ReadOnlyHint,
			Result: c.Result, Error: c.Error, ReceivedAt: at,
		})
		if err != nil {
			return nil, nil, err
		}
		batch.Add(items...)
		report.Suppressed = append(report.Suppressed, suppressed...)
	}
	for _, r := range in.Reads {
		at, err := parseTime(r.ReceivedAt, in.Context.ReceivedAt, "read "+r.ID)
		if err != nil {
			return nil, nil, err
		}
		items, suppressed, err := m.MapResource(producer.Read{
			ID: r.ID, URI: r.URI, Purpose: producer.Purpose(r.Purpose), Query: r.Query,
			LastModified: r.LastModified, Result: r.Result, Error: r.Error, ReceivedAt: at,
		})
		if err != nil {
			return nil, nil, err
		}
		batch.Add(items...)
		report.Suppressed = append(report.Suppressed, suppressed...)
	}
	for _, p := range in.Prompts {
		at, err := parseTime(p.ReceivedAt, in.Context.ReceivedAt, "prompt "+p.ID)
		if err != nil {
			return nil, nil, err
		}
		items, suppressed, err := m.ResourceItems(producer.Prompt{ID: p.ID, Name: p.Name, Result: p.Result, ReceivedAt: at})
		if err != nil {
			return nil, nil, err
		}
		batch.Add(items...)
		report.Suppressed = append(report.Suppressed, suppressed...)
	}
	if err := producer.Validate(batch); err != nil {
		return nil, nil, err
	}

	if in.Tools != nil {
		proposals, err := capability.ProposeAll(in.Context.ProducerID, in.Tools.List, capability.Options{IncludeOutputSchema: in.Options.IncludeOutputSchema})
		if err != nil {
			return nil, nil, err
		}
		policy, err := allowlist.New(in.Tools.Allowlist)
		if err != nil {
			return nil, nil, err
		}
		at, err := parseTime(in.Tools.Request.At, in.Context.ReceivedAt, "tools request")
		if err != nil {
			return nil, nil, err
		}
		res, err := policy.Propose(capability.Request{Route: in.Tools.Request.Route, User: in.Tools.Request.User, At: at}, proposals)
		if err != nil {
			return nil, nil, err
		}
		report.Proposals = &Proposals{Admitted: res.Admitted, Declined: res.Declined, Grant: res.Grant}
	}
	return batch, report, nil
}

// hooks builds the built-in hooks docs/fixtures.md names.
func hooks(in Input) producer.Hooks {
	var h producer.Hooks
	o := in.Options
	base := func(c producer.Call) map[string]string {
		v := argumentValues(c.Arguments)
		v["tool"], v["producer"], v["call_id"] = c.Tool, in.Context.ProducerID, c.ID
		return v
	}
	if o.SourceTemplate != "" {
		h.Source = func(c producer.Call) string { return fill(o.SourceTemplate, base(c)) }
	}
	if o.EligibilityTemplate != "" {
		h.Eligibility = func(c producer.Call) string { return fill(o.EligibilityTemplate, base(c)) }
	}
	if o.ReadSourceTemplate != "" {
		h.ReadSource = func(r producer.Read, c wire.ResourceContents) string {
			return fill(o.ReadSourceTemplate, map[string]string{"uri": c.URI, "read_id": r.ID, "producer": in.Context.ProducerID})
		}
	}
	if len(o.Redact) > 0 {
		h.Redactor = func(c producer.Call, body string) (string, bool) {
			out := body
			for _, r := range o.Redact {
				if r.Find != "" {
					out = strings.ReplaceAll(out, r.Find, r.With)
				}
			}
			return out, out != body
		}
	}
	if o.Head > 0 {
		h.Variants = func(it producer.Item) []producer.Variant {
			runes := []rune(it.Body)
			if len(runes) <= o.Head {
				return nil
			}
			return []producer.Variant{{ID: it.ID + ".head", Body: string(runes[:o.Head]), Method: "head", Lineage: "extracted"}}
		}
	}
	if o.Describe == "mime_label" {
		h.Describer = func(c producer.Call, b wire.Content) (string, string) {
			if b.Type == "resource" && b.Resource != nil {
				return "blob " + b.Resource.MIMEType, "extracted"
			}
			return b.Type + " " + b.MIMEType, "extracted"
		}
		h.DescribeResource = func(r producer.Read, c wire.ResourceContents) (string, string) {
			return "blob " + c.MIMEType, "extracted"
		}
	}
	if o.Rerank != nil {
		score := *o.Rerank
		h.Rerank = func(producer.Read, wire.ResourceContents, string) (float64, bool) { return score, true }
	}
	return h
}

// Outcome is one case's result.
type Outcome struct {
	ID      string   `json:"id"`
	Rules   []string `json:"rules"`
	Outcome string   `json:"outcome"`
	Detail  string   `json:"detail,omitempty"`
}

// Check runs a case and compares the batch and report with the expected
// files as canonical JSON.
func Check(d *Dir) Outcome {
	out := Outcome{ID: d.Case.ID, Rules: d.Case.Rules, Outcome: "passed"}
	batch, report, err := Run(d.Input)
	if err != nil {
		out.Outcome, out.Detail = "failed", err.Error()
		return out
	}
	if d.Expected == nil || d.Report == nil {
		out.Outcome, out.Detail = "failed", "expected files are missing"
		return out
	}
	if detail := differs("batch", batch, d.Expected); detail != "" {
		out.Outcome, out.Detail = "failed", detail
		return out
	}
	if detail := differs("report", report, d.Report); detail != "" {
		out.Outcome, out.Detail = "failed", detail
	}
	return out
}

// differs returns "" when got and want have the same canonical bytes, else
// where they first differ.
func differs(what string, got, want any) string {
	g, err := canon.Marshal(got)
	if err != nil {
		return what + ": " + err.Error()
	}
	w, err := canon.Marshal(want)
	if err != nil {
		return what + ": expected: " + err.Error()
	}
	if string(g) == string(w) {
		return ""
	}
	i := 0
	for i < len(g) && i < len(w) && g[i] == w[i] {
		i++
	}
	lo := i - 40
	if lo < 0 {
		lo = 0
	}
	return fmt.Sprintf("%s differs at byte %d: got %q, want %q", what, i, clip(g, lo, i+40), clip(w, lo, i+40))
}

func clip(b []byte, lo, hi int) string {
	if hi > len(b) {
		hi = len(b)
	}
	return string(b[lo:hi])
}

// CorpusReport is conformance-report.json, in the shape of the
// specification repository's implementations/<language>.json.
type CorpusReport struct {
	Source string `json:"source"`
	Report struct {
		Implementation struct {
			Name     string `json:"name"`
			Version  string `json:"version"`
			Language string `json:"language"`
		} `json:"implementation"`
		Contract struct {
			Repository string `json:"repository"`
			Commit     string `json:"commit"`
			Dirty      bool   `json:"dirty"`
		} `json:"contract"`
		Cases []Outcome `json:"cases"`
	} `json:"report"`
}

// Write regenerates a case's expected files from its input with this
// implementation.
func Write(d *Dir) error {
	batch, report, err := Run(d.Input)
	if err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(d.Path, "expected.batch.json"), batch); err != nil {
		return err
	}
	return writeJSON(filepath.Join(d.Path, "expected.report.json"), report)
}

// writeJSON stores v indented with sorted keys.
func writeJSON(path string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return err
	}
	pretty, err := json.MarshalIndent(generic, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(pretty, '\n'), 0o644)
}

// Module is the implementation's module path, the report's source and name.
const Module = "github.com/contextwindowarchitecture/mcp-producer-go"

// BuildReport runs the corpus and assembles conformance-report.json.
func BuildReport(root string) (*CorpusReport, error) {
	dirs, err := LoadAll(root)
	if err != nil {
		return nil, err
	}
	lock, err := contract.ReadLock()
	if err != nil {
		return nil, err
	}
	r := &CorpusReport{Source: Module}
	r.Report.Implementation.Name = Module
	r.Report.Implementation.Version = producer.Version
	r.Report.Implementation.Language = "Go"
	r.Report.Contract.Repository = lock.Repository
	r.Report.Contract.Commit = lock.SpecCommit
	r.Report.Contract.Dirty = lock.Dirty
	r.Report.Cases = []Outcome{}
	for _, d := range dirs {
		r.Report.Cases = append(r.Report.Cases, Check(d))
	}
	return r, nil
}
