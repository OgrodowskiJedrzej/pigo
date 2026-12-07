# pigo
Painfully simple Pi inspired agent harness for local models in Go.

## Tools Used
- `read_file`: Read a text file at a specified path.
- `bash`: Execute Bash commands in the working directory.
- `edit`: Edit existing text files with exact replacements.
- `write_file`: Create or overwrite a text file with given content.

## Skills
Skills are loaded at startup from `~/.pigo/skills/<name>/SKILL.md`:

```markdown
---
name: system-check
description: Diagnose disk, memory, CPU, ports and processes on this Mac.
---

Instructions for the model...
```