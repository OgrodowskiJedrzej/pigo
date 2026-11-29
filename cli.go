// Adapted from https://github.com/charmbracelet/bubbletea/blob/main/examples/chat/main.go

package main

import (
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/pigo/llm"
)

func selectModel(defaultModel string) (string, error) {
	result, err := tea.NewProgram(initialSelectionModel(defaultModel)).Run()
	if err != nil {
		return "", err
	}
	return result.(model).modelName, nil
}

func initialSelectionModel(defaultModel string) model {
	m := initialModel(nil)
	m.selecting = true
	m.input = []rune(defaultModel)
	m.cursor = len(m.input)
	return m
}

func runChat(modelName string, send func(string, func(llm.AgentEvent)) (string, error)) {
	var program *tea.Program
	m := initialModel(func(prompt string) (string, error) {
		return send(prompt, func(event llm.AgentEvent) {
			program.Send(event)
		})
	})
	m.modelName = modelName
	program = tea.NewProgram(m)
	if _, err := program.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type model struct {
	modelName        string
	selecting        bool
	send             func(string) (string, error)
	messages         []string
	streamingMessage int
	input            []rune
	cursor           int
	width            int
	height           int
	scroll           int
	waiting          bool
	err              error
}

type completionMsg struct {
	prompt string
	err    error
}

func initialModel(send func(string) (string, error)) model {
	return model{send: send, width: 80, height: 24, streamingMessage: -1}
}

func (m model) Init() tea.Cmd {
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = max(4, msg.Width)
		m.height = max(5, msg.Height)
		m.scroll = 0

	case llm.AgentEvent:
		switch msg.Type {
		case "message_start":
			m.streamingMessage = -1
		case "text_delta":
			if m.streamingMessage < 0 {
				m.streamingMessage = len(m.messages)
				m.messages = append(m.messages, "Model:\n")
			}
			m.messages[m.streamingMessage] += msg.Delta
		case "tool_execution_start":
			m.messages = append(m.messages, fmt.Sprintf("→ %s %s", msg.Name, msg.Arguments))
		case "tool_execution_end":
			if msg.IsError {
				m.messages = append(m.messages, fmt.Sprintf("✗ %s · %s", msg.Name, msg.Output))
			} else {
				m.messages = append(m.messages, fmt.Sprintf("✓ %s · %.1f ms", msg.Name, msg.Duration.Seconds()*1000))
			}
		}

	case completionMsg:
		m.waiting = false
		m.streamingMessage = -1
		m.err = msg.err
		if msg.err != nil {
			m.input = []rune(msg.prompt)
			m.cursor = len(m.input)
		}
		m.scroll = 0

	case tea.PasteMsg:
		if !m.waiting {
			m.insertInput(strings.Join(strings.Fields(msg.Content), " "))
		}

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			return m, tea.Quit
		case "pgup", "ctrl+u":
			lines := wrapText(strings.Join(m.messages, "\n\n"), m.width)
			page := m.height - 4
			m.scroll = min(m.scroll+page, max(0, len(lines)-page))
			return m, nil
		case "pgdown", "ctrl+d":
			m.scroll = max(0, m.scroll-(m.height-4))
			return m, nil
		}
		if m.waiting {
			return m, nil
		}

		switch msg.String() {
		case "enter":
			prompt := strings.TrimSpace(string(m.input))
			if prompt == "" {
				return m, nil
			}
			if m.selecting {
				m.modelName = prompt
				return m, tea.Quit
			}
			m.messages = append(m.messages, "> "+prompt)
			m.input = nil
			m.cursor = 0
			m.scroll = 0
			m.err = nil
			m.waiting = true
			send := m.send
			return m, func() tea.Msg {
				_, err := send(prompt)
				return completionMsg{prompt: prompt, err: err}
			}
		case "backspace":
			if m.cursor > 0 {
				m.input = append(m.input[:m.cursor-1], m.input[m.cursor:]...)
				m.cursor--
			}
		case "delete":
			if m.cursor < len(m.input) {
				m.input = append(m.input[:m.cursor], m.input[m.cursor+1:]...)
			}
		case "left":
			m.cursor = max(0, m.cursor-1)
		case "right":
			m.cursor = min(len(m.input), m.cursor+1)
		case "home", "ctrl+a":
			m.cursor = 0
		case "end", "ctrl+e":
			m.cursor = len(m.input)
		default:
			m.insertInput(msg.Key().Text)
		}
	}
	return m, nil
}

func (m *model) insertInput(text string) {
	tail := append([]rune(nil), m.input[m.cursor:]...)
	m.input = append(m.input[:m.cursor], []rune(text)...)
	m.cursor = len(m.input)
	m.input = append(m.input, tail...)
}

func (m model) View() tea.View {
	page := m.height - 4
	lines := wrapText(strings.Join(m.messages, "\n\n"), m.width)
	end := len(lines) - min(m.scroll, max(0, len(lines)-page))
	start := max(0, end-page)
	visible := append([]string(nil), lines[start:end]...)
	for len(visible) < page {
		visible = append(visible, "")
	}

	status := "Enter: wyślij · PgUp/PgDn: historia · Ctrl+C: wyjdź"
	if m.selecting {
		status = "Edytuj nazwę · Enter: zatwierdź · Esc: wyjdź"
	} else if m.waiting {
		status = "Myślę…"
	} else if m.err != nil {
		status = fmt.Sprintf("Błąd: %v", m.err)
	}
	status = wrapText(status, m.width)[0]

	inputWidth := m.width - 3
	inputStart := max(0, m.cursor-inputWidth)
	inputEnd := min(len(m.input), inputStart+inputWidth)
	input := string(m.input[inputStart:inputEnd])
	separator := strings.Repeat("─", m.width)
	headerText := "pi-go · " + m.modelName
	if m.selecting {
		headerText = "pi-go · wybierz model"
	}
	header := wrapText(headerText, m.width)[0]
	v := tea.NewView(header + "\n" + strings.Join(visible, "\n") + "\n" + separator + "\n> " + input + "\n" + status)
	if !m.waiting {
		v.Cursor = tea.NewCursor(2+m.cursor-inputStart, page+2)
	}
	v.AltScreen = true
	return v
}

func wrapText(text string, width int) []string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		runes := []rune(strings.ReplaceAll(line, "\t", "    "))
		for len(runes) > width {
			lines = append(lines, string(runes[:width]))
			runes = runes[width:]
		}
		lines = append(lines, string(runes))
	}
	return lines
}
