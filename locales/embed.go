// Package locales embeds the translation files shipped with ufwi.
//
// Layout: <language code>/<domain>.json — every JSON file of a language is
// merged into one catalog. See locales/README.md for the file format and how
// to add a new language.
package locales

import "embed"

// FS holds every locales/<lang>/*.json file.
//
//go:embed */*.json
var FS embed.FS
