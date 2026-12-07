package llm

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type Session struct {
	ID      string
	path    string
	cwd     string
	model   string
	entries []entry  // everything except the header
	file    *os.File // nil until the first write
	err     error    // first disk write error
}

type entry struct {
	Type    string   `json:"type"`
	TS      string   `json:"ts"`
	ID      string   `json:"id,omitempty"`      // header
	CWD     string   `json:"cwd,omitempty"`     // header
	Version int      `json:"version,omitzero"`  // header
	Model   string   `json:"model,omitempty"`   // header, model_change
	Message *Message `json:"message,omitempty"` // message

	Summary   string `json:"summary,omitempty"`  // compaction
	FirstKept int    `json:"firstKept,omitzero"` // compaction: index of the first kept message among all messages
}

type SessionInfo struct {
	ID          string
	Path        string
	Created     time.Time
	Turns       int
	FirstPrompt string
}

func (i SessionInfo) String() string {
	return fmt.Sprintf("%s  %s  %d turns  %s", i.ID, i.Created.Local().Format("2006-01-02 15:04"), i.Turns, i.FirstPrompt)
}

// BuildSessionDir returns ~/.pigo/sessions/<cwd> and creates it
func BuildSessionDir(cwd string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	name := strings.ToLower(strings.ReplaceAll(cwd, string(filepath.Separator), "-"))
	dir := filepath.Join(home, ".pigo", "sessions", strings.TrimLeft(name, "-"))
	return dir, os.MkdirAll(dir, 0o700)
}

func NewSession(dir, cwd, model string) *Session {
	suffix := make([]byte, 3)
	rand.Read(suffix)
	id := time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(suffix)
	return &Session{ID: id, path: filepath.Join(dir, id+".jsonl"), cwd: cwd, model: model}
}

func (s *Session) Append(m Message) {
	s.add(entry{Type: "message", Message: &m})
}

func (s *Session) ChangeModel(model string) {
	s.model = model
	s.add(entry{Type: "model_change", Model: model})
}

func (s *Session) Compact(summary string, firstKept int) {
	s.add(entry{Type: "compaction", Summary: summary, FirstKept: firstKept})
}

func (s *Session) Messages() []Message {
	messages, compaction, firstKept := s.allMessages()
	if compaction == nil {
		return messages
	}
	summary := Message{Role: "user", Content: "[Summary of earlier conversation]\n" + compaction.Summary}
	return append([]Message{summary}, messages[firstKept:]...)
}

func (s *Session) allMessages() (messages []Message, compaction *entry, firstKept int) {
	for i, e := range s.entries {
		switch e.Type {
		case "message":
			messages = append(messages, *e.Message)
		case "compaction":
			compaction = &s.entries[i]
		}
	}
	if compaction != nil {
		firstKept = min(max(compaction.FirstKept, 0), len(messages))
	}
	return messages, compaction, firstKept
}

// History returns every message with each compaction shown in place under the pseudo-role "compaction".
func (s *Session) History() []Message {
	var messages []Message
	for _, e := range s.entries {
		switch e.Type {
		case "message":
			messages = append(messages, *e.Message)
		case "compaction":
			messages = append(messages, Message{Role: "compaction", Content: e.Summary})
		}
	}
	return messages
}

func (s *Session) dir() string {
	return filepath.Dir(s.path)
}

func (s *Session) Model() string {
	return s.model
}

func (s *Session) Close() error {
	if s.file == nil {
		return nil
	}
	return s.file.Close()
}

func (s *Session) add(e entry) {
	e.TS = time.Now().UTC().Format(time.RFC3339)
	s.entries = append(s.entries, e)
	if s.err != nil {
		return
	}
	if s.file != nil {
		s.err = s.write(e)
		return
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		s.err = err
		return
	}
	s.file = f
	header := entry{Type: "session", TS: e.TS, ID: s.ID, CWD: s.cwd, Version: 1, Model: s.model}
	s.err = s.write(append([]entry{header}, s.entries...)...)
}

func (s *Session) write(entries ...entry) error {
	var buf []byte
	for _, e := range entries {
		line, err := json.Marshal(e, jsontext.AllowInvalidUTF8(true))
		if err != nil {
			return err
		}
		buf = append(append(buf, line...), '\n')
	}
	if _, err := s.file.Write(buf); err != nil {
		return err
	}
	return s.file.Sync()
}

func readSession(path string) (header entry, entries []entry, err error) {
	f, err := os.Open(path)
	if err != nil {
		return header, nil, err
	}
	defer f.Close()

	reader := bufio.NewReader(f)
	for lineNo := 1; ; lineNo++ {
		line, readErr := reader.ReadBytes('\n')
		if readErr != nil && readErr != io.EOF {
			return header, nil, readErr
		}
		var e entry
		if len(line) > 0 && json.Unmarshal(line, &e, jsontext.AllowInvalidUTF8(true)) == nil {
			if lineNo == 1 {
				header = e
			} else if e.Type != "message" || e.Message != nil {
				entries = append(entries, e)
			}
		}
		if readErr == io.EOF {
			break
		}
	}
	if header.Type != "session" {
		return header, nil, fmt.Errorf("%s: missing session header", path)
	}
	return header, entries, nil
}

func LoadSession(path string) (*Session, error) {
	header, entries, err := readSession(path)
	if err != nil {
		return nil, err
	}
	s := &Session{ID: header.ID, path: path, cwd: header.CWD, model: header.Model, entries: entries}
	for _, e := range entries {
		if e.Type == "model_change" {
			s.model = e.Model
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	s.file = f
	return s, nil
}

func ListSessions(dir string) ([]SessionInfo, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return nil, err
	}
	var infos []SessionInfo
	for _, path := range paths {
		header, entries, err := readSession(path)
		if err != nil {
			continue
		}
		created, _ := time.Parse(time.RFC3339, header.TS)
		info := SessionInfo{ID: header.ID, Path: path, Created: created}
		for _, e := range entries {
			if e.Type != "message" || e.Message.Role != "user" {
				continue
			}
			if info.Turns == 0 {
				info.FirstPrompt = firstLine(e.Message.Content, 60)
			}
			info.Turns++
		}
		infos = append(infos, info)
	}
	slices.SortFunc(infos, func(a, b SessionInfo) int { return strings.Compare(b.ID, a.ID) })
	return infos, nil
}

func firstLine(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return text
}

func FindSession(dir, id string) { /* TODO */ }
