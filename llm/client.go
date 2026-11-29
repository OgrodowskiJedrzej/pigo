package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

type Client struct {
	http    *http.Client
	address string
}

func NewClient(model, address string) *Client {
	return &Client{
		http:    &http.Client{Timeout: 2 * time.Minute},
		address: address,
	}
}

func (c *Client) Send(ctx context.Context, request Request, emit func(string)) (Message, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return Message{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.address, bytes.NewReader(body))
	if err != nil {
		return Message{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return Message{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return Message{}, fmt.Errorf("model server returned %s: %s", resp.Status, strings.TrimSpace(string(detail)))
	}
	if request.Stream {
		return readStream(resp.Body, emit)
	}

	var result struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return Message{}, err
	}
	if len(result.Choices) == 0 {
		return Message{}, fmt.Errorf("Empty answer")
	}

	message := result.Choices[0].Message
	if emit != nil && message.Content != "" {
		emit(message.Content)
	}
	return message, nil
}

func readStream(body io.Reader, emit func(string)) (Message, error) {
	reader := bufio.NewReader(body)
	message := Message{Role: "assistant"}
	calls := make(map[int]*ToolCall)
	finishReason := ""
	for {
		data, err := readSSEData(reader)
		if err != nil {
			return Message{}, fmt.Errorf("read model stream: %w", err)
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
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return Message{}, fmt.Errorf("decode model stream: %w", err)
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
	if finishReason != "stop" && finishReason != "tool_calls" {
		return Message{}, fmt.Errorf("model stream did not complete: finish_reason=%q", finishReason)
	}
	indexes := make([]int, 0, len(calls))
	for index := range calls {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	for _, index := range indexes {
		call := calls[index]
		if call.ID == "" || call.Function.Name == "" || !json.Valid([]byte(call.Function.Arguments)) {
			return Message{}, fmt.Errorf("incomplete tool call at index %d", index)
		}
		message.ToolCalls = append(message.ToolCalls, *call)
	}
	return message, nil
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
