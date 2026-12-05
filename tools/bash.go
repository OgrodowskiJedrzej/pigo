package tools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/OgrodowskiJedrzej/pigo/llm"
)

func BashDefinition() llm.Tool {
	return llm.Tool{
		Type: "function",
		Function: llm.Function{
			Name:        "bash",
			Description: "Execute a Bash command in the working directory. Returns combined stdout/stderr and exit status. Output keeps the last 16 KiB. Commands are non-interactive; background jobs are not supported.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"command": map[string]any{
						"type":        "string",
						"description": "Bash command to execute.",
					},
					"timeout_seconds": map[string]any{
						"description": "Timeout in seconds; defaults to 30, maximum 120.",
						"type":        "integer",
						"minimum":     1,
						"maximum":     120,
					},
				},
				"required":             []string{"command"},
				"additionalProperties": false,
			},
		},
	}
}

func Bash(ctx context.Context, arguments jsontext.Value) (string, error) {
	var args struct {
		Command        string `json:"command"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	}
	args.TimeoutSeconds = 30
	if err := json.Unmarshal(arguments, &args, json.MatchCaseInsensitiveNames(true)); err != nil {
		return "", err
	}
	if strings.TrimSpace(args.Command) == "" {
		return "", fmt.Errorf("command must not be empty")
	}
	if args.TimeoutSeconds < 1 || args.TimeoutSeconds > 120 {
		return "", fmt.Errorf("timeout_seconds must be between 1 and 120")
	}

	ctx, cancel := context.WithTimeout(ctx, time.Duration(args.TimeoutSeconds)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", args.Command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return killBashGroup(cmd.Process.Pid)
	}
	cmd.WaitDelay = time.Second

	output := &outputBuffer{}
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		return "", err
	}
	defer killBashGroup(cmd.Process.Pid)

	err := cmd.Wait()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	result := fmt.Sprintf(
		"output:\n%s\nexit_code: %d\ntimed_out: %t\ncancelled: %t\ntruncated: %t",
		output.String(),
		cmd.ProcessState.ExitCode(),
		errors.Is(err, context.DeadlineExceeded),
		errors.Is(err, context.Canceled),
		output.dropped > 0,
	)
	return result, err
}

func killBashGroup(pid int) error {
	if runtime.GOOS == "darwin" {
		syscall.Kill(-pid, syscall.SIGSTOP)
	}
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}
