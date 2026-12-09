// Adapted from https://github.com/charmbracelet/bubbletea/blob/main/examples/chat/main.go

package cli

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/OgrodowskiJedrzej/pigo/llm"
	"github.com/OgrodowskiJedrzej/pigo/tools"
	"github.com/charmbracelet/x/ansi"
)

func Run(ctx context.Context, agent *llm.Agent) {
	var program *tea.Program
	m := initialModel(func(ctx context.Context, prompt string) error {
		return agent.Prompt(ctx, prompt, func(event llm.AgentEvent) {
			program.Send(event)
		})
	})
	agent.Confirm = func(ctx context.Context, call llm.ToolCall) bool {
		if !tools.NeedsConfirmation(call.Function.Name, call.Function.Arguments) {
			return true
		}
		reply := make(chan bool, 1)
		program.Send(confirmMsg{command: bashCommand(call.Function.Arguments), reply: reply})
		select {
		case ok := <-reply:
			return ok
		case <-ctx.Done():
			return false
		}
	}
	m.agent = agent
	m.ctx = ctx
	m.input.SetSuggestions(commandSuggestions(agent.ModelIDs(), agent.Skills))
	for _, e := range historyEntries(agent.History()) {
		m.addEntry(e)
	}
	program = tea.NewProgram(m)
	if _, err := program.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func commandSuggestions(modelIDs []string, skills []llm.Skill) []string {
	suggestions := []string{"/model", "/session", "/compact"}
	for _, id := range modelIDs {
		suggestions = append(suggestions, "/model "+id)
	}
	for _, skill := range skills {
		suggestions = append(suggestions, "/skill:"+skill.Name)
	}
	return suggestions
}

func bashCommand(arguments string) string {
	var args struct {
		Command string `json:"command"`
	}
	if json.Unmarshal([]byte(arguments), &args, json.MatchCaseInsensitiveNames(true)) != nil || args.Command == "" {
		return arguments
	}
	return args.Command
}

func historyEntries(history []llm.Message) []entry {
	results := map[string]string{}
	for _, message := range history {
		if message.Role == "tool" {
			results[message.ToolCallID] = message.Content
		}
	}
	var entries []entry
	for _, message := range history {
		switch message.Role {
		case "compaction":
			entries = append(entries, entry{kind: systemEntry, text: "── skompaktowano ──\n" + message.Content})
		case "user":
			entries = append(entries, entry{kind: userEntry, text: message.Content})
		case "assistant":
			if message.Content != "" {
				entries = append(entries, entry{kind: assistantEntry, text: message.Content})
			}
			for _, call := range message.ToolCalls {
				output := results[call.ID]
				entries = append(entries, entry{
					kind:       toolEntry,
					toolCallID: call.ID,
					name:       call.Function.Name,
					arguments:  call.Function.Arguments,
					output:     output,
					isError:    strings.HasPrefix(output, "Error:") || output == "Unknown tool",
					done:       true,
				})
			}
		}
	}
	return entries
}

type model struct {
	agent            *llm.Agent
	ctx              context.Context
	send             func(context.Context, string) error
	cancel           context.CancelFunc
	entries          []entry
	streamingMessage int
	input            textinput.Model
	width            int
	height           int
	scroll           int
	waiting          bool
	confirm          *confirmMsg
	activity         string
	spinnerFrame     int
	spinnerID        int
	err              error
}

type entryKind int

const (
	userEntry entryKind = iota
	assistantEntry
	toolEntry
	systemEntry
	errorEntry
)

type entry struct {
	kind       entryKind
	text       string
	toolCallID string
	name       string
	arguments  string
	output     string
	isError    bool
	done       bool
	duration   time.Duration
	lines      []string
}

type completionMsg struct {
	err     error
	compact bool
}

type confirmMsg struct {
	command string
	reply   chan bool
}

var (
	userStyle = lipgloss.NewStyle().Background(lipgloss.Color("236"))
	inputBox  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder())
)

var spinnerFrames = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

type spinnerTickMsg int

func spinnerTick(id int) tea.Cmd {
	return tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg {
		return spinnerTickMsg(id)
	})
}

func toolActivity(name string) string {
	switch name {
	case "read_file":
		return "Reading file…"
	case "write_file":
		return "Writing file…"
	case "edit":
		return "Editing file…"
	case "bash":
		return "Running bash…"
	default:
		return "Using " + name + "…"
	}
}

