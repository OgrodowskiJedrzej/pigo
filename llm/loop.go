package llm

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"
)

type ToolHandler func(context.Context, jsontext.Value) (string, error)

type AgentEvent struct {
	Type       EventType
	Delta      string
	ToolCallID string
	Name       string
	Arguments  string
	Output     string
	IsError    bool
	Duration   time.Duration
}

type EventType string

const (
	MessageStart       EventType = "message_start"
	TextDelta          EventType = "text_delta"
	ToolExecutionStart EventType = "tool_execution_start"
	ToolExecutionEnd   EventType = "tool_execution_end"
	CompactionStart    EventType = "compaction_start"
	CompactionEnd      EventType = "compaction_end"
)

func validArguments(arguments string) bool {
	var object map[string]jsontext.Value
	return json.Unmarshal([]byte(arguments), &object, json.MatchCaseInsensitiveNames(true)) == nil && object != nil
}

func callTool(ctx context.Context, handlers map[string]ToolHandler, call ToolCall) (string, bool) {
	if !validArguments(call.Function.Arguments) {
		return "Error: invalid JSON arguments: " + call.Function.Arguments, true
	}
	handler, ok := handlers[call.Function.Name]
	if !ok {
		return "Unknown tool", true
	}
	output, err := handler(ctx, jsontext.Value(call.Function.Arguments))
	if err != nil {
		if output != "" {
			output += "\n"
		}
		return output + "Error: " + err.Error(), true
	}
	return output, false
}

type Agent struct {
	Client               *Client
	Tools                map[string]ToolHandler
	Models               map[string]map[string]any
	MaxTurns             int
	Request              Request // Messages[0] is the system prompt
	Session              *Session
	Confirm              func(ctx context.Context, call ToolCall) bool
	ContextWindow        int
	Skills               []Skill
	AutoCompactThreshold float64
	tokens               atomic.Int64 // context usage reported with the last response, 0 is unknown
}

func (a *Agent) needsCompaction() bool {
	return a.AutoCompactThreshold > 0 && a.ContextWindow > 0 && float64(a.Tokens()) > a.AutoCompactThreshold*float64(a.ContextWindow)
}

func (a *Agent) Prompt(ctx context.Context, text string, emit func(AgentEvent)) error {
	for _, m := range missingToolResults(a.Session.Messages()) {
		a.Session.Append(m)
	}
	a.Session.Append(Message{Role: "user", Content: text})

	if a.needsCompaction() {
		emit(AgentEvent{Type: CompactionStart})
		end := AgentEvent{Type: CompactionEnd}
		if err := a.Compact(ctx, ""); err != nil {
			end.IsError, end.Output = true, err.Error()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		emit(end)
	}

	return errors.Join(a.run(ctx, emit), a.Session.err)
}

func (a *Agent) run(ctx context.Context, emit func(AgentEvent)) error {
	for range a.MaxTurns {
		calls, err := a.reply(ctx, emit)
		if err != nil || len(calls) == 0 {
			return err
		}
		a.runTools(ctx, calls, emit)
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return errors.New("model request limit reached")
}

// reply sends one request and records the assistant message.
// It returns no calls when the model made none or was truncated.
func (a *Agent) reply(ctx context.Context, emit func(AgentEvent)) (calls []ToolCall, err error) {
	request := a.Request
	request.Messages = append([]Message{a.Request.Messages[0]}, a.Session.Messages()...)

	emit(AgentEvent{Type: MessageStart})
	response, err := a.Client.Send(
		ctx,
		request,
		func(delta string) { emit(AgentEvent{Type: TextDelta, Delta: delta}) },
	)
	if err != nil {
		if ctx.Err() != nil {
			a.Session.Append(Message{Role: "assistant", Content: "[interrupted]"})
		}
		return nil, err
	}
	a.tokens.Store(int64(response.Usage))
	message := response.Message

	// invalid JSON can break the next request
	calls = slices.Clone(message.ToolCalls)
	for i, call := range message.ToolCalls {
		if !validArguments(call.Function.Arguments) {
			message.ToolCalls[i].Function.Arguments = "{}"
		}
	}
	a.Session.Append(message)
	if response.FinishReason == "length" {
		emit(AgentEvent{Type: TextDelta, Delta: "\n\n[response truncated: max_tokens]"})
		return nil, nil
	}
	return calls, nil
}

func (a *Agent) runTools(ctx context.Context, calls []ToolCall, emit func(AgentEvent)) {
	for _, call := range calls {
		if ctx.Err() != nil {
			return
		}
		event := AgentEvent{
			Type:       ToolExecutionStart,
			ToolCallID: call.ID,
			Name:       call.Function.Name,
			Arguments:  call.Function.Arguments,
		}
		emit(event)
		started := time.Now()

		var output string
		var isError bool
		if a.Confirm != nil && !a.Confirm(ctx, call) {
			if ctx.Err() != nil {
				return
			}
			output, isError = "Error: the user declined this tool call.", true
		} else {
			output, isError = callTool(ctx, a.Tools, call)
		}
		a.Session.Append(Message{Role: "tool", Content: output, ToolCallID: call.ID})

		event.Type = ToolExecutionEnd
		event.Output = output
		event.IsError = isError
		event.Duration = time.Since(started)
		emit(event)
	}
}

func (a *Agent) SetModel(id string) error {
	params, ok := a.Models[id]
	if !ok {
		return fmt.Errorf("unknown model %q", id)
	}
	a.Request.Model = id
	a.Request.Params = params
	a.Session.ChangeModel(id)
	return nil
}

func (a *Agent) Model() string {
	return a.Request.Model
}

func (a *Agent) ModelIDs() []string {
	return slices.Sorted(maps.Keys(a.Models))
}

func (a *Agent) Messages() []Message {
	return a.Session.Messages()
}

func (a *Agent) History() []Message {
	return a.Session.History()
}

func (a *Agent) Sessions() ([]SessionInfo, error) {
	return ListSessions(a.Session.dir())
}

func (a *Agent) SwitchSession(id string) error {
	if id == "" || filepath.Base(id) != id {
		return fmt.Errorf("session %q not found", id)
	}
	s, err := LoadSession(filepath.Join(a.Session.dir(), id+".jsonl"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("session %q not found", id)
		}
		return err
	}
	a.Session.Close()
	a.Session = s
	a.tokens.Store(0)
	if params, ok := a.Models[s.Model()]; ok {
		a.Request.Model = s.Model()
		a.Request.Params = params
	} else {
		s.ChangeModel(a.Request.Model)
	}
	return nil
}

func (a *Agent) NewSession() {
	a.Session.Close()
	a.Session = NewSession(a.Session.dir(), a.Session.cwd, a.Request.Model)
	a.tokens.Store(0)
}

func (a *Agent) Close() error {
	return a.Session.Close()
}

func (a *Agent) Tokens() int {
	return int(a.tokens.Load())
}

// missingToolResults returns synthetic results for tool calls of the last
// assistant message that have no tool message after it.
// Tool results are appended in call order, so answered calls form a prefix.
func missingToolResults(messages []Message) []Message {
	answered := 0
	for answered < len(messages) && messages[len(messages)-1-answered].Role == "tool" {
		answered++
	}
	last := len(messages) - 1 - answered
	if last < 0 || messages[last].Role != "assistant" {
		return nil
	}
	calls := messages[last].ToolCalls
	if answered > len(calls) {
		return nil
	}
	var missing []Message
	for _, call := range calls[answered:] {
		missing = append(missing, Message{Role: "tool", ToolCallID: call.ID, Content: "[interrupted]"})
	}
	return missing
}
