package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/OgrodowskiJedrzej/pigo/llm"
	"github.com/charmbracelet/x/ansi"
)

func testModel(t *testing.T) model {
	agent := &llm.Agent{
		Models:  map[string]map[string]any{"alpha": nil, "beta": nil},
		Request: llm.Request{Model: "alpha"},
		Session: llm.NewSession(t.TempDir(), "", "alpha"),
	}
	t.Cleanup(func() { agent.Session.Close() })
	m := initialModel(nil)
	m.agent = agent
	m.input.SetSuggestions(commandSuggestions(agent.ModelIDs(), agent.Skills))
	return m
}

func press(m model, keys ...tea.KeyPressMsg) model {
	for _, k := range keys {
		next, _ := m.Update(k)
		m = next.(model)
	}
	return m
}

func typeText(m model, text string) model {
	for _, r := range text {
		m = press(m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

var (
	enter = tea.KeyPressMsg{Code: tea.KeyEnter}
	down  = tea.KeyPressMsg{Code: tea.KeyDown}
	tab   = tea.KeyPressMsg{Code: tea.KeyTab}
)

func TestTypingCommandPrefixSuggestsCommandAndModels(t *testing.T) {
	m := typeText(testModel(t), "/mod")
	got := m.input.MatchedSuggestions()
	for _, want := range []string{"/model", "/model alpha", "/model beta"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing suggestion %q in %q", want, got)
		}
	}
	if slices.Contains(got, "/session") {
		t.Errorf("unexpected /session in %q", got)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "/model beta") {
		t.Errorf("suggestions not rendered:\n%s", view)
	}
}

func TestEnterOnCommandSuggestionCompletesWithoutRunning(t *testing.T) {
	m := press(typeText(testModel(t), "/mod"), enter)
	if got := m.input.Value(); got != "/model " {
		t.Errorf("value = %q, want %q", got, "/model ")
	}
	if len(m.entries) != 0 {
		t.Errorf("command ran: %d entries", len(m.entries))
	}
}

func TestSelectingModelSuggestionSwitchesModel(t *testing.T) {
	for name, keys := range map[string][]tea.KeyPressMsg{
		"tab then enter": {down, tab, enter},
	} {
		t.Run(name, func(t *testing.T) {
			m := press(typeText(testModel(t), "/model "), keys...)
			if got := m.agent.Model(); got != "beta" {
				t.Errorf("model = %q, want beta", got)
			}
			if got := m.input.Value(); got != "" {
				t.Errorf("input not reset: %q", got)
			}
		})
	}
}

func TestEnterOnBareModelCommandListsModels(t *testing.T) {
	for _, text := range []string{"/model ", "/model"} {
		t.Run(text, func(t *testing.T) {
			m := press(typeText(testModel(t), text), enter)
			if got := m.agent.Model(); got != "alpha" {
				t.Errorf("model = %q, want alpha", got)
			}
			if len(m.entries) != 1 || m.entries[0].kind != systemEntry ||
				!strings.Contains(m.entries[0].text, "alpha") || !strings.Contains(m.entries[0].text, "beta") {
				t.Errorf("model list not shown: %+v", m.entries)
			}
		})
	}
}

func TestEnterOnPartialModelNameAcceptsSuggestion(t *testing.T) {
	m := press(typeText(testModel(t), "/model b"), enter)
	if got := m.agent.Model(); got != "beta" {
		t.Errorf("model = %q, want beta", got)
	}
}

func TestScrollKeysDoNotEditInput(t *testing.T) {
	m := typeText(testModel(t), "hello")
	m = press(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if got := m.input.Value(); got != "hello" {
		t.Errorf("value = %q, want hello", got)
	}
}

func TestSkillCommandShowsTypedTextAndSendsSkill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "SKILL.md")
	if err := os.WriteFile(path, []byte("---\nname: demo\ndescription: d\n---\nDemo body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := testModel(t)
	m.agent.Skills = []llm.Skill{{Name: "demo", Description: "d", Path: path}}
	var sent string
	m.send = func(ctx context.Context, text string) error {
		sent = text
		return nil
	}
	m.ctx = context.Background()

	next, cmd := typeText(m, "/skill:demo fix the bug").Update(enter)
	m = next.(model)
	if len(m.entries) != 1 || m.entries[0].kind != userEntry || m.entries[0].text != "/skill:demo fix the bug" {
		t.Fatalf("entries = %+v", m.entries)
	}
	if !m.waiting {
		t.Error("not waiting after skill prompt")
	}
	cmds := cmd().(tea.BatchMsg)
	cmds[len(cmds)-1]()
	if !strings.Contains(sent, "Demo body") || !strings.Contains(sent, "fix the bug") {
		t.Errorf("sent = %q", sent)
	}
}

func TestUnknownSkillShowsError(t *testing.T) {
	m := press(typeText(testModel(t), "/skill:nope args"), enter)
	if m.waiting {
		t.Error("waiting after unknown skill")
	}
	if len(m.entries) != 1 || m.entries[0].kind != errorEntry || !strings.Contains(m.entries[0].text, `unknown skill "nope"`) {
		t.Errorf("entries = %+v", m.entries)
	}
	if got := m.input.Value(); got != "" {
		t.Errorf("input not reset: %q", got)
	}
}

func TestCompactionEndEvent(t *testing.T) {
	for name, tc := range map[string]struct {
		event llm.AgentEvent
		kind  entryKind
		text  string
	}{
		"success": {llm.AgentEvent{Type: llm.CompactionEnd}, systemEntry, "Skompaktowano kontekst"},
		"error":   {llm.AgentEvent{Type: llm.CompactionEnd, IsError: true, Output: "boom"}, errorEntry, "boom"},
	} {
		t.Run(name, func(t *testing.T) {
			m := testModel(t)
			m.waiting = true
			next, _ := m.Update(tc.event)
			m = next.(model)
			last := m.entries[len(m.entries)-1]
			if last.kind != tc.kind || !strings.Contains(last.text, tc.text) {
				t.Errorf("last entry = %+v", last)
			}
			if !m.waiting {
				t.Error("waiting changed")
			}
		})
	}
}
