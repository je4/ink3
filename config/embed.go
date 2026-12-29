// Package config embeds default configuration and localization files used when
// external files are not provided at runtime.
package config

import (
	"embed"
)

// ConfigFS contains the embedded default TOML configuration (revcatfront.toml)
// and active i18n message catalogs for German, Italian, English, and French.
//
//go:embed revcatfront.toml active.de.toml active.it.toml active.en.toml active.fr.toml
var ConfigFS embed.FS
