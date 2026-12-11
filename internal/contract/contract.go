// Package contract holds the part of the published Context Window
// Architecture contract that a producer needs, embedded from a pinned commit
// of the specification repository: the item, batch and route-policy schemas,
// the exclusion and refusal codes, and the slot defaults. The lock names the
// commit and each file's SHA-256; TestLock holds the embedded files to it.
//
// To move to a newer specification commit, with a checkout of the
// specification repository beside this one:
//
//	go generate ./internal/contract
package contract

import (
	"embed"
	"encoding/json"
	"io/fs"
)

//go:generate go run ./gen

//go:embed cwa cwa.lock.json
var files embed.FS

// Lock records where the embedded files came from.
type Lock struct {
	Repository string            `json:"repository"`
	SpecCommit string            `json:"spec_commit"`
	Dirty      bool              `json:"dirty"`
	Files      map[string]string `json:"files"`
}

// ReadLock returns the lock the embedded files were generated with.
func ReadLock() (Lock, error) {
	var l Lock
	body, err := files.ReadFile("cwa.lock.json")
	if err != nil {
		return l, err
	}
	err = json.Unmarshal(body, &l)
	return l, err
}

// File returns one embedded file by its path in the specification repository,
// such as "schema/producer_batch.schema.json".
func File(name string) ([]byte, error) {
	return files.ReadFile("cwa/" + name)
}

// Schema returns one of the embedded JSON Schemas by its short name:
// "context_item", "producer_batch" or "route_policy".
func Schema(name string) ([]byte, error) {
	return File("schema/" + name + ".schema.json")
}

// Reasons returns contract/reasons.json: the exclusion and refusal codes.
func Reasons() []byte { return must("contract/reasons.json") }

// SlotDefaults returns contract/slot-defaults.json.
func SlotDefaults() []byte { return must("contract/slot-defaults.json") }

// FS exposes the embedded files, rooted at the specification repository's
// layout, for tests.
func FS() (fs.FS, error) { return fs.Sub(files, "cwa") }

func must(name string) []byte {
	body, err := File(name)
	if err != nil {
		panic("contract: " + name + " is not embedded: " + err.Error())
	}
	return body
}
