// Package model is the seam between the agent and a model provider. The
// agent builds one Request per model call from the assembler's payload and
// the grant; an implementation sends it and returns what the model said and
// which tools it asked for. Nothing here knows about CWA; nothing in the
// agent knows about a provider.
package model

import (
	"context"
	"encoding/json"

	"github.com/contextwindowarchitecture/mcp-producer-go/canon"
)

// Tool is one admitted tool definition, sent natively. The three fields are
// the ones a capability proposal's body holds (capability.Propose).
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// Request is one model call. System holds the payload's system entries in
// order; User is the payload's one user message; Tools are the admitted
// definitions. Model, Effort and MaxTokens are the provider settings, part
// of the request so a replay notices when they change.
type Request struct {
	Model     string   `json:"model"`
	Effort    string   `json:"effort,omitempty"`
	MaxTokens int      `json:"max_tokens"`
	System    []string `json:"system"`
	Tools     []Tool   `json:"tools"`
	User      string   `json:"user"`
}

// ToolCall is one tool the model asked for.
type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// Usage is what the provider reported for the call. CacheRead and
// CacheWrite are zero for a provider that reports neither.
type Usage struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cache_read"`
	CacheWrite int `json:"cache_write"`
}

// Response is what came back. StopReason is the provider's word for why
// the model stopped: end_turn, tool_use, max_tokens, refusal, or the
// OpenAI-compatible stop, tool_calls, length. Raw is the provider's response
// body, kept for the record.
type Response struct {
	Text       string          `json:"text"`
	ToolCalls  []ToolCall      `json:"tool_calls"`
	StopReason string          `json:"stop_reason"`
	Usage      Usage           `json:"usage"`
	Raw        json.RawMessage `json:"raw,omitempty"`
}

// WantsTools reports whether the model asked for at least one tool.
func (r Response) WantsTools() bool { return len(r.ToolCalls) > 0 }

// Model is a provider.
type Model interface {
	// Name is the implementation's name, used in paths and reports.
	Name() string
	// Call sends one request.
	Call(ctx context.Context, req Request) (Response, error)
}

// Key is the SHA-256 of the request's canonical JSON. A recording is looked
// up by it, so any change to what the model would read misses the recording.
func Key(req Request) (string, error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	c, err := canon.JSON(raw)
	if err != nil {
		return "", err
	}
	return canon.SHA256(c), nil
}
