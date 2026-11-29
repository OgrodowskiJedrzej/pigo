package llm

import (
	"context"
	"encoding/json"
	"fmt"
)

func Run(ctx context.Context, request *Request, client *Client, handlers map[string]ToolHandler) (string, error) {
	for range 16 {
		if err := ctx.Err(); err != nil {
			return "", err
		}

		message, err := client.Send(*request)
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
			var output string

			handler, ok := handlers[call.Function.Name]
			if !ok {
				output = "Unknown tool"
			} else {
				result, err := handler(
					ctx,
					json.RawMessage(call.Function.Arguments),
				)
				if err != nil {
					output = "Error: " + err.Error()
				} else {
					output = result
				}
			}

			request.Messages = append(request.Messages, Message{
				Role:       "tool",
				Content:    output,
				ToolCallID: call.ID,
			})

		}
	}
	return "", fmt.Errorf("model request limit reached")
}
