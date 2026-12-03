package tools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"

	"github.com/OgrodowskiJedrzej/pigo/llm"
)

func WriteFileDefinition() llm.Tool {
	return llm.Tool{
		Type: "function",
		Function: llm.Function{
			Name:        "write_file",
			Description: "Create or overwriting a text file at an absolute path or a path relative to the working directory.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type": "string",
					},
					"content": map[string]any{
						"type": "string",
					},
				},
				"required":             []string{"path", "content"},
				"additionalProperties": false,
			},
		},
	}
}

func WriteFile(ctx context.Context, arguments jsontext.Value) (string, error) {
	var args struct {
		Path    string  `json:"path"`
		Content *string `json:"content"`
	}
	if err := json.Unmarshal(arguments, &args, json.MatchCaseInsensitiveNames(true)); err != nil {
		return "", err
	}

	if args.Content == nil {
		return "", fmt.Errorf("content is required and must be a string")
	}

	if err := os.WriteFile(args.Path, []byte(*args.Content), 0644); err != nil {
		return "", err
	}
	return "File written.", nil
}
