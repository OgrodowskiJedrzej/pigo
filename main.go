package main

import (
	"context"
	"flag"
	"fmt"
	"os"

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
			fmt.Println(info)
		}
		return
	}

	cfg, err := loadConfig(*configPath)
	if err != nil {
		fail(err)
	}

	client := llm.NewClient(cfg.URL)
	if err := client.Ping(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "model server not reachable at %s — start it with: mlx_lm.server --port 8080\n", cfg.URL)
		os.Exit(1)
	}

	toolDefinitions, handlers := tools.All()

	agent := &llm.Agent{
		Client:   client,
		Tools:    handlers,
		Models:   cfg.Models,
		MaxTurns: cfg.MaxTurns,
		Request:  llm.NewRequest(cfg.Model, cfg.Models[cfg.Model], toolDefinitions),
		Session:  llm.NewSession(dir, cwd, cfg.Model),
	}
	defer agent.Close()

	id := *resumeID
	if *continueLast {
		infos, err := agent.Sessions()
		if err != nil {
			fail(err)
		}
		if len(infos) == 0 {
			fmt.Fprintln(os.Stderr, "no previous session, starting a new one")
		} else {
			id = infos[0].ID
		}
	}
	if id != "" {
		if err := agent.SwitchSession(id); err != nil {
			fail(err)
		}
	}

	cli.Run(context.Background(), agent)
}
