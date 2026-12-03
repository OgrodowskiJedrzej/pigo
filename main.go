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

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func main() {
	configPath := flag.String("config", ".pigo/config.json", "path to config file")
	continueLast := flag.Bool("c", false, "continue the most recent session for this directory")
	resumeID := flag.String("resume", "", "resume the session with this id")
	listSessions := flag.Bool("sessions", false, "list sessions for this directory and exit")
	flag.Parse()

	cwd, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	dir, err := llm.BuildSessionDir(cwd)
	if err != nil {
		fail(err)
	}
	if *listSessions {
		infos, err := llm.ListSessions(dir)
		if err != nil {
			fail(err)
		}
		for _, info := range infos {
			fmt.Printf("%s  %s  %d turns  %s\n", info.ID, info.Created.Local().Format("2006-01-02 15:04"), info.Turns, info.FirstPrompt)
		}
		return
	}

	cfg, err := loadConfig(*configPath)
	if err != nil {
		fail(err)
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

	var session *llm.Session
	switch {
	case *resumeID != "" || *continueLast:
		infos, err := llm.ListSessions(dir)
		if err != nil {
			fail(err)
		}
		i := 0
		if *resumeID != "" {
			i = slices.IndexFunc(infos, func(info llm.SessionInfo) bool { return info.ID == *resumeID })
			if i < 0 {
				fail(fmt.Errorf("session %q not found", *resumeID))
			}
		} else if len(infos) == 0 {
			fmt.Fprintln(os.Stderr, "no previous session, starting a new one")
			break
		}
		session, err = llm.LoadSession(infos[i].Path)
		if err != nil {
			fail(err)
		}
	}

	modelName := cfg.Model
	if session == nil {
		session = llm.NewSession(dir, cwd, modelName)
	} else if _, ok := cfg.Models[session.Model()]; ok {
		modelName = session.Model()
	} else {
		fmt.Fprintf(os.Stderr, "session model %q not in config, using %q\n", session.Model(), modelName)
		session.ChangeModel(modelName)
	}
	defer session.Close()

	agent := &llm.Agent{
		Client:   client,
		Tools:    handlers,
		MaxTurns: cfg.MaxTurns,
		Request:  llm.NewRequest(modelName, cfg.Models[modelName], toolDefinitions),
		Session:  session,
	}
	setModel := func(id string) error {
		params, ok := cfg.Models[id]
		if !ok {
			return fmt.Errorf("unknown model %q", id)
		}
		agent.Request.Model = id
		agent.Request.Params = params
		session.ChangeModel(id)
		return nil
	}
	cli.Run(slices.Sorted(maps.Keys(cfg.Models)), modelName, session.Messages(), setModel,
		func(prompt string, emit func(llm.AgentEvent)) (string, error) {
			return "", agent.Prompt(ctx, prompt, emit)
		})
}
