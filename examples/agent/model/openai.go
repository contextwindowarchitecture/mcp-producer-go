package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

// OpenAI calls a chat-completions endpoint, the shape vLLM and the model
// servers of OpenShift AI expose. It uses net/http only. The bearer token
// comes from the environment variable TokenEnv names, when set.
type OpenAI struct {
	// BaseURL is the API root, for example http://localhost:8000/v1.
	BaseURL string
	// TokenEnv names the environment variable holding the bearer token.
	// Empty sends no Authorization header.
	TokenEnv string
	// HTTP is the client; http.DefaultClient when nil.
	HTTP *http.Client
}

// Name is "openai".
func (o *OpenAI) Name() string { return "openai" }

type chatRequest struct {
	Model           string        `json:"model"`
	Messages        []chatMessage `json:"messages"`
	Tools           []chatTool    `json:"tools,omitempty"`
	MaxTokens       int           `json:"max_completion_tokens,omitempty"`
	ReasoningEffort string        `json:"reasoning_effort,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatTool struct {
	Type     string       `json:"type"`
	Function chatFunction `json:"function"`
}

type chatFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Call sends one chat completion: every system entry as a system message in
// order, the user message last, the tools as functions.
func (o *OpenAI) Call(ctx context.Context, req Request) (Response, error) {
	body := chatRequest{Model: req.Model, MaxTokens: req.MaxTokens, ReasoningEffort: req.Effort}
	for _, s := range req.System {
		body.Messages = append(body.Messages, chatMessage{Role: "system", Content: s})
	}
	body.Messages = append(body.Messages, chatMessage{Role: "user", Content: req.User})
	for _, t := range req.Tools {
		params := t.InputSchema
		if len(params) == 0 {
			params = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		body.Tools = append(body.Tools, chatTool{Type: "function", Function: chatFunction{Name: t.Name, Description: t.Description, Parameters: params}})
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Response{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(o.BaseURL, "/")+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return Response{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if o.TokenEnv != "" {
		if token := os.Getenv(o.TokenEnv); token != "" {
			httpReq.Header.Set("Authorization", "Bearer "+token)
		}
	}
	client := o.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, err
	}
	var parsed chatResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return Response{}, fmt.Errorf("chat/completions: %s: %w", resp.Status, err)
	}
	if resp.StatusCode/100 != 2 {
		msg := resp.Status
		if parsed.Error != nil {
			msg = parsed.Error.Message
		}
		return Response{}, fmt.Errorf("chat/completions: %s", msg)
	}
	if len(parsed.Choices) == 0 {
		return Response{}, fmt.Errorf("chat/completions: no choices")
	}
	choice := parsed.Choices[0]
	out := Response{
		Text:       choice.Message.Content,
		StopReason: choice.FinishReason,
		Usage:      Usage{Input: parsed.Usage.PromptTokens, Output: parsed.Usage.CompletionTokens},
		Raw:        data,
	}
	for _, tc := range choice.Message.ToolCalls {
		args := json.RawMessage(tc.Function.Arguments)
		if !json.Valid(args) {
			return Response{}, fmt.Errorf("tool call %s: arguments are not JSON", tc.ID)
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{ID: tc.ID, Name: tc.Function.Name, Input: args})
	}
	return out, nil
}
