package llm

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"time"
)

type Server struct {
	Model string
	Port  int

	cmd *exec.Cmd
}

func (s *Server) Start(ctx context.Context) error {
	s.cmd = exec.CommandContext(
		ctx,
		"mlx_lm.server",
		"--model", s.Model,
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(s.Port),
	)
	if err := s.cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- s.cmd.Wait() }()

	url := "http://127.0.0.1:" + strconv.Itoa(s.Port) + "/health"
	probe := &http.Client{Timeout: 2 * time.Second}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-exited:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("model server exited before becoming healthy: %v", err)
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			resp, err := probe.Get(url)
			if err != nil {
				continue
			}
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
	}
}
