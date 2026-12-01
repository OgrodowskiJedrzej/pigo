package llm

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"time"
)

type ToolHandler func(context.Context, jsontext.Value) (string, error)

type AgentEvent struct {
	Type       string
	Delta      string
	ToolCallID string
	Name       string
	Arguments  string
	Output     string
	IsError    bool
	Duration   time.Duration
}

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

func Run(ctx context.Context, request *Request, client *Client, handlers map[string]ToolHandler, maxTurns int, emit func(AgentEvent)) (string, error) {
	if emit == nil {
		emit = func(AgentEvent) {}
	}
	for range maxTurns {
		if err := ctx.Err(); err != nil {
			return "", err
		}

		emit(AgentEvent{Type: "message_start"})
		response, err := client.Send(
			ctx,
			*request,
			func(delta string) { emit(AgentEvent{Type: "text_delta", Delta: delta}) },
		)
		if err != nil {
			return "", err
		}
		message := response.Message

		// invalid JSON can break the next request
		calls := slices.Clone(message.ToolCalls)
		for i, call := range message.ToolCalls {
			if !validArguments(call.Function.Arguments) {
				message.ToolCalls[i].Function.Arguments = "{}"
			}
		}
		request.Messages = append(request.Messages, message)

		if response.FinishReason == "length" {
			note := "\n\n[response truncated: max_tokens]"
			emit(AgentEvent{Type: "text_delta", Delta: note})
			return message.Content + note, nil
		}
		if len(calls) == 0 {
			return message.Content, nil
		}

		for _, call := range calls {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			event := AgentEvent{
				Type:       "tool_execution_start",
				ToolCallID: call.ID,
				Name:       call.Function.Name,
				Arguments:  call.Function.Arguments,
			}
			emit(event)
			started := time.Now()

			output, isError := callTool(ctx, handlers, call)

			request.Messages = append(request.Messages, Message{
				Role:       "tool",
				Content:    output,
				ToolCallID: call.ID,
			})

			event.Type = "tool_execution_end"
			event.Output = output
			event.IsError = isError
			event.Duration = time.Since(started)
			emit(event)
		}
	}
	return "", fmt.Errorf("model request limit reached")
}
