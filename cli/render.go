package cli

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

const (
	codeMargin     = "  "
	codeBackground = "\x1b[48;5;236m"
	ansiReset      = "\x1b[0m"
	writePreview   = 10
	editPreview    = 10
	bashPreview    = 5
	errorPreview   = 3
)

var (
	boldStyle  = lipgloss.NewStyle().Bold(true)
	redStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	greenStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	dimStyle   = lipgloss.NewStyle().Faint(true)
)

func expandTabs(s string) string {
	return strings.ReplaceAll(s, "\t", "    ")
}

func highlight(code string, lexer chroma.Lexer) []string {
	code = expandTabs(code)
	if lexer == nil {
		lexer = lexers.Analyse(code)
	}
	if lexer == nil {
		lexer = lexers.Fallback
	}
	tokens, err := chroma.Coalesce(lexer).Tokenise(nil, code)
	if err != nil {
		return strings.Split(code, "\n")
	}
	var buf bytes.Buffer
	if err := formatters.Get("terminal256").Format(&buf, styles.Get("monokai"), tokens); err != nil {
		return strings.Split(code, "\n")
	}
	return strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
}

func codeBlock(code, lang string, width int) []string {
	var lexer chroma.Lexer
	if lang != "" {
		lexer = lexers.Get(lang)
	}
	inner := max(1, width-len(codeMargin)-2)
	var out []string
	for _, line := range highlight(code, lexer) {
		for _, piece := range strings.Split(ansi.Hardwrap(line, inner, true), "\n") {
			padding := strings.Repeat(" ", max(0, inner-ansi.StringWidth(piece)))
			piece = strings.ReplaceAll(piece, ansiReset, ansiReset+codeBackground)
			out = append(out, codeMargin+codeBackground+" "+piece+padding+" "+ansiReset)
		}
	}
	return out
}

func renderMarkdown(text string, width int) []string {
	var out, code []string
	inCode := false
	lang := ""
	flush := func() {
		if len(code) > 0 {
			out = append(out, codeBlock(strings.Join(code, "\n"), lang, width)...)
		}
		code = nil
	}
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case !inCode && strings.HasPrefix(trimmed, "```"):
			inCode = true
			lang = strings.TrimPrefix(trimmed, "```")
			if fields := strings.Fields(lang); len(fields) > 0 {
				lang = fields[0]
			}
		case inCode && trimmed == "```":
			flush()
			inCode = false
		case inCode:
			code = append(code, line)
		default:
			out = append(out, strings.Split(ansi.Wrap(expandTabs(line), max(1, width), ""), "\n")...)
		}
	}
	if inCode {
		flush()
	}
	for len(out) > 0 && strings.TrimSpace(ansi.Strip(out[len(out)-1])) == "" {
		out = out[:len(out)-1]
	}
	return out
}

type toolArgs struct {
	Command string `json:"command"`
	Path    string `json:"path"`
	Content string `json:"content"`
	Edits   []struct {
		OldText string `json:"oldText"`
		NewText string `json:"newText"`
	} `json:"edits"`
}

func sanitize(s string) string {
	return ansi.Strip(strings.ReplaceAll(s, "\r", ""))
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

func milliseconds(d time.Duration) string {
	return fmt.Sprintf("%.1f ms", d.Seconds()*1000)
}

func renderTool(e entry, width int) []string {
	var args toolArgs
	json.Unmarshal([]byte(e.arguments), &args, json.MatchCaseInsensitiveNames(true))
	args.Command = sanitize(args.Command)
	args.Path = sanitize(args.Path)
	args.Content = sanitize(args.Content)
	for i := range args.Edits {
		args.Edits[i].OldText = sanitize(args.Edits[i].OldText)
		args.Edits[i].NewText = sanitize(args.Edits[i].NewText)
	}

	title, arg := e.name, strings.Join(strings.Fields(sanitize(e.arguments)), " ")
	switch e.name {
	case "bash":
		title, arg = "Bash", strings.SplitN(args.Command, "\n", 2)[0]
	case "read_file":
		title, arg = "Read", args.Path
	case "edit":
		title, arg = "Edit", args.Path
	case "write_file":
		title, arg = "Write", args.Path
	}
	arg = ansi.Truncate(arg, max(1, width-len(title)-5), "…")
	out := []string{"⏺ " + boldStyle.Render(title) + "(" + arg + ")"}
	if !e.done {
		return out
	}

	var result []string
	output := splitLines(sanitize(e.output))
	switch {
	case e.isError:
		for _, line := range output[:min(errorPreview, len(output))] {
			result = append(result, redStyle.Render(line))
		}
		if len(output) > errorPreview {
			result = append(result, dimStyle.Render(fmt.Sprintf("… +%d lines", len(output)-errorPreview)))
		}
	case e.name == "edit":
		var diff []string
		for _, edit := range args.Edits {
			for _, line := range strings.Split(edit.OldText, "\n") {
				diff = append(diff, redStyle.Render("- "+line))
			}
			for _, line := range strings.Split(edit.NewText, "\n") {
				diff = append(diff, greenStyle.Render("+ "+line))
			}
		}
		result = diff[:min(editPreview, len(diff))]
		if len(diff) > editPreview {
			result = append(result, dimStyle.Render(fmt.Sprintf("… +%d lines", len(diff)-editPreview)))
		}
	case e.name == "write_file":
		lines := splitLines(args.Content)
		shown := min(writePreview, len(lines))
		result = highlight(strings.Join(lines[:shown], "\n"), lexers.Match(args.Path))
		if len(lines) > shown {
			result = append(result, dimStyle.Render(fmt.Sprintf("… +%d lines", len(lines)-shown)))
		}
	case e.name == "bash":
		shown := min(bashPreview, len(output))
		for _, line := range output[len(output)-shown:] {
			result = append(result, expandTabs(line))
		}
		if len(output) > shown {
			result = append(result, dimStyle.Render(fmt.Sprintf("… +%d lines", len(output)-shown)))
		}
		if len(result) == 0 {
			result = []string{dimStyle.Render("(no output)")}
		}
	case e.name == "read_file":
		result = []string{fmt.Sprintf("%d lines · %s", len(output), milliseconds(e.duration))}
	default:
		result = []string{milliseconds(e.duration)}
	}

	for i, line := range result {
		prefix := "    "
		if i == 0 {
			prefix = "  ⎿ "
		}
		out = append(out, prefix+ansi.Truncate(expandTabs(line), max(1, width-4), "…"))
	}
	return out
}
