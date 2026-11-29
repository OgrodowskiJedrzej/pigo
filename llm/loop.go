package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

type ToolHandler func(context.Context, json.RawMessage) (string, error)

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

func Run(ctx context.Context, request *Request, client *Client, handlers map[string]ToolHandler, emit func(AgentEvent)) (string, error) {
	for range 16 {
		if err := ctx.Err(); err != nil {
			return "", err
		}

		if emit != nil {
			emit(AgentEvent{Type: "message_start"})
		}
		message, err := client.Send(
			ctx,
			*request,
			func(delta string) {
				if emit != nil {
					emit(AgentEvent{Type: "text_delta", Delta: delta})
				}
			})
		if err != nil {
			return "", err
		}
		request.Messages = append(request.Messages, message)

		if len(message.ToolCalls) == 0 {
			return message.Content, nil
		}

		for _, call := range message.ToolCalls {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			event := AgentEvent{
				Type:       "tool_execution_start",
				ToolCallID: call.ID,
				Name:       call.Function.Name,
				Arguments:  call.Function.Arguments,
			}
			if emit != nil {
				emit(event)
			}
			started := time.Now()
			var output string

			handler, ok := handlers[call.Function.Name]
			if !ok {
				output = "Unknown tool"
				event.IsError = true
			} else {
				result, err := handler(
					ctx,
					json.RawMessage(call.Function.Arguments),
				)
				output = result
				if err != nil {
					if output != "" {
						output += "\n"
					}
					output += "Error: " + err.Error()
					event.IsError = true
				}
			}

			request.Messages = append(request.Messages, Message{
				Role:       "tool",
				Content:    output,
				ToolCallID: call.ID,
			})

			event.Type = "tool_execution_end"
			event.Output = output
			event.Duration = time.Since(started)
			if emit != nil {
				emit(event)
			}
		}
	}
	return "", fmt.Errorf("model request limit reached")
}
