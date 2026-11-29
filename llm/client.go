package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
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

func (c *Client) Send(request Request) (Message, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return Message{}, err
	}

	resp, err := c.http.Post(
		c.address,
		"application/json",
		bytes.NewReader(body),
	)
	if err != nil {
		return Message{}, err
	}
	defer resp.Body.Close()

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

	content := result.Choices[0].Message
	return content, nil
}
