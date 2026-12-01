# pigo
Painfully simple Pi inspired agent harness for local models in Go.

## Running
pigo connects to a model server that you start yourself, for example in a separate tmux pane:

```sh
mlx_lm.server --port 8080
```

Then start pigo in another pane:

```sh
go run . -config .pigo/config.json
```


## Tools Used
- `read_file`: Read a text file at a specified path.
- `bash`: Execute Bash commands in the working directory.
- `edit`: Edit existing text files with exact replacements.
- `write_file`: Create or overwrite a text file with given content.
