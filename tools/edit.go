package tools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/OgrodowskiJedrzej/pigo/llm"
)

func EditDefinition() llm.Tool {
	return llm.Tool{
		Type: "function",
		Function: llm.Function{
			Name:        "edit",
			Description: "Edit an existing text file using exact replacements. Each oldText must match exactly once in the original file, including whitespace. Replacements must not overlap. All replacements are validated before writing.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Absolute path or path relative to the working directory.",
					},
					"edits": map[string]any{
						"type":     "array",
						"minItems": 1,
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"oldText": map[string]any{
									"type":        "string",
									"minLength":   1,
									"description": "Exact, unique text from the original file.",
								},
								"newText": map[string]any{
									"type":        "string",
									"description": "Replacement text. Use an empty string to delete oldText.",
								},
							},
							"required":             []string{"oldText", "newText"},
							"additionalProperties": false,
						},
					},
				},
				"required":             []string{"path", "edits"},
				"additionalProperties": false,
			},
		},
	}
}

func Edit(ctx context.Context, arguments jsontext.Value) (string, error) {
	var args struct {
		Path  string `json:"path"`
		Edits []struct {
			OldText string  `json:"oldText"`
			NewText *string `json:"newText"`
		} `json:"edits"`
	}
	if err := json.Unmarshal(arguments, &args, json.MatchCaseInsensitiveNames(true)); err != nil {
		return "", err
	}
	if len(args.Edits) == 0 {
		return "", fmt.Errorf("edits must contain at least one replacement")
	}
	content, err := os.ReadFile(args.Path)
	if err != nil {
		return "", err
	}
	original := string(content)
	type replacement struct {
		start int
		end   int
		text  string
	}
	var replacements []replacement
	for i, edit := range args.Edits {
		if edit.OldText == "" {
			return "", fmt.Errorf("edit %d: oldText must not be empty", i+1)
		}
		if edit.NewText == nil {
			return "", fmt.Errorf("edit %d: newText is required", i+1)
		}
		start := strings.Index(original, edit.OldText)
		if start < 0 {
			return "", fmt.Errorf("edit %d: oldText was not found", i+1)
		}
		if start != strings.LastIndex(original, edit.OldText) {
			return "", fmt.Errorf("edit %d: oldText matches more than once; include more surrounding text", i+1)
		}
		replacements = append(replacements, replacement{
			start: start,
			end:   start + len(edit.OldText),
			text:  *edit.NewText,
		})
	}
	sort.Slice(replacements, func(i, j int) bool {
		return replacements[i].start < replacements[j].start
	})
	var result strings.Builder
	cursor := 0
	for _, replacement := range replacements {
		if replacement.start < cursor {
			return "", fmt.Errorf("edits overlap; merge overlapping replacements into one edit")
		}
		result.WriteString(original[cursor:replacement.start])
		result.WriteString(replacement.text)
		cursor = replacement.end
	}
	result.WriteString(original[cursor:])
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.WriteFile(args.Path, []byte(result.String()), 0644); err != nil {
		return "", err
	}
	return fmt.Sprintf("Replaced %d block(s) in %s.", len(replacements), args.Path), nil
}
