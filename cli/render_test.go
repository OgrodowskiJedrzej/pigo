package cli

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func plain(lines []string) string {
	return ansi.Strip(strings.Join(lines, "\n"))
}

func TestRenderMarkdownKeepsProseAndCode(t *testing.T) {
	text := "Here is some code:\n```go\nfunc main() {\n\tprintln(\"hi\")\n}\n```\nDone."
	got := plain(renderMarkdown(text, 60))
	for _, want := range []string{"Here is some code:", "func main() {", `println("hi")`, "Done."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "```") {
		t.Errorf("fence not removed:\n%s", got)
	}
}

func TestRenderMarkdownUnterminatedFenceIsCode(t *testing.T) {
	lines := renderMarkdown("intro\n```python\nx = 1", 40)
	if len(lines) != 2 {
		t.Fatalf("got %d lines: %q", len(lines), lines)
	}
	if !strings.Contains(lines[1], "\x1b[48;5;") || !strings.Contains(ansi.Strip(lines[1]), "x = 1") {
		t.Errorf("remainder not rendered as code block: %q", lines[1])
	}
	if strings.Contains(lines[0], "\x1b[48;5;") {
		t.Errorf("prose rendered with code background: %q", lines[0])
	}
}

func TestRenderMarkdownLinesFitWidth(t *testing.T) {
	long := strings.Repeat("word ", 30) + strings.Repeat("x", 100)
	text := long + "\n```\n" + strings.Repeat("y", 150) + "\n```"
	for _, line := range renderMarkdown(text, 40) {
		if w := ansi.StringWidth(line); w > 40 {
			t.Errorf("line width %d > 40: %q", w, ansi.Strip(line))
		}
	}
}

func TestRenderToolLinesFitWidthAndShowResult(t *testing.T) {
	long := strings.Repeat("z", 200)
	bashOutput := "1\n2\n3\n4\n5\n6\n7\n" + long
	cases := []entry{
		{name: "bash", arguments: `{"command":"echo ` + long + `"}`, output: bashOutput, done: true},
		{name: "edit", arguments: `{"path":"a.go","edits":[{"oldText":"old ` + long + `","newText":"new"}]}`, done: true},
		{name: "write_file", arguments: `{"path":"a.go","content":"package a\n` + strings.Repeat("// c\n", 20) + `"}`, done: true},
		{name: "read_file", arguments: `{"path":"a.go"}`, output: "a\nb\nc\n", done: true},
		{name: "bash", arguments: `{"command":"false"}`, output: "boom", isError: true, done: true},
	}
	for _, e := range cases {
		lines := renderTool(e, 50)
		for _, line := range lines {
			if w := ansi.StringWidth(line); w > 50 {
				t.Errorf("%s: line width %d > 50: %q", e.name, w, ansi.Strip(line))
			}
		}
	}
	read := plain(renderTool(cases[3], 50))
	if !strings.Contains(read, "Read(a.go)") || !strings.Contains(read, "3 lines") {
		t.Errorf("unexpected read rendering:\n%s", read)
	}
	edit := plain(renderTool(cases[1], 50))
	if !strings.Contains(edit, "- old") || !strings.Contains(edit, "+ new") {
		t.Errorf("unexpected edit rendering:\n%s", edit)
	}
}
