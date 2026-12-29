package main

import (
	"io/fs"

	"github.com/je4/ink3/v2/pkg/appconfig"
)

type RevcatConfig = appconfig.RevcatConfig
type Directus = appconfig.Directus
type LocaleConfig = appconfig.LocaleConfig

type MediaServerConfig struct {
	LocalAddr    string `toml:"localaddr"`
	ExternalAddr string `toml:"externaladdr"`
	TLSCert      string `toml:"tlscert"`
	TLSKey       string `toml:"tlskey"`
	BaseDir      string `toml:"basedir"`
}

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

func LoadRevCatFrontConfig(fSys fs.FS, fp string, conf *RevCatFrontConfig) error {
	return appconfig.LoadTOMLConfig(fSys, fp, "revcatfront.toml", conf)
}
