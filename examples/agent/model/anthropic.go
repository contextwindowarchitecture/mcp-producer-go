package model

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// Anthropic calls the Anthropic API through the Go SDK. anthropic.NewClient
// with no options reads the credentials the operator set up in the shell:
// the profile from `ant auth login`, or ANTHROPIC_API_KEY. The agent takes
// no key from a flag or a file.
type Anthropic struct {
	client anthropic.Client
}

// NewAnthropic returns the client.
func NewAnthropic() *Anthropic { return &Anthropic{client: anthropic.NewClient()} }

// Name is "anthropic".
func (a *Anthropic) Name() string { return "anthropic" }

// Call sends one Messages request on the beta endpoint. Thinking is left to
// the model. Server-side fallbacks are on, so a request a safety classifier
// declines is re-served by the fallback model in the same call. The last
// system entry carries the cache breakpoint: tools and system come before
// it in the prefix and the user message, which changes every call, after.
func (a *Anthropic) Call(ctx context.Context, req Request) (Response, error) {
	params, err := buildParams(req)
	if err != nil {
		return Response{}, err
	}
	msg, err := a.client.Beta.Messages.New(ctx, params)
	if err != nil {
		return Response{}, err
	}
	out := Response{
		StopReason: string(msg.StopReason),
		Usage: Usage{
			Input:      int(msg.Usage.InputTokens),
			Output:     int(msg.Usage.OutputTokens),
			CacheRead:  int(msg.Usage.CacheReadInputTokens),
			CacheWrite: int(msg.Usage.CacheCreationInputTokens),
		},
		Raw: json.RawMessage(msg.RawJSON()),
	}
	for _, block := range msg.Content {
		switch b := block.AsAny().(type) {
		case anthropic.BetaTextBlock:
			out.Text += b.Text
		case anthropic.BetaToolUseBlock:
			input, err := json.Marshal(b.Input)
			if err != nil {
				return Response{}, err
			}
			out.ToolCalls = append(out.ToolCalls, ToolCall{ID: b.ID, Name: b.Name, Input: input})
		}
	}
	return out, nil
}

// buildParams is the request as the SDK sends it. The cache breakpoint is
// the SDK's constructor, not a zero-value struct: the field is omitzero,
// and a zero value is dropped from the body without a word.
func buildParams(req Request) (anthropic.BetaMessageNewParams, error) {
	params := anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(req.Model),
		MaxTokens: int64(req.MaxTokens),
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(req.User))},
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}
	if req.Effort != "" {
		params.OutputConfig = anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffort(req.Effort)}
	}
	for i, text := range req.System {
		block := anthropic.BetaTextBlockParam{Text: text}
		if i == len(req.System)-1 {
			block.CacheControl = anthropic.NewBetaCacheControlEphemeralParam()
		}
		params.System = append(params.System, block)
	}
	for _, tool := range req.Tools {
		schema, err := inputSchema(tool.InputSchema)
		if err != nil {
			return anthropic.BetaMessageNewParams{}, fmt.Errorf("tool %s: %w", tool.Name, err)
		}
		t := anthropic.BetaToolParam{Name: tool.Name, InputSchema: schema}
		if tool.Description != "" {
			t.Description = anthropic.String(tool.Description)
		}
		params.Tools = append(params.Tools, anthropic.BetaToolUnionParam{OfTool: &t})
	}
	return params, nil
}

// inputSchema turns a JSON Schema object into the SDK's parameter: the
// properties and required list in their fields, every other keyword in
// ExtraFields so the schema reaches the API as the server published it.
func inputSchema(raw json.RawMessage) (anthropic.BetaToolInputSchemaParam, error) {
	var schema map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &schema); err != nil {
			return anthropic.BetaToolInputSchemaParam{}, err
		}
	}
	out := anthropic.BetaToolInputSchemaParam{ExtraFields: map[string]any{}}
	for k, v := range schema {
		switch k {
		case "type":
		case "properties":
			out.Properties = v
		case "required":
			list, _ := v.([]any)
			for _, r := range list {
				if s, ok := r.(string); ok {
					out.Required = append(out.Required, s)
				}
			}
		default:
			out.ExtraFields[k] = v
		}
	}
	if out.Properties == nil {
		out.Properties = map[string]any{}
	}
	return out, nil
}
