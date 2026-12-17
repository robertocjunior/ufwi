# Translations

Each directory is a language, named with its language tag (`en`, `pt-BR`, `es`, `zh-Hant`, …).
All JSON files in a directory are merged into one catalog; they are split by area only for
maintainability (`core.json`, `ufw.json`, `config.json`, `update.json`, `cli.json`, `meta.json`).

## File format

Each file is a flat JSON object. A value is either a string or a plural object:

```json
{
  "menu.open": "Open",
  "status.items_copied": {
    "one": "{count} item copied",
    "other": "{count} items copied"
  }
}
```

- `{name}` placeholders are replaced at runtime and must be kept unchanged.
- Plural objects require `other`; `one` and `zero` are optional.
- `meta.name` is the language name displayed in the settings panel.

## Adding a language

1. Copy `locales/en` to `locales/<tag>` and translate the values (never the keys).
2. Run `go test ./internal/i18n/`. The test fails if any key or placeholder differs from English.
3. Open a pull request.

## Local translations without rebuilding

ufwi also reads `~/.config/ufwi/locales/<tag>/*.json` at startup. Files there add new languages
or override individual keys of the built-in ones. Select the language with `ufwi --config`.
