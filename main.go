package main

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/OgrodowskiJedrzej/pigo/cli"
	"github.com/OgrodowskiJedrzej/pigo/llm"
	"github.com/OgrodowskiJedrzej/pigo/tools"
)

func main() {
	configPath := flag.String("config", ".pigo/config.json", "path to config file")
	flag.Parse()

	cfg, err := loadConfig(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	health := http.Client{Timeout: 2 * time.Second}
	resp, err := health.Get(cfg.URL + "/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "model server not reachable at %s — start it with: mlx_lm.server --port 8080\n", cfg.URL)
		os.Exit(1)
	}
	resp.Body.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := llm.NewClient(cfg.URL)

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

	request := llm.NewRequest(cfg.Model, cfg.Models[cfg.Model], toolDefinitions)
	setModel := func(id string) error {
		params, ok := cfg.Models[id]
		if !ok {
			return fmt.Errorf("unknown model %q", id)
		}
		request.Model = id
		request.Params = params
		return nil
	}
	cli.Run(slices.Sorted(maps.Keys(cfg.Models)), cfg.Model, setModel, func(prompt string, emit func(llm.AgentEvent)) (string, error) {
		request.Messages = append(request.Messages, llm.Message{
			Role:    "user",
			Content: prompt,
		})
		return llm.Run(ctx, &request, client, handlers, cfg.MaxTurns, emit)
	})
}
