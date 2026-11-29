package tools

import (
	"context"
	"encoding/json"
	"os"

	"github.com/pigo/llm"
)

func ReadFileDefinition() llm.Tool {
	return llm.Tool{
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
	}
}

func ReadFile(ctx context.Context, arguments json.RawMessage) (string, error) {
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
}