func (e *entry) render(width int) {
	var lines []string
	switch e.kind {
	case userEntry:
		for _, line := range strings.Split(ansi.Wrap("> "+e.text, width, ""), "\n") {
			lines = append(lines, userStyle.Width(width).Render(line))
		}
	case assistantEntry:
		for i, line := range renderMarkdown(e.text, width-2) {
			prefix := "  "
			if i == 0 {
				prefix = "⏺ "
			}
			lines = append(lines, prefix+line)
		}
	case toolEntry:
		lines = renderTool(*e, width)
	case systemEntry:
		lines = strings.Split(dimStyle.Render(ansi.Wrap(e.text, width, "")), "\n")
	case errorEntry:
		lines = strings.Split(redStyle.Render(ansi.Wrap(e.text, width, "")), "\n")
	}
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, width, "")
	}
	e.lines = lines
}

func (m *model) addEntry(e entry) int {
	e.render(m.width)
	m.entries = append(m.entries, e)
	return len(m.entries) - 1
}

func (m model) transcript() []string {
	var lines []string
	for i, e := range m.entries {
		if i > 0 && !(e.kind == toolEntry && m.entries[i-1].kind == toolEntry) {
			lines = append(lines, "")
		}
		lines = append(lines, e.lines...)
	}
	return lines
}

func (m model) pageSize() int {
	return max(1, m.height-5)
}

