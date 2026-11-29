package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/pigo/llm"
)

func main() {
	modelName, err := selectModel("mlx-community/Qwen3-1.7B-4bit")
	if err != nil {
		panic(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	server := llm.Server{
		Model: modelName,
		Port:  8080,
	}
	if err := server.Start(ctx); err != nil {
		panic(err)
	}

	address := fmt.Sprintf(
		"http://127.0.0.1:%d/v1/chat/completions",
		server.Port,
	)

	client := llm.NewClient(
		server.Model,
		address,
	)

	tools := []llm.Tool{
		{
			Type: "function",
			Function: llm.Function{
				Name:        "read_file",
				Description: "Read a text file at an absolute path or a path relative to the working directory.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path": map[string]any{
							"type": "string",
						},
					},
					"required":             []string{"path"},
					"additionalProperties": false,
				},
			},
		},
	}

	handlers := map[string]llm.ToolHandler{
		"read_file": func(ctx context.Context, arguments json.RawMessage) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			var args struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal(arguments, &args); err != nil {
				return "", err
			}
			content, err := os.ReadFile(args.Path)
			if err != nil {
				return "", err
			}
			return string(content), nil
		},
	}

	runChat(modelName, func(prompt string, emit func(llm.ToolEvent)) (string, error) {
		request := llm.CreateCompletionsRequest(server.Model, prompt, tools)
		return llm.Run(ctx, &request, client, handlers, emit)
	})
}
