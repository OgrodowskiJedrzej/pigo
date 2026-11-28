package llm

import (
	"context"
	"os/exec"
	"strconv"
)

func (s *Server) Start(ctx context.Context) error {
	s.cmd = exec.CommandContext(
		ctx,
		"mlx_lm.server",
		"--model", s.Model,
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(s.Port),
	)
	return s.cmd.Start()
}
