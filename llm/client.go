package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
)

type Client struct {
	http *http.Client
	url  string
}

func NewClient(url string) *Client {
	return &Client{
		http: &http.Client{},
		url:  url,
	}
}

func (c *Client) Send(ctx context.Context, request Request, emit func(string)) (Response, error) {
	body, err := json.Marshal(request, jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return Response{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return Response{}, fmt.Errorf("model server returned %s: %s", resp.Status, strings.TrimSpace(string(detail)))
	}
	return readStream(resp.Body, emit)
}

func readStream(body io.Reader, emit func(string)) (Response, error) {
	reader := bufio.NewReader(body)
	message := Message{Role: "assistant"}
	calls := make(map[int]*ToolCall)
	finishReason := ""
	usage := 0

	for {
		data, err := readSSEData(reader)
		if err != nil {
			return Response{}, fmt.Errorf("read model stream: %w", err)
		}
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Index        int    `json:"index"`
				FinishReason string `json:"finish_reason"`
				Delta        struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int          `json:"index"`
						ID       string       `json:"id"`
						Type     string       `json:"type"`
						Function FunctionCall `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk, json.MatchCaseInsensitiveNames(true), jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true)); err != nil {
			return Response{}, fmt.Errorf("decode model stream: %w", err)
		}
		if chunk.Usage != nil {
			usage = chunk.Usage.PromptTokens + chunk.Usage.CompletionTokens
		}
		for _, choice := range chunk.Choices {
			if choice.Index != 0 {
				continue
			}
			if choice.FinishReason != "" {
				finishReason = choice.FinishReason
			}
			if choice.Delta.Content != "" {
				message.Content += choice.Delta.Content
				if emit != nil {
					emit(choice.Delta.Content)
				}
			}
			for _, delta := range choice.Delta.ToolCalls {
				call := calls[delta.Index]
				if call == nil {
					call = &ToolCall{}
					calls[delta.Index] = call
				}
				call.ID += delta.ID
				if delta.Type != "" {
					call.Type = delta.Type
				}
				call.Function.Name += delta.Function.Name
				call.Function.Arguments += delta.Function.Arguments
			}
		}
	}
	if finishReason == "length" {
		return Response{Message: message, FinishReason: finishReason, Usage: usage}, nil
	}
	if finishReason != "stop" && finishReason != "tool_calls" {
		return Response{}, fmt.Errorf("model stream did not complete: finish_reason=%q", finishReason)
	}
	if finishReason == "tool_calls" && len(calls) == 0 {
		return Response{}, fmt.Errorf("model stream finished with tool_calls but returned no tool calls")
	}
	for _, index := range slices.Sorted(maps.Keys(calls)) {
		call := calls[index]
		if call.ID == "" || call.Function.Name == "" {
			return Response{}, fmt.Errorf("incomplete tool call at index %d", index)
		}
		message.ToolCalls = append(message.ToolCalls, *call)
	}
	return Response{Message: message, FinishReason: finishReason, Usage: usage}, nil
}

func readSSEData(reader *bufio.Reader) (string, error) {
	var data []string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return "", err
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if line == "" && len(data) > 0 {
			return strings.Join(data, "\n"), nil
		}
		if value, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(value, " "))
		}
	}
}

func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check returned %s", resp.Status)
	}
	return nil
}