func initialModel(send func(context.Context, string) error) model {
	input := textinput.New()
	input.ShowSuggestions = true
	input.SetVirtualCursor(false)
	styles := input.Styles()
	styles.Focused.Prompt = lipgloss.NewStyle()
	input.SetStyles(styles)
	// terminal paste arrives as tea.PasteMsg; ctrl+v would read the clipboard instead
	input.KeyMap.Paste.SetEnabled(false)
	input.SetWidth(75)
	input.Focus()
	return model{send: send, input: input, width: 80, height: 24, streamingMessage: -1}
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
		m.height = max(6, msg.Height)
		m.input.SetWidth(max(1, m.width-5))
		for i := range m.entries {
			m.entries[i].render(m.width)
		}
		m.scroll = 0

	case llm.AgentEvent:
		switch msg.Type {
		case llm.MessageStart:
			m.streamingMessage = -1
			m.activity = "Thinking…"
		case llm.TextDelta:
			m.activity = "Generating response…"
			if m.streamingMessage < 0 {
				m.streamingMessage = m.addEntry(entry{kind: assistantEntry})
			}
			e := &m.entries[m.streamingMessage]
			e.text += msg.Delta
			e.render(m.width)
		case llm.ToolExecutionStart:
			m.streamingMessage = -1
			m.activity = toolActivity(msg.Name)
			m.addEntry(entry{kind: toolEntry, toolCallID: msg.ToolCallID, name: msg.Name, arguments: msg.Arguments})
		case llm.ToolExecutionEnd:
			for i := len(m.entries) - 1; i >= 0; i-- {
				e := &m.entries[i]
				if e.kind == toolEntry && e.toolCallID == msg.ToolCallID {
					e.output = msg.Output
					e.isError = msg.IsError
					e.duration = msg.Duration
					e.done = true
					e.render(m.width)
					break
				}
			}
			m.activity = "Thinking…"
		case llm.CompactionStart:
			m.activity = "Kompaktowanie…"
		case llm.CompactionEnd:
			if msg.IsError {
				m.addEntry(entry{kind: errorEntry, text: "Error: " + msg.Output})
			} else {
				m.addEntry(entry{kind: systemEntry, text: "Skompaktowano kontekst"})
			}
			m.activity = "Thinking…"
		}

	case confirmMsg:
		m.confirm = &msg
		m.activity = "Czeka na potwierdzenie"

	case completionMsg:
		m.waiting = false
		m.confirm = nil
		m.activity = ""
		m.streamingMessage = -1
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
		m.err = msg.err
		if errors.Is(msg.err, context.Canceled) {
			m.err = nil
			m.addEntry(entry{kind: systemEntry, text: "Przerwano"})
		} else if msg.compact && msg.err != nil {
			m.err = nil
			m.addEntry(entry{kind: errorEntry, text: "Error: " + msg.err.Error()})
		} else if msg.compact {
			m.reloadView()
			m.addEntry(entry{kind: systemEntry, text: "Skompaktowano kontekst"})
		}
		m.scroll = 0

	case tea.PasteMsg:
		if !m.waiting {
			text := []rune(strings.Join(strings.Fields(msg.Content), " "))
			value := []rune(m.input.Value())
			pos := m.input.Position()
			m.input.SetValue(string(value[:pos]) + string(text) + string(value[pos:]))
			m.input.SetCursor(pos + len(text))
		}

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			if m.waiting && m.cancel != nil {
				m.cancel()
				m.confirm = nil
			}
			return m, nil
		case "pgup", "ctrl+u":
			lines := m.transcript()
			page := m.pageSize()
			m.scroll = min(m.scroll+page, max(0, len(lines)-page))
			return m, nil
		case "pgdown", "ctrl+d":
			m.scroll = max(0, m.scroll-m.pageSize())
			return m, nil
		}
		if m.confirm != nil {
			switch msg.String() {
			case "y":
				m.confirm.reply <- true
				m.confirm = nil
				m.activity = toolActivity("bash")
			case "n":
				m.confirm.reply <- false
				m.confirm = nil
				m.activity = "Thinking…"
			}
			return m, nil
		}
		if m.waiting {
			return m, nil
		}

		if msg.String() == "enter" {
			// a bare "/model" lists models instead of accepting the first model suggestion
			if s := m.input.CurrentSuggestion(); s != "" && s != m.input.Value() && strings.TrimSpace(m.input.Value()) != "/model" {
				if !strings.HasPrefix(s, "/model ") {
					m.input.SetValue(s + " ")
					m.input.CursorEnd()
					return m, nil
				}
				m.input.SetValue(s)
			}
			prompt := strings.TrimSpace(m.input.Value())
			if prompt == "" {
				return m, nil
			}
			if prompt == "/model" || strings.HasPrefix(prompt, "/model ") {
				m.runModelCommand(strings.TrimSpace(strings.TrimPrefix(prompt, "/model")))
				m.resetInput()
				return m, nil
			}
			if prompt == "/session" || strings.HasPrefix(prompt, "/session ") {
				m.runSessionCommand(strings.TrimSpace(strings.TrimPrefix(prompt, "/session")))
				m.resetInput()
				return m, nil
			}
			if prompt == "/compact" || strings.HasPrefix(prompt, "/compact ") {
				focus := strings.TrimSpace(strings.TrimPrefix(prompt, "/compact"))
				m.resetInput()
				m.err = nil
				m.waiting = true
				m.activity = "Kompaktowanie…"
				m.spinnerFrame = 0
				m.spinnerID++
				ctx, cancel := context.WithCancel(m.ctx)
				m.cancel = cancel
				agent := m.agent
				return m, tea.Batch(spinnerTick(m.spinnerID), func() tea.Msg {
					return completionMsg{err: agent.Compact(ctx, focus), compact: true}
				})
			}
			text := prompt
			if rest, ok := strings.CutPrefix(prompt, "/skill:"); ok {
				var err error
				if text, err = m.skillMessage(rest); err != nil {
					m.addEntry(entry{kind: errorEntry, text: "Error: " + err.Error()})
					m.resetInput()
					return m, nil
				}
			}
			m.addEntry(entry{kind: userEntry, text: prompt})
			m.resetInput()
			m.err = nil
			m.waiting = true
			m.activity = "Thinking…"
			m.spinnerFrame = 0
			m.spinnerID++
			ctx, cancel := context.WithCancel(m.ctx)
			m.cancel = cancel
			send := m.send
			return m, tea.Batch(spinnerTick(m.spinnerID), func() tea.Msg {
				return completionMsg{err: send(ctx, text)}
			})
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *model) runModelCommand(arg string) {
	ids := m.agent.ModelIDs()
	if arg == "" {
		var list []string
		for i, id := range ids {
			marker := "  "
			if id == m.agent.Model() {
				marker = "* "
			}
			list = append(list, fmt.Sprintf("%s%d. %s", marker, i+1, id))
		}
		m.addEntry(entry{kind: systemEntry, text: strings.Join(list, "\n")})
		return
	}
	id := arg
	if n, err := strconv.Atoi(arg); err == nil && n >= 1 && n <= len(ids) {
		id = ids[n-1]
	}
	if err := m.agent.SetModel(id); err != nil {
		m.addEntry(entry{kind: errorEntry, text: "Error: " + err.Error()})
		return
	}
	m.addEntry(entry{kind: systemEntry, text: "Model: " + id})
}

func (m *model) skillMessage(arg string) (string, error) {
	name, args, _ := strings.Cut(arg, " ")
	for _, skill := range m.agent.Skills {
		if skill.Name == name {
			return llm.SkillMessage(skill, strings.TrimSpace(args))
		}
	}
	return "", fmt.Errorf("unknown skill %q", name)
}

