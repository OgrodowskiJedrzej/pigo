package llm

func CreateCompletionsRequest(model, prompt string) Request {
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
		Stream: false,
	}

	return request
}
