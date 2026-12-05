package tools

import (
	"encoding/json/v2"
	"path/filepath"
	"slices"
	"strings"
)

var readOnlyCommands = []string{
	"ls", "cat", "head", "tail", "wc", "grep", "rg", "find", "stat", "file", "du", "df",
	"ps", "pgrep", "lsof", "top", "vm_stat", "sysctl", "uname", "sw_vers", "system_profiler",
	"which", "whoami", "id", "date", "pwd", "echo", "printf", "env", "printenv",
	"sort", "uniq", "cut", "tr", "awk", "sed", "jq", "diff",
	"ifconfig", "netstat", "scutil", "networksetup", "uptime", "git", "brew",
}

var readOnlySubcommands = map[string][]string{
	"git":  {"status", "log", "diff", "show", "rev-parse"},
	"brew": {"list", "info", "search", "outdated", "config"},
}

// NeedsConfirmation reports whether a tool call should be approved by the user.
func NeedsConfirmation(name, arguments string) bool {
	if name != "bash" {
		return false
	}
	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal([]byte(arguments), &args, json.MatchCaseInsensitiveNames(true)); err != nil {
		return true
	}

	command := args.Command
	for _, s := range []string{"2>&1", "&>/dev/null", "2>/dev/null", ">/dev/null"} {
		command = strings.ReplaceAll(command, s, "")
	}
	for _, s := range []string{"$(", "`", "<(", ">"} {
		if strings.Contains(command, s) {
			return true
		}
	}

	// "&" also splits background jobs ("ls & rm x"); "&&" and "||" fall out of it.
	segments := strings.FieldsFunc(command, func(r rune) bool {
		return r == '|' || r == '&' || r == ';' || r == '\n'
	})
	for _, segment := range segments {
		words := strings.Fields(segment)
		for len(words) > 0 && isAssignment(words[0]) {
			words = words[1:]
		}
		if len(words) == 0 {
			continue
		}
		if !readOnlyWords(filepath.Base(words[0]), words[1:]) {
			return true
		}
	}
	return false
}

func readOnlyWords(program string, args []string) bool {
	if !slices.Contains(readOnlyCommands, program) {
		return false
	}
	if subcommands, ok := readOnlySubcommands[program]; ok {
		if len(args) == 0 || !slices.Contains(subcommands, args[0]) {
			return false
		}
	}
	switch program {
	case "env":
		return len(args) == 0
	case "awk":
		joined := strings.Join(args, " ")
		return !strings.Contains(joined, "system(") && !strings.Contains(joined, "getline")
	case "top":
		return slices.Contains(args, "-l")
	case "uniq":
		// a second operand is the output file
		operands := 0
		for _, arg := range args {
			if !strings.HasPrefix(arg, "-") {
				operands++
			}
		}
		return operands < 2
	}
	for _, arg := range args {
		switch program {
		case "git":
			if strings.HasPrefix(arg, "--output") {
				return false
			}
		case "sort":
			if strings.HasPrefix(arg, "-o") || strings.HasPrefix(arg, "--output") {
				return false
			}
		case "find":
			if slices.Contains([]string{"-delete", "-exec", "-execdir", "-ok", "-okdir"}, arg) {
				return false
			}
		case "sed":
			if strings.HasPrefix(arg, "-i") || arg == "--in-place" {
				return false
			}
		}
	}
	return true
}

func isAssignment(word string) bool {
	name, _, ok := strings.Cut(word, "=")
	if !ok || name == "" {
		return false
	}
	for i, r := range name {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
