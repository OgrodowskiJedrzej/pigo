package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"time"
)

type Request struct {
	Model       string    `json:"model"` // here maybe list of literals?
	Messages    []Message `json:"messages"`
	Tools       []Tool    `json:"tools,omitempty"`
	Stream      bool      `json:"stream"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
	Temperature float64   `json:"temperature,omitempty"`
	TopP        float64   `json:"top_p,omitempty"`
	TopK        int       `json:"top_k,omitempty"`
}

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type Options struct {
	// place for chat api options
}

type Client struct {
	http    *http.Client
	address string
}

type Server struct {
	Model string
	Port  int

	cmd *exec.Cmd
}

type Tool struct {
	Type     string   `json:"type"`
	Function Function `json:"function"`
}

type Function struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type ToolHandler func(context.Context, json.RawMessage) (string, error)

type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type ToolEvent struct {
	Type       string
	ToolCallID string
	Name       string
	Arguments  string
	Output     string
	IsError    bool
	Duration   time.Duration
}