func (m *model) runSessionCommand(arg string) {
	if arg == "new" {
		m.agent.NewSession()
		m.reloadView()
		return
	}
	infos, err := m.agent.Sessions()
	if err != nil {
		m.addEntry(entry{kind: errorEntry, text: "Error: " + err.Error()})
		return
	}
	if arg == "" {
		if len(infos) == 0 {
			m.addEntry(entry{kind: systemEntry, text: "No saved sessions"})
			return
		}
		var list []string
		for i, info := range infos {
			marker := "  "
			if info.ID == m.agent.Session.ID {
				marker = "* "
			}
			list = append(list, fmt.Sprintf("%s%d. %s", marker, i+1, info))
		}
		m.addEntry(entry{kind: systemEntry, text: strings.Join(list, "\n")})
		return
	}
	id := arg
	if n, err := strconv.Atoi(arg); err == nil && n >= 1 && n <= len(infos) {
		id = infos[n-1].ID
	}
	if err := m.agent.SwitchSession(id); err != nil {
		m.addEntry(entry{kind: errorEntry, text: "Error: " + err.Error()})
		return
	}
	m.reloadView()
}

func (m *model) reloadView() {
	m.entries = nil
	m.streamingMessage = -1
	m.err = nil
	for _, e := range historyEntries(m.agent.History()) {
		m.addEntry(e)
	}
	m.scroll = 0
	m.addEntry(entry{kind: systemEntry, text: fmt.Sprintf("Session: %s · model %s", m.agent.Session.ID, m.agent.Model())})
}

func (m *model) resetInput() {
	m.input.SetValue("")
	m.scroll = 0
}

func (m model) View() tea.View {
	page := m.pageSize()
	lines := m.transcript()
	end := len(lines) - min(m.scroll, max(0, len(lines)-page))
	start := max(0, end-page)
	visible := append([]string(nil), lines[start:end]...)
	for len(visible) < page {
		visible = append(visible, "")
	}
	if matched := m.input.MatchedSuggestions(); !(len(matched) == 1 && matched[0] == m.input.Value()) {
		n := min(len(matched), 5, page)
		selected := m.input.CurrentSuggestionIndex()
		first := min(max(0, selected-n/2), len(matched)-n)
		// suggestions sit right above the input box, so they take their lines from the transcript
		visible = visible[n:]
		for i := first; i < first+n; i++ {
			line := ansi.Truncate("  "+matched[i], m.width, "…")
			if i == selected {
				visible = append(visible, userStyle.Width(m.width).Render(line))
			} else {
				visible = append(visible, dimStyle.Render(line))
			}
		}
	}

	status := dimStyle.Render("Enter: wyślij · PgUp/PgDn: historia · Ctrl+C: wyjdź")
	if m.waiting {
		status = dimStyle.Render(fmt.Sprintf("%c %s · Esc: przerwij", spinnerFrames[m.spinnerFrame], m.activity))
	} else if m.err != nil {
		status = redStyle.Render(fmt.Sprintf("Błąd: %v", m.err))
	}
	status = ansi.Truncate(strings.ReplaceAll(status, "\n", " "), m.width, "…")
	if m.confirm != nil {
		commandLines := strings.Split(m.confirm.command, "\n")
		if len(commandLines) > 3 {
			commandLines = append(commandLines[:3], "…")
		}
		var confirmLines []string
		for _, line := range commandLines {
			confirmLines = append(confirmLines, ansi.Truncate("$ "+line, m.width, "…"))
		}
		confirmLines = append(confirmLines, ansi.Truncate(redStyle.Render("Uruchomić? [y/n]")+dimStyle.Render(" · Esc: przerwij"), m.width, "…"))
		// the confirmation replaces the one-line status, so it takes its extra lines from the transcript
		visible = visible[min(len(confirmLines)-1, len(visible)-1):]
		status = strings.Join(confirmLines, "\n")
	}

	input := inputBox.Width(m.width).Render(ansi.Truncate(m.input.View(), max(1, m.width-2), ""))
	header := " pi-go · " + m.agent.Model()
	if tokens := m.agent.Tokens(); tokens > 0 {
		header += fmt.Sprintf(" · %.1fk", float64(tokens)/1000)
		if m.agent.ContextWindow > 0 {
			header += fmt.Sprintf("/%.0fk", float64(m.agent.ContextWindow)/1000)
		}
	}
	header = ansi.Truncate(dimStyle.Render(header), m.width, "…")
	v := tea.NewView(header + "\n" + strings.Join(visible, "\n") + "\n" + input + "\n" + status)
	if !m.waiting {
		v.Cursor = tea.NewCursor(1+m.input.Cursor().X, page+2)
	}
	v.AltScreen = true
	return v
}
