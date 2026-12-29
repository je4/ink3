package appconfig

import (
	"fmt"
	"io/fs"
	"os"

	"github.com/BurntSushi/toml"
	configutil "github.com/je4/utils/v2/pkg/config"
)

type RevcatConfig struct {
	Endpoint string               `toml:"endpoint"`
	Insecure bool                 `toml:"insecure"`
	Apikey   configutil.EnvString `toml:"apikey"`
}

type Directus struct {
	BaseUrl   string               `toml:"baseurl"`
	Token     configutil.EnvString `toml:"token"`
	CacheTime configutil.Duration  `toml:"cachetime"`
	CatalogID int                  `toml:"catalogid"`
}

type LocaleConfig struct {
	Default   string   `toml:"default"`
	Folder    string   `toml:"folder"`
	Available []string `toml:"available"`
}

// LoadTOMLConfig decodes a TOML config file from fSys/fp (falling back to fallbackFile in the current working directory) into conf.
func LoadTOMLConfig[T any](fSys fs.FS, fp, fallbackFile string, conf *T) error {
	if _, err := fs.Stat(fSys, fp); err != nil {
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("cannot get current working directory: %w", err)
		}
		fSys = os.DirFS(cwd)
		fp = fallbackFile
	}
	data, err := fs.ReadFile(fSys, fp)
	if err != nil {
		return fmt.Errorf("cannot read file [%v] %s: %w", fSys, fp, err)
	}
	if _, err := toml.Decode(string(data), conf); err != nil {
		return fmt.Errorf("error loading config file %v: %w", fp, err)
	}
	return nil
}
