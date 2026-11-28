package llm

import (
	"net/http"
	"os/exec"
)

type Request struct {
	Model    string    `json:"model"` // here maybe list of literals?
	Messages []Message `json:"messages"`
	Stream   bool      `json:"stream"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Options struct {
	// place for chat api options
}

type Client struct {
	http    *http.Client
	address string
}

type Server struct {
	Model string
	Port  int

	cmd *exec.Cmd
}
