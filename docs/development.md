# Development

Go 1.27.5 with automatic toolchain selection downloads Go 1.28rc1 for this
module. Check `go version` in the checkout. Use these tool versions to
reproduce the local checks.

```sh
GOTOOLCHAIN=go1.28rc1 go install golang.org/x/tools/cmd/goimports@v0.54.0
GOTOOLCHAIN=go1.28rc1 go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
make fmt
make check
make race
make build
./bin/oi --help
```

`make check` checks goimports, runs go vet and executes offline tests.
Some tests need a loopback listener. The Bash tests need a working Bash.
`make vuln` checks the built binary against the Go vulnerability database.
The source scanner currently rejects Go 1.28 RC syntax. Binary analysis
has different coverage from source analysis.

Use `make bench` for allocation and timing samples, `make cover` for test
coverage and `make size` for the stripped executable size. Run
`make build-all` to cross-compile the supported macOS, Linux and Windows
targets into dist. Cross-compilation alone does not test runtime behavior.

Use the [Emacs commit format](https://github.com/emacs-mirror/emacs/blob/master/CONTRIBUTE).
Keep subjects near 50 characters. For example,

```text
Resume a conversation by ID prefix

* internal/session/store.go (Get): Reject ambiguous prefixes.
* docs/cli.md: Explain how to resume a session.
```
