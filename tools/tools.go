package tools

import (
	"github.com/OgrodowskiJedrzej/pigo/llm"
)

func All() ([]llm.Tool, map[string]llm.ToolHandler) {
	registered := []struct {
		definition llm.Tool
		handler    llm.ToolHandler
	}{
		{ReadFileDefinition(), ReadFile},
		{BashDefinition(), Bash},
		{EditDefinition(), Edit},
		{WriteFileDefinition(), WriteFile},
	}
	var toolDefinitions []llm.Tool
	handlers := map[string]llm.ToolHandler{}
	for _, tool := range registered {
		toolDefinitions = append(toolDefinitions, tool.definition)
		handlers[tool.definition.Function.Name] = tool.handler
	}
	return toolDefinitions, handlers
}
