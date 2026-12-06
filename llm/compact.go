package llm

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
)

const compactionPrompt = `Summarize the conversation below so that an assistant can continue it without the original messages. The original messages will be deleted, so anything you leave out is lost.

Start with a "Facts" section listing every fact the user stated about themselves, their preferences, or their project: names, numbers, dates, versions, paths, settings. Copy exact values verbatim; never paraphrase or round them.

Then include:
- the user's goals and requests;
- decisions made;
- files, paths and commands touched, and their current state;
- current progress;
- next steps.

Be concise and factual. Do not add new instructions, speculation, or information that is not in the conversation.`

const maxTranscriptPart = 2000

// Compact summarizes the context before the last user message and records the summary in the session.
func (a *Agent) Compact(ctx context.Context, focus string) error {
	messages, prev, contextStart := a.Session.allMessages()
	keepFrom := lastUserIndex(messages)
	if keepFrom <= contextStart {
		return errors.New("nothing to compact")
	}
	prevSummary := ""
	if prev != nil {
		prevSummary = prev.Summary
	}

	request := a.Request
	request.Tools = nil
	request.Params = summaryParams(a.Request.Params)
	request.Messages = []Message{
		{Role: "system", Content: compactionPrompt},
		{Role: "user", Content: compactionTranscript(prevSummary, messages[contextStart:keepFrom], focus)},
	}
	// a "length" finish still returns a usable summary
	response, err := a.Client.Send(ctx, request, nil)
	if err != nil {
		return err
	}
	summary := strings.TrimSpace(response.Message.Content)
	if summary == "" {
		return errors.New("model returned an empty summary")
	}
	a.Session.Compact(summary, keepFrom)
	a.tokens.Store(0)
	return a.Session.err
}

func lastUserIndex(messages []Message) int {
	for i, m := range slices.Backward(messages) {
		if m.Role == "user" {
			return i
		}
	}
	return -1
}

func compactionTranscript(prevSummary string, messages []Message, focus string) string {
	var parts []string
	if prevSummary != "" {
		parts = append(parts, "Summary of earlier conversation:\n"+prevSummary)
	}
	for _, m := range messages {
		parts = append(parts, renderMessage(m)...)
	}
	text := strings.Join(parts, "\n\n")
	if focus != "" {
		text += "\n\nFocus: " + focus
	}
	return text
}

// summaryParams disables thinking and caps output without mutating the agent's params.
func summaryParams(params map[string]any) map[string]any {
	out := maps.Clone(params)
	if out == nil {
		out = map[string]any{}
	}
	kwargs := map[string]any{}
	if existing, ok := params["chat_template_kwargs"].(map[string]any); ok {
		maps.Copy(kwargs, existing)
	}
	kwargs["enable_thinking"] = false
	out["chat_template_kwargs"] = kwargs
	out["max_tokens"] = 1024
	return out
}

// renderMessage renders a message as plain text, so the summary request carries no tool-call structures.
func renderMessage(m Message) []string {
	var parts []string
	switch m.Role {
	case "user":
		parts = append(parts, "User: "+m.Content)
	case "assistant":
		if m.Content != "" {
			parts = append(parts, "Assistant: "+truncate(m.Content))
		}
		for _, call := range m.ToolCalls {
			parts = append(parts, "Tool call: "+call.Function.Name+"("+truncate(call.Function.Arguments)+")")
		}
	case "tool":
		parts = append(parts, "Tool result: "+truncate(m.Content))
	}
	return parts
}

func truncate(s string) string {
	if runes := []rune(s); len(runes) > maxTranscriptPart {
		return string(runes[:maxTranscriptPart]) + "…[truncated]"
	}
	return s
}
