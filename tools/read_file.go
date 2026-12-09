package tools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"strings"

	"github.com/OgrodowskiJedrzej/pigo/llm"
)

const readFileByteLimit = 12 * 1024

func ReadFileDefinition() llm.Tool {
	return llm.Tool{
		Type: "function",
		Function: llm.Function{
			Name:        "read_file",
			Description: "Read a text file at an absolute path or a path relative to the working directory. Returns at most limit lines (default 400) and up to 12 KiB; use offset to continue reading.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type": "string",
					},
					"offset": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "1-based line number to start reading from. Default 1.",
					},
					"limit": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"maximum":     2000,
						"description": "Maximum number of lines to return. Default 400.",
					},
				},
				"required":             []string{"path"},
				"additionalProperties": false,
			},
		},
	}
}

func ReadFile(ctx context.Context, arguments jsontext.Value) (string, error) {
	args := struct {
		Path   string `json:"path"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}{Offset: 1, Limit: 400}
	if err := json.Unmarshal(arguments, &args, json.MatchCaseInsensitiveNames(true)); err != nil {
		return "", err
	}
	if args.Offset < 1 {
		return "", fmt.Errorf("offset must be at least 1, got %d", args.Offset)
	}
	if args.Limit < 1 || args.Limit > 2000 {
		return "", fmt.Errorf("limit must be between 1 and 2000, got %d", args.Limit)
	}
	content, err := os.ReadFile(args.Path)
	if err != nil {
		return "", err
	}

	text := string(content)
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	start := args.Offset - 1
	if start > 0 && start >= len(lines) {
		return "", fmt.Errorf("offset %d is beyond end of file (%d lines)", args.Offset, len(lines))
	}

	var b strings.Builder
	end := start
	truncated := false
	for end < len(lines) && end-start < args.Limit {
		line := lines[end]
		if b.Len()+len(line) > readFileByteLimit {
			if end > start {
				break
			}
			line = strings.ToValidUTF8(line[:readFileByteLimit], "�")
			truncated = true
		}
		b.WriteString(line)
		end++
	}
	if start == 0 && end == len(lines) && !truncated {
		return text, nil
	}

	result := b.String()
	if !strings.HasSuffix(result, "\n") {
		result += "\n"
	}
	footer := fmt.Sprintf("[lines %d-%d of %d", start+1, end, len(lines))
	if truncated {
		footer += "; line truncated at 12 KiB"
	}
	if end < len(lines) {
		footer += "; use offset to read more"
	}
	return result + footer + "]", nil
}
