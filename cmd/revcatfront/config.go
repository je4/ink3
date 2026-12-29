package main

import (
	"fmt"
	"io/fs"
	"net"

	"github.com/je4/ink3/v2/pkg/appconfig"
	"github.com/je4/ink3/v2/pkg/server"
	configutil "github.com/je4/utils/v2/pkg/config"
)

type network struct {
	net.IPNet
}

func (n *network) UnmarshalText(text []byte) error {
	_, net, err := net.ParseCIDR(string(text))
	if err != nil {
		return err
	}
	if net == nil {
		return fmt.Errorf("no network - %s", string(text))
	}
	n.IPNet = *net
	return nil
}

type Network struct {
	Group    string    `toml:"group"`
	Networks []network `toml:"networks"`
}

type RevcatConfig = appconfig.RevcatConfig
type Directus = appconfig.Directus
type LocaleConfig = appconfig.LocaleConfig

type AuthConfig struct {
	User     string `toml:"user"`
	Password string `toml:"password"`
}

type Login struct {
	JWTKey       configutil.EnvString `toml:"jwtkey"`
	JWTAlg       []string             `toml:"jwtalg"`
	LinkTokenExp configutil.Duration  `toml:"linktokenexp"`
	URL          string               `toml:"url"`
	Issuer       string               `toml:"issuer"`
}

type RevCatFrontConfig struct {
	Name                string                  `toml:"name"`
	LocalAddr           string                  `toml:"localaddr"`
	ExternalAddr        string                  `toml:"externaladdr"`
	SearchAddr          string                  `toml:"searchaddr"`
	DetailAddr          string                  `toml:"detailaddr"`
	FacetInclude        []string                `toml:"facetinclude"`
	FacetExclude        []string                `toml:"facetexclude"`
	BaseFilter          string                  `toml:"basefilter"`
	TLSCert             string                  `toml:"tlscert"`
	TLSKey              string                  `toml:"tlskey"`
	ProtoHTTP           bool                    `toml:"protohttp"`
	Auth                []*AuthConfig           `toml:"auth"`
	OpenAIApiKey        configutil.EnvString    `toml:"openaiapikey"`
	Templates           string                  `toml:"templates"`
	StaticFiles         string                  `toml:"staticfiles"`
	PagesFiles          string                  `toml:"pagesfiles"`
	Locale              LocaleConfig            `toml:"locale"`
	LogFile             string                  `toml:"logfile"`
	LogLevel            string                  `toml:"loglevel"`
	Revcat              RevcatConfig            `toml:"revcat"`
	Directus            Directus                `toml:"directus"`
	ZoomOnly            bool                    `toml:"zoomonly"`
	MediaserverBase     string                  `toml:"mediaserverbase"`
	MediaserverTokenExp configutil.Duration     `toml:"mediaservertokenexp"`
	MediaserverKey      configutil.EnvString    `toml:"mediaserverkey"`
	DataDir             string                  `toml:"datadir"`
	Collections         []*server.CollFacetType `toml:"collections"`
	Catalogs            []*server.CollFacetType `toml:"catalogs"`
	Medias              []*server.CollFacetType `toml:"medias"`
	Estates             []*server.CollFacetType `toml:"estates"`
	Topics              []*server.CollFacetType `toml:"topics"`
	FieldMapping        map[string]string       `toml:"fieldmapping"`
	JWTKey              configutil.EnvString    `toml:"jwtkey"`
	JWTAlg              string                  `toml:"jwtalg"`
	Login               Login                   `toml:"login"`
	Locations           []Network               `toml:"locations"`
	Mode                string                  `toml:"mode"`
}

func LoadRevCatFrontConfig(fSys fs.FS, fp string, conf *RevCatFrontConfig) error {
	return appconfig.LoadTOMLConfig(fSys, fp, "revcatfront.toml", conf)
}
