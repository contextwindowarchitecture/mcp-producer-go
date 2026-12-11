// Command mcp-producer maintains the producer fixtures and probes live
// servers.
//
//	mcp-producer map -case conformance/cases/<id>      rewrite a case's expected files from its input.json
//	mcp-producer map -all                              the same for every case
//	mcp-producer report                                rewrite conformance-report.json from a run of every case
//	mcp-producer probe ...                             call a live server; see probe.go
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/contextwindowarchitecture/mcp-producer-go/conformance"
)

const (
	casesDir   = "conformance/cases"
	reportFile = "conformance-report.json"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "map":
		err = runMap(os.Args[2:])
	case "report":
		err = runReport(os.Args[2:])
	case "probe":
		err = runProbe(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "mcp-producer:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: mcp-producer map|report|probe ...; run from the repository root")
	os.Exit(2)
}

func runMap(args []string) error {
	fs := flag.NewFlagSet("map", flag.ExitOnError)
	dir := fs.String("case", "", "the case directory to rewrite")
	all := fs.Bool("all", false, "rewrite every case under "+casesDir)
	if err := fs.Parse(args); err != nil {
		return err
	}
	var dirs []*conformance.Dir
	switch {
	case *all:
		var err error
		if dirs, err = conformance.LoadAll(casesDir); err != nil {
			return err
		}
	case *dir != "":
		d, err := conformance.Load(filepath.Clean(*dir))
		if err != nil {
			return err
		}
		dirs = []*conformance.Dir{d}
	default:
		return fmt.Errorf("map needs -case <dir> or -all")
	}
	for _, d := range dirs {
		if err := conformance.Write(d); err != nil {
			return fmt.Errorf("%s: %w", d.Case.ID, err)
		}
		fmt.Println("wrote", d.Path)
	}
	return nil
}

func runReport(args []string) error {
	fs := flag.NewFlagSet("report", flag.ExitOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	r, err := conformance.BuildReport(casesDir)
	if err != nil {
		return err
	}
	body, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(reportFile, append(body, '\n'), 0o644); err != nil {
		return err
	}
	passed := 0
	for _, c := range r.Report.Cases {
		if c.Outcome == "passed" {
			passed++
		} else {
			fmt.Printf("%s: %s: %s\n", c.ID, c.Outcome, c.Detail)
		}
	}
	fmt.Printf("%d of %d cases passed; wrote %s\n", passed, len(r.Report.Cases), reportFile)
	return nil
}
