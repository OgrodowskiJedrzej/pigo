package main

import (
	"context"
	"fmt"

	"github.com/pigo/llm"
	"github.com/pigo/tools"
)

func main() {
	modelName, err := selectModel("mlx-community/Qwen3-8B-4bit")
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

	client := llm.NewClient(address)

	registered := []struct {
		definition llm.Tool
		handler    llm.ToolHandler
	}{
		{tools.ReadFileDefinition(), tools.ReadFile},
		{tools.BashDefinition(), tools.Bash},
		{tools.EditDefinition(), tools.Edit},
		{tools.WriteFileDefinition(), tools.WriteFile},
	}
	var toolDefinitions []llm.Tool
	handlers := map[string]llm.ToolHandler{}
	for _, tool := range registered {
		toolDefinitions = append(toolDefinitions, tool.definition)
		handlers[tool.definition.Function.Name] = tool.handler
	}

	request := llm.CreateCompletionsRequest(server.Model, toolDefinitions)
	runChat(modelName, func(prompt string, emit func(llm.AgentEvent)) (string, error) {
		request.Messages = append(request.Messages, llm.Message{
			Role:    "user",
			Content: prompt,
		})
		return llm.Run(ctx, &request, client, handlers, emit)
	})
}
