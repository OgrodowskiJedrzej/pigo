package llm

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type Skill struct {
	Name                   string
	Description            string
	Path                   string
	DisableModelInvocation bool
}

func LoadSkills(dir string) ([]Skill, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, err
	}

	var skills []Skill
	for _, e := range entries {
		path := filepath.Join(dir, e.Name(), "SKILL.md")
		data, err := os.ReadFile(path)
		if err != nil {
			// no skill in catalog
			continue
		}
		meta := parseFrontmatter(string(data))
		if meta["name"] == "" || meta["description"] == "" {
			fmt.Fprintf(os.Stderr, "skipping skill %s: missing name or description\n", path)
			continue
		}
		skills = append(skills, Skill{
			Name:                   meta["name"],
			Description:            meta["description"],
			Path:                   path,
			DisableModelInvocation: meta["disable-model-invocation"] == "true",
		})
	}
	return skills, nil
}

func parseFrontmatter(text string) map[string]string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return nil
	}
	block, _, ok := strings.Cut(rest, "\n---")
	if !ok {
		return nil
	}
	meta := map[string]string{}
	for _, line := range strings.Split(block, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		meta[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), `"'`)
	}
	return meta
}

func skillsPrompt(skills []Skill) string {
	var b strings.Builder
	for _, s := range skills {
		if s.DisableModelInvocation {
			continue
		}
		fmt.Fprintf(&b, "<skill>\n<name>%s</name>\n<description>%s</description>\n<location>%s</location>\n</skill>\n", s.Name, s.Description, s.Path)
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n\nSkills:\nThe following skills provide specialized instructions for specific tasks. When a task matches a skill's description, read its SKILL.md with read_file before acting and follow it. Resolve relative paths in a skill against the skill's directory.\n<available_skills>\n" + b.String() + "</available_skills>"
}

func SkillMessage(skill Skill, args string) (string, error) {
	data, err := os.ReadFile(skill.Path)
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf("<skill name=%q location=%q>\n%s\n</skill>", skill.Name, skill.Path, data)
	if args != "" {
		text += "\n\n" + args
	}
	return text, nil
}
