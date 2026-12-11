// Package canon serializes JSON canonically (RFC 8785, the JSON
// Canonicalization Scheme) and hashes it, so that a body, a source key or a
// tool definition has one byte form in every implementation. It wraps
// github.com/ucarion/jcs, the dependency assembler-go uses for the same job.
//
// Numbers are read as IEEE 754 doubles, as RFC 8785 and the CWA contract
// require (R-2); an integer beyond 2^53 loses precision.
package canon

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/ucarion/jcs"
)

// JSON returns the canonical form of raw, which must be a JSON value.
func JSON(raw []byte) ([]byte, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("canon: %w", err)
	}
	return Value(v)
}

// Value returns the canonical form of v, which must be a value
// encoding/json unmarshals into an interface: bool, float64, string,
// []any, map[string]any or nil.
func Value(v any) ([]byte, error) {
	out, err := jcs.Append(nil, v)
	if err != nil {
		return nil, fmt.Errorf("canon: %w", err)
	}
	return out, nil
}

// Marshal encodes v with encoding/json, then canonicalizes the result, so a
// struct's field order and indentation never reach the output.
func Marshal(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("canon: %w", err)
	}
	return JSON(raw)
}

// SHA256 returns the lowercase hex SHA-256 of b.
func SHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Version returns "sha256:" and the SHA-256 of b, the form a source_version
// takes when the result names no version of its own.
func Version(b []byte) string {
	return "sha256:" + SHA256(b)
}
