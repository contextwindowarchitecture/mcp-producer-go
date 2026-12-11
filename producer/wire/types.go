package wire

import "encoding/json"

// CallToolResult is the result member of a tools/call response.
type CallToolResult struct {
	// Content is the unstructured result, in order.
	Content []Content `json:"content"`
	// StructuredContent is the structured result, any JSON value, kept as the
	// bytes received so that canonicalization sees exactly what the server sent.
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	// IsError reports that the tool ran and failed. The call is still an
	// observation.
	IsError bool `json:"isError,omitempty"`
	// ResultType is "complete" or "input_required"; servers of earlier
	// revisions leave it out, which counts as complete.
	ResultType string          `json:"resultType,omitempty"`
	Meta       json.RawMessage `json:"_meta,omitempty"`
}

// Complete reports whether the result is a complete result: resultType
// "complete", or absent.
func (r *CallToolResult) Complete() bool {
	return r.ResultType == "" || r.ResultType == "complete"
}

// Content is one content block of a result: text, image, audio, an embedded
// resource or a resource link. Type selects which fields are set.
type Content struct {
	Type string `json:"type"`

	// Text, for type "text".
	Text string `json:"text,omitempty"`

	// Data and MIMEType, base64 payload and media type, for "image" and
	// "audio".
	Data     string `json:"data,omitempty"`
	MIMEType string `json:"mimeType,omitempty"`

	// Resource, for type "resource": the embedded resource's contents.
	Resource *ResourceContents `json:"resource,omitempty"`

	// URI, Name, Title, Description and Size, for type "resource_link".
	URI         string `json:"uri,omitempty"`
	Name        string `json:"name,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Size        *int64 `json:"size,omitempty"`

	Annotations *Annotations    `json:"annotations,omitempty"`
	Meta        json.RawMessage `json:"_meta,omitempty"`
}

// ResourceContents is one entry of a resources/read result's contents, or
// the resource of an embedded-resource block. Exactly one of Text and Blob is
// set.
type ResourceContents struct {
	URI      string `json:"uri"`
	MIMEType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	// Blob is the base64 payload of a binary resource.
	Blob        string          `json:"blob,omitempty"`
	Annotations *Annotations    `json:"annotations,omitempty"`
	Meta        json.RawMessage `json:"_meta,omitempty"`
}

// ReadResourceResult is the result member of a resources/read response.
type ReadResourceResult struct {
	Contents []ResourceContents `json:"contents"`
	// TTLMs says how long the client may treat the read as fresh; 0 or absent
	// means re-read before each use.
	TTLMs *int64 `json:"ttlMs,omitempty"`
	// CacheScope is "public" or "private".
	CacheScope string          `json:"cacheScope,omitempty"`
	Meta       json.RawMessage `json:"_meta,omitempty"`
}

// Annotations are the hints a server attaches to content.
type Annotations struct {
	// Audience lists who the content is for: "user", "assistant" or both.
	Audience []string `json:"audience,omitempty"`
	// Priority is the server's view of importance, 0 to 1.
	Priority *float64 `json:"priority,omitempty"`
	// LastModified is when the resource last changed, RFC 3339.
	LastModified string `json:"lastModified,omitempty"`
}

// UserOnly reports whether the annotations mark content for the user alone.
func (a *Annotations) UserOnly() bool {
	if a == nil || len(a.Audience) == 0 {
		return false
	}
	for _, role := range a.Audience {
		if role != "user" {
			return false
		}
	}
	return true
}

// Tool is one entry of a tools/list result.
type Tool struct {
	Name         string           `json:"name"`
	Title        string           `json:"title,omitempty"`
	Description  string           `json:"description,omitempty"`
	InputSchema  json.RawMessage  `json:"inputSchema"`
	OutputSchema json.RawMessage  `json:"outputSchema,omitempty"`
	Annotations  *ToolAnnotations `json:"annotations,omitempty"`
	Meta         json.RawMessage  `json:"_meta,omitempty"`
}

// ToolAnnotations are a server's hints about a tool's behaviour. MCP says a
// client must treat them as untrusted unless the server is trusted.
type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    *bool  `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool  `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool  `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool  `json:"openWorldHint,omitempty"`
}

// Error is the error member of a JSON-RPC response. A call that ends in one
// observed nothing.
type Error struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// GetPromptResult is the result member of a prompts/get response.
type GetPromptResult struct {
	Description string          `json:"description,omitempty"`
	Messages    []PromptMessage `json:"messages"`
	Meta        json.RawMessage `json:"_meta,omitempty"`
}

// PromptMessage is one message of a prompt: a role and one content block,
// or an array of blocks.
type PromptMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

// Blocks returns the message's content as a list, whether the server sent
// one block or an array.
func (m PromptMessage) Blocks() ([]Content, error) {
	raw := trimLeft(m.Content)
	if len(raw) == 0 || raw[0] != '[' {
		var one Content
		if err := json.Unmarshal(m.Content, &one); err != nil {
			return nil, err
		}
		return []Content{one}, nil
	}
	var many []Content
	err := json.Unmarshal(m.Content, &many)
	return many, err
}

func trimLeft(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\n' || b[0] == '\t' || b[0] == '\r') {
		b = b[1:]
	}
	return b
}
