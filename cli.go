// Adapted from https://github.com/charmbracelet/bubbletea/blob/main/examples/chat/main.go

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/pigo/llm"
)

func runChat(models []string, modelName string, setModel func(string) error, send func(string, func(llm.AgentEvent)) (string, error)) {
	var program *tea.Program
	m := initialModel(func(prompt string) (string, error) {
		return send(prompt, func(event llm.AgentEvent) {
			program.Send(event)
		})
	})
	m.modelName = modelName
	m.models = models
	m.setModel = setModel
	program = tea.NewProgram(m)
	if _, err := program.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type model struct {
	modelName        string
	models           []string
	setModel         func(string) error
	send             func(string) (string, error)
	messages         []string
	streamingMessage int
	input            []rune
	cursor           int
	width            int
	height           int
	scroll           int
	waiting          bool
	activity         string
	spinnerFrame     int
	spinnerID        int
	err              error
}

type completionMsg struct {
	prompt string
	err    error
}

var spinnerFrames = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

type spinnerTickMsg int

func spinnerTick(id int) tea.Cmd {
	return tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg {
		return spinnerTickMsg(id)
	})
}

func toolLabels(name string) (string, string) {
	switch name {
	case "read_file":
		return "Reading file…", "File read"
	case "write_file":
		return "Writing file…", "File written"
	case "edit":
		return "Editing file…", "File edited"
	case "bash":
		return "Running bash…", "Bash completed"
	default:
		return "Using " + name + "…", name + " completed"
	}
}

func initialModel(send func(string) (string, error)) model {
	return model{send: send, width: 80, height: 24, streamingMessage: -1}
}

func (m model) Init() tea.Cmd {
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case spinnerTickMsg:
		if m.waiting && int(msg) == m.spinnerID {
			m.spinnerFrame = (m.spinnerFrame + 1) % len(spinnerFrames)
			return m, spinnerTick(m.spinnerID)
		}

	case tea.WindowSizeMsg:
		m.width = max(4, msg.Width)
		m.height = max(5, msg.Height)
		m.scroll = 0

	case llm.AgentEvent:
		switch msg.Type {
		case "message_start":
			m.streamingMessage = -1
			m.activity = "Thinking…"
		case "text_delta":
			m.activity = "Generating response…"
			if m.streamingMessage < 0 {
				m.streamingMessage = len(m.messages)
				m.messages = append(m.messages, "Model:\n")
			}
			m.messages[m.streamingMessage] += msg.Delta
		case "tool_execution_start":
			m.activity, _ = toolLabels(msg.Name)
		case "tool_execution_end":
			_, label := toolLabels(msg.Name)
			if msg.IsError {
				m.messages = append(m.messages, fmt.Sprintf("✗ %s · %s", msg.Name, msg.Output))
			} else {
				m.messages = append(m.messages, fmt.Sprintf("✓ %s · %.1f ms", label, msg.Duration.Seconds()*1000))
			}
			m.activity = "Thinking…"
		}

	case completionMsg:
		m.waiting = false
		m.activity = ""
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
			if prompt == "/model" || strings.HasPrefix(prompt, "/model ") {
				m.runModelCommand(strings.TrimSpace(strings.TrimPrefix(prompt, "/model")))
				m.input = nil
				m.cursor = 0
				m.scroll = 0
				return m, nil
			}
			m.messages = append(m.messages, "> "+prompt)
			m.input = nil
			m.cursor = 0
			m.scroll = 0
			m.err = nil
			m.waiting = true
			m.activity = "Thinking…"
			m.spinnerFrame = 0
			m.spinnerID++
			send := m.send
			return m, tea.Batch(spinnerTick(m.spinnerID), func() tea.Msg {
				_, err := send(prompt)
				return completionMsg{prompt: prompt, err: err}
			})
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

func (m *model) runModelCommand(arg string) {
	if arg == "" {
		var list []string
		for i, id := range m.models {
			marker := "  "
			if id == m.modelName {
				marker = "* "
			}
			list = append(list, fmt.Sprintf("%s%d. %s", marker, i+1, id))
		}
		m.messages = append(m.messages, strings.Join(list, "\n"))
		return
	}
	id := arg
	if n, err := strconv.Atoi(arg); err == nil && n >= 1 && n <= len(m.models) {
		id = m.models[n-1]
	}
	if err := m.setModel(id); err != nil {
		m.messages = append(m.messages, "Error: "+err.Error())
		return
	}
	m.modelName = id
	m.messages = append(m.messages, "Model: "+id)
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
	if m.waiting {
		status = fmt.Sprintf("%c %s", spinnerFrames[m.spinnerFrame], m.activity)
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
