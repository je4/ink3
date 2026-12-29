// Package main implements the revcatfront HTTPS/HTTP web frontend server.
package main

import (
	"fmt"
	"io/fs"
	"net"

	"github.com/je4/ink3/v2/pkg/appconfig"
	"github.com/je4/ink3/v2/pkg/server"
	configutil "github.com/je4/utils/v2/pkg/config"
)

// network wraps net.IPNet so CIDR strings can be unmarshaled directly from TOML.
type network struct {
	net.IPNet
}

// UnmarshalText parses a CIDR notation string into the embedded net.IPNet.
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

// Network maps a logical ACL location group name to one or more CIDR ranges.
type Network struct {
	Group    string    `toml:"group"`
	Networks []network `toml:"networks"`
}

// RevcatConfig aliases appconfig.RevcatConfig for TOML decoding.
type RevcatConfig = appconfig.RevcatConfig

// Directus aliases appconfig.Directus for TOML decoding.
type Directus = appconfig.Directus

// LocaleConfig aliases appconfig.LocaleConfig for TOML decoding.
type LocaleConfig = appconfig.LocaleConfig

// AuthConfig defines an HTTP Basic Auth credential pair.
type AuthConfig struct {
	User     string `toml:"user"`
	Password string `toml:"password"`
}

// Login configures external SSO/OIDC login redirection and JWT verification.
type Login struct {
	JWTKey       configutil.EnvString `toml:"jwtkey"`
	JWTAlg       []string             `toml:"jwtalg"`
	LinkTokenExp configutil.Duration  `toml:"linktokenexp"`
	URL          string               `toml:"url"`
	Issuer       string               `toml:"issuer"`
}

// RevCatFrontConfig holds the full runtime configuration for the revcatfront server.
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
