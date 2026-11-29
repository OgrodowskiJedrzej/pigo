package llm

func CreateCompletionsRequest(model, prompt string, tools []Tool) Request {
	request := Request{
		Model: model,
		Messages: []Message{
			{
				Role:    "system",
				Content: "Answer shortly.",
			},
			{
				Role:    "user",
				Content: prompt,
			},
		},
		Tools:  tools,
		Stream: false,
	}

	return request
}
