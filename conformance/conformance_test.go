package conformance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/contextwindowarchitecture/mcp-producer-go/canon"
)

const (
	casesDir   = "cases"
	reportFile = "../conformance-report.json"
)

// TestCases runs every case and fails on any that does not pass.
func TestCases(t *testing.T) {
	dirs, err := LoadAll(casesDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) == 0 {
		t.Fatal("no cases")
	}
	for _, d := range dirs {
		t.Run(d.Case.ID, func(t *testing.T) {
			out := Check(d)
			if out.Outcome != "passed" {
				t.Error(out.Detail)
			}
			if len(d.Case.Rules) == 0 || d.Case.Description == "" {
				t.Error("case.json needs rules and a description")
			}
		})
	}
}

// TestReportCurrent holds conformance-report.json to a fresh run, so a stale
// report never lands.
func TestReportCurrent(t *testing.T) {
	fresh, err := BuildReport(casesDir)
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile(reportFile)
	if err != nil {
		t.Fatalf("%v; run: go run ./cmd/mcp-producer report", err)
	}
	got, _ := canon.Marshal(fresh)
	want, err := canon.JSON(committed)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("conformance-report.json is stale; run: go run ./cmd/mcp-producer report")
	}
	for _, c := range fresh.Report.Cases {
		if c.Outcome != "passed" {
			t.Errorf("%s: %s: %s", c.ID, c.Outcome, c.Detail)
		}
	}
}

// TestExpectedFilesFormatted holds every expected file to the stored form:
// indented, sorted keys, trailing newline.
func TestExpectedFilesFormatted(t *testing.T) {
	matches, _ := filepath.Glob(filepath.Join(casesDir, "*", "expected.*.json"))
	for _, path := range matches {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(body, &v); err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		want, _ := json.MarshalIndent(v, "", "  ")
		if string(body) != string(want)+"\n" {
			t.Errorf("%s is not in the stored form; run: go run ./cmd/mcp-producer map -case %s", path, filepath.Dir(path))
		}
	}
}
