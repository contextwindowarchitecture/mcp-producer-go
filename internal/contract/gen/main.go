// Command gen copies the part of the published Context Window Architecture
// contract that a producer needs from a checkout of the specification
// repository into the cwa directory beside it, and writes cwa.lock.json with
// each file's SHA-256, the repository the checkout's origin names, the commit
// the files came from, and whether the checkout had uncommitted changes to
// them. It runs through go generate in package contract; run it by hand to
// name another checkout:
//
//	go run ./internal/contract/gen -spec ../contextwindowarchitecture
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Files is the contract a producer needs, as paths in the specification
// repository: the licence it ships under, the three schemas it validates
// against or reads, the exclusion and refusal codes, and the slot defaults.
var Files = []string{
	"LICENSE",
	"NOTICE",
	"schema/context_item.schema.json",
	"schema/producer_batch.schema.json",
	"schema/route_policy.schema.json",
	"contract/reasons.json",
	"contract/slot-defaults.json",
}

// specRepository names the specification repository, used when the checkout
// has no origin remote.
const specRepository = "contextwindowarchitecture/contextwindowarchitecture"

type lock struct {
	Repository string            `json:"repository"`
	SpecCommit string            `json:"spec_commit"`
	Dirty      bool              `json:"dirty"`
	Files      map[string]string `json:"files"`
}

func main() {
	spec := flag.String("spec", filepath.Join("..", "..", "..", "contextwindowarchitecture"), "a checkout of "+specRepository)
	out := flag.String("out", ".", "the directory holding cwa/ and cwa.lock.json")
	flag.Parse()
	if err := run(*spec, *out); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func run(spec, out string) error {
	spec, err := filepath.Abs(spec)
	if err != nil {
		return err
	}
	dest := filepath.Join(out, "cwa")
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	l := lock{Files: map[string]string{}}
	for _, name := range Files {
		body, err := os.ReadFile(filepath.Join(spec, filepath.FromSlash(name)))
		if err != nil {
			return fmt.Errorf("%w; is %s a checkout of %s?", err, spec, specRepository)
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, body, 0o644); err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		l.Files[name] = hex.EncodeToString(sum[:])
	}
	l.Repository = repository(spec)
	if l.SpecCommit, err = git(spec, "rev-parse", "HEAD"); err != nil {
		return err
	}
	status, err := git(spec, append([]string{"status", "--porcelain", "--"}, Files...)...)
	if err != nil {
		return err
	}
	l.Dirty = status != ""
	encoded, err := json.MarshalIndent(ordered(l), "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "cwa.lock.json"), append(encoded, '\n'), 0o644); err != nil {
		return err
	}
	dirty := ""
	if l.Dirty {
		dirty = " (dirty)"
	}
	fmt.Printf("embedded %d files from %s %s%s\n", len(Files), l.Repository, l.SpecCommit[:7], dirty)
	return nil
}

// ordered keeps the lock's file entries in path order when marshalled.
func ordered(l lock) any {
	keys := make([]string, 0, len(l.Files))
	for k := range l.Files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	files := make(map[string]string, len(keys))
	for _, k := range keys {
		files[k] = l.Files[k]
	}
	return struct {
		Repository string            `json:"repository"`
		SpecCommit string            `json:"spec_commit"`
		Dirty      bool              `json:"dirty"`
		Files      map[string]string `json:"files"`
	}{l.Repository, l.SpecCommit, l.Dirty, files}
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	outb, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(outb)), nil
}

var githubRemote = regexp.MustCompile(`^(?:https://github\.com/|git@github\.com:|ssh://git@github\.com/)([\w.-]+)/([\w.-]+?)(?:\.git)?/?$`)

// repository is the checkout's origin remote as owner/name, or specRepository
// when it has none.
func repository(spec string) string {
	url, err := git(spec, "remote", "get-url", "origin")
	if err != nil {
		fmt.Fprintf(os.Stderr, "note: %s has no origin remote, so the lock names %s\n", spec, specRepository)
		return specRepository
	}
	if m := githubRemote.FindStringSubmatch(url); m != nil {
		return m[1] + "/" + m[2]
	}
	return url
}
