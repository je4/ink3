// Package main implements the encrypted local mediaserver caching proxy and
// pre-warming CLI utility.
package main

import (
	"io/fs"

	"github.com/je4/ink3/v2/pkg/appconfig"
)

// RevcatConfig aliases appconfig.RevcatConfig for TOML decoding.
type RevcatConfig = appconfig.RevcatConfig

// Directus aliases appconfig.Directus for TOML decoding.
type Directus = appconfig.Directus

// LocaleConfig aliases appconfig.LocaleConfig for TOML decoding.
type LocaleConfig = appconfig.LocaleConfig

// MediaServerConfig configures the local HTTPS cache server listener, TLS
// certificates, and on-disk cache base directory.
type MediaServerConfig struct {
	LocalAddr    string `toml:"localaddr"`
	ExternalAddr string `toml:"externaladdr"`
	TLSCert      string `toml:"tlscert"`
	TLSKey       string `toml:"tlskey"`
	BaseDir      string `toml:"basedir"`
}

// RevCatFrontConfig defines the subset of frontend TOML configuration used by
// mediaservercache for cache initialization and serving.
type RevCatFrontConfig struct {
	LocalAddr    string `toml:"localaddr"`
	ExternalAddr string `toml:"externaladdr"`
	SearchAddr   string `toml:"searchaddr"`
	DetailAddr   string `toml:"detailaddr"`
	TLSCert      string `toml:"tlscert"`
	TLSKey       string `toml:"tlskey"`

	Templates       string `toml:"templates"`
	StaticFiles     string `toml:"staticfiles"`
	MediaserverBase string `toml:"mediaserverbase"`

	MediaServer MediaServerConfig `toml:"mediaserver"`
	Locale      LocaleConfig      `toml:"locale"`

	LogFile  string `toml:"logfile"`
	LogLevel string `toml:"loglevel"`

	Revcat RevcatConfig `toml:"revcat"`

	Directus Directus `toml:"directus"`

	DataDir string `toml:"datadir"`
}

// LoadRevCatFrontConfig loads TOML configuration from fSys/fp into conf,
// falling back to revcatfront.toml in the current working directory.
func LoadRevCatFrontConfig(fSys fs.FS, fp string, conf *RevCatFrontConfig) error {
	return appconfig.LoadTOMLConfig(fSys, fp, "revcatfront.toml", conf)
}
