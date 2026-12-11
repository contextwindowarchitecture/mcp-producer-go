package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestLock holds the embedded files to cwa.lock.json: every locked file is
// present with the recorded SHA-256, and nothing else is embedded.
func TestLock(t *testing.T) {
	l, err := ReadLock()
	if err != nil {
		t.Fatal(err)
	}
	sub, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	err = fs.WalkDir(sub, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		want, ok := l.Files[path]
		if !ok {
			t.Errorf("unlocked file %s", path)
			return nil
		}
		body, err := fs.ReadFile(sub, path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != want {
			t.Errorf("hash mismatch: %s", path)
		}
		seen[path] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range l.Files {
		if !seen[name] {
			t.Errorf("locked file missing: %s", name)
		}
	}
}

// TestLockSource holds the lock to a named source: the repository as
// owner/name and a full commit.
func TestLockSource(t *testing.T) {
	l, err := ReadLock()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`).MatchString(l.Repository) {
		t.Errorf("repository %q is not owner/name", l.Repository)
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(l.SpecCommit) {
		t.Errorf("spec_commit %q is not a full commit", l.SpecCommit)
	}
	if l.Dirty {
		t.Error("the contract was embedded from a dirty checkout")
	}
}

// TestFiles holds the embedded set to what a producer needs and checks each
// JSON file parses.
func TestFiles(t *testing.T) {
	for _, name := range []string{
		"LICENSE", "NOTICE",
		"schema/context_item.schema.json", "schema/producer_batch.schema.json", "schema/route_policy.schema.json",
		"contract/reasons.json", "contract/slot-defaults.json",
	} {
		body, err := File(name)
		if err != nil {
			t.Errorf("not embedded: %s", name)
			continue
		}
		if strings.HasSuffix(name, ".json") && !json.Valid(body) {
			t.Errorf("not JSON: %s", name)
		}
	}
	for _, name := range []string{"context_item", "producer_batch", "route_policy"} {
		if _, err := Schema(name); err != nil {
			t.Errorf("Schema(%q): %v", name, err)
		}
	}
	if !json.Valid(Reasons()) || !json.Valid(SlotDefaults()) {
		t.Error("Reasons or SlotDefaults is not JSON")
	}
}

// TestLicense holds the repository's LICENSE to the embedded one, byte for
// byte, and NOTICE to the Apache License.
func TestLicense(t *testing.T) {
	want, err := File("LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join("..", "..", "LICENSE"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("LICENSE differs from the embedded contract")
	}
	notice, err := os.ReadFile(filepath.Join("..", "..", "NOTICE"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(notice), "Apache License, Version 2.0") {
		t.Error("NOTICE does not name the Apache License, Version 2.0")
	}
}
