# pigo
Painfully simple Pi inspired agent harness for local models in Go.

## Install
```sh
go install github.com/OgrodowskiJedrzej/pigo@latest
```

Or download a prebuilt binary (linux/darwin, amd64/arm64) from [Releases](https://github.com/OgrodowskiJedrzej/pigo/releases). On macOS, a binary downloaded through a browser is quarantined; clear it with:

```sh
xattr -d com.apple.quarantine pigo-darwin-arm64
```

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

## Development
Git hooks are managed by [lefthook](https://github.com/evilmartians/lefthook) (`lefthook.yml`). Install it and enable the hooks once per clone:

```sh
brew install lefthook
lefthook install
```

- `pre-commit`: formats staged Go files with `gofmt` and runs `go vet ./...`.
- `pre-push`: runs `go test ./...`.

CI (`.github/workflows/ci.yml`) runs the same checks plus `go test -race` and `go mod tidy -diff` on every pull request and push to `main`.

## Releasing
Push a version tag; `.github/workflows/release.yml` builds the binaries and publishes a GitHub Release with checksums:

```sh
git tag v0.1.0
git push origin v0.1.0
```
