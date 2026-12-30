// Command zoomimage queries the RevCat GraphQL API for catalog entries matching
// the configured base filter, downloads resized thumbnails from the configured
// Mediaserver, and builds a shuffled PNG collage along with JSON, JSONL, and
// signature index files.
package main

import (
	"io/fs"

	"github.com/je4/ink3/v2/pkg/appconfig"
)

// RevcatConfig aliases appconfig.RevcatConfig for TOML decoding.
type RevcatConfig = appconfig.RevcatConfig

// ZoomImageConfig defines the subset of revcatfront TOML configuration used by
// zoomimage.
type ZoomImageConfig struct {
	LogFile         string       `toml:"logfile"`
	LogLevel        string       `toml:"loglevel"`
	DataDir         string       `toml:"datadir"`
	MediaserverBase string       `toml:"mediaserverbase"`
	BaseFilter      string       `toml:"basefilter"`
	Revcat          RevcatConfig `toml:"revcat"`
}

// LoadZoomImageConfig loads TOML configuration from fSys/fp into conf, falling
// back to revcatfront.toml in the current working directory.
func LoadZoomImageConfig(fSys fs.FS, fp string, conf *ZoomImageConfig) error {
	return appconfig.LoadTOMLConfig(fSys, fp, "revcatfront.toml", conf)
}
