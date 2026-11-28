package main

import (
	"context"
	"fmt"

	"github.com/pigo/llm"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	server := llm.Server{
		Model: "mlx-community/Qwen3-1.7B-4bit",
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
	runChat(func(prompt string) (string, error) {
		request := llm.CreateCompletionsRequest(server.Model, prompt)
		return client.Send(request)
	})
}
