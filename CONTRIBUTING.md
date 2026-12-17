# Contributing

Contributions are welcome through issues and pull requests.

## Development setup

```sh
git clone https://github.com/robertocjunior/ufwi && cd ufwi
go test ./...
go build -o ufwi .
```

Go 1.26 or later is required. The project has no cgo dependencies.

## Guidelines

- Run `gofmt`, `go vet ./...` and `go test ./...` before submitting; CI enforces all three.
- Add tests for new behavior. UI tests drive the model with key and mouse messages against an
  in-memory backend; see `internal/rules/rules_test.go`. Tests must never run the real ufw.
- Never write user-visible text directly in Go code. Add a key to the relevant file in
  `locales/en/` and `locales/pt-BR/` and use `i18n.T` or `i18n.N`.
- Keep code comments and documentation in English.
- Never pass user input to ufw without validation, never use a shell, and keep every change behind
  a confirmation. See [SECURITY.md](SECURITY.md).

## Translations

See [locales/README.md](locales/README.md).

## Releases

Update `CHANGELOG.md`, then push an annotated version tag:

```sh
git tag -a v0.2.0 -m "ufwi v0.2.0"
git push origin v0.2.0
```

The release workflow runs the tests, builds `linux/amd64` and `linux/arm64` binaries, signs the
artifacts and publishes the release. See [docs/RELEASING.md](docs/RELEASING.md) for the full
release process.

## License

By contributing, you agree that your contributions are licensed under the
[AGPL-3.0](LICENSE).
