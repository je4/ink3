package main

import (
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"flag"
	"fmt"
	"image"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/bluele/gcache"
	"github.com/golang-jwt/jwt/v5"
	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/je4/ink3/v2/config"
	"github.com/je4/ink3/v2/data/certs"
	"github.com/je4/ink3/v2/pkg/server"
	"github.com/je4/revcat/v2/tools/client"
	"github.com/je4/utils/v2/pkg/openai"
	"github.com/je4/utils/v2/pkg/zLogger"
	"github.com/nicksnyder/go-i18n/v2/i18n"
	"github.com/rs/zerolog"
	"golang.org/x/text/language"
)

var configfile = flag.String("config", "", "location of toml configuration file")
var httpFlag = flag.Bool("http", false, "force HTTP instead of HTTPS")
var protohttpFlag = flag.Bool("protohttp", false, "force HTTP instead of HTTPS")

// GroupClaims defines the HS512 JWT claims appended to upstream RevCat GraphQL
// authorization headers so the backend enforces per-user and IP-based ACL groups.
type GroupClaims struct {
	jwt.RegisteredClaims
	Groups string `json:"groups"`
}

// main parses CLI flags, loads TOML configuration and i18n bundles, configures
// TLS, initializes the RevCat GraphQL client with JWT group propagation, and
// runs the server controller until interrupted by SIGINT or SIGTERM.
func main() {

	flag.Parse()

	var cfgFS fs.FS
	var cfgFile string
	if *configfile != "" {
		cfgFS = os.DirFS(filepath.Dir(*configfile))
		cfgFile = filepath.Base(*configfile)
	} else {
		cfgFS = config.ConfigFS
		cfgFile = "revcatfront.toml"
	}

	conf := &RevCatFrontConfig{
		LogFile:      "",
		LogLevel:     "DEBUG",
		LocalAddr:    "localhost:81",
		ExternalAddr: "http://localhost:81",
		FacetInclude: []string{"voc:.*"},
		Name:         "performance",
		Mode:         "auto",
		BaseFilter: `
						[
						  {
							"existsTerm": {
							  "field": "poster"
							}
						  },
						  {
							"boolTerm": {
							  "field": "acl.content.keyword",
							  "and": false,
							  "values": [
								"global/guest"
							  ]
							}
						  }
						]
						`,
	}

	if err := LoadRevCatFrontConfig(cfgFS, cfgFile, conf); err != nil {
		log.Fatalf("cannot load toml from [%v] %s: %v", cfgFS, cfgFile, err)
	}
	if *httpFlag || *protohttpFlag {
		conf.ProtoHTTP = true
	}
	// create logger instance
	var out io.Writer = os.Stdout
	if conf.LogFile != "" {
		fp, err := os.OpenFile(conf.LogFile, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0644)
		if err != nil {
			log.Fatalf("cannot open logfile %s: %v", conf.LogFile, err)
		}
		defer fp.Close()
		out = fp
	}

	output := zerolog.ConsoleWriter{Out: out, TimeFormat: time.RFC3339}
	_logger := zerolog.New(output).With().Timestamp().Logger()
	_logger.Level(zLogger.LogLevel(conf.LogLevel))
	var logger zLogger.ZLogger = &_logger

	var localeFS fs.FS
	logger.Debug().Msgf("locale folder: '%s'", conf.Locale.Folder)
	if conf.Locale.Folder == "" {
		localeFS = config.ConfigFS
	} else {
		localeFS = os.DirFS(conf.Locale.Folder)
	}

	glang, err := language.Parse(conf.Locale.Default)
	if err != nil {
		logger.Fatal().Msgf("cannot parse language %s: %v", conf.Locale.Default, err)
	}
	bundle := i18n.NewBundle(glang)
	bundle.RegisterUnmarshalFunc("toml", toml.Unmarshal)
	for _, lang := range conf.Locale.Available {
		localeFile := fmt.Sprintf("active.%s.toml", lang)
		if _, err := fs.Stat(localeFS, localeFile); err != nil {
			logger.Fatal().Msgf("cannot find locale file [%v] %s: %v", reflect.TypeOf(localeFS), localeFile, err)

		}

		if _, err := bundle.LoadMessageFileFS(localeFS, localeFile); err != nil {
			logger.Fatal().Msgf("cannot load locale file [%v] %s: %v", localeFS, localeFile, err)
		}

	}

	if conf.ProtoHTTP {
		if strings.HasPrefix(strings.ToLower(conf.ExternalAddr), "https://") {
			conf.ExternalAddr = "http://" + conf.ExternalAddr[8:]
		}
		if strings.HasPrefix(strings.ToLower(conf.SearchAddr), "https://") {
			conf.SearchAddr = "http://" + conf.SearchAddr[8:]
		}
		if strings.HasPrefix(strings.ToLower(conf.DetailAddr), "https://") {
			conf.DetailAddr = "http://" + conf.DetailAddr[8:]
		}
	}

	var cert *tls.Certificate
	if !conf.ProtoHTTP {
		if conf.TLSCert != "" {
			c, err := tls.LoadX509KeyPair(conf.TLSCert, conf.TLSKey)
			if err != nil {
				logger.Fatal().Msgf("cannot load tls certificate: %v", err)
			}
			cert = &c
		} else {
			if strings.HasPrefix(strings.ToLower(conf.ExternalAddr), "https://") {
				certBytes, err := fs.ReadFile(certs.CertFS, "localhost.cert.pem")
				if err != nil {
					logger.Fatal().Msgf("cannot read internal cert")
				}
				keyBytes, err := fs.ReadFile(certs.CertFS, "localhost.key.pem")
				if err != nil {
					logger.Fatal().Msgf("cannot read internal key")
				}
				c, err := tls.X509KeyPair(certBytes, keyBytes)
				if err != nil {
					logger.Fatal().Msgf("cannot create internal cert")
				}
				cert = &c
			}
		}
	}

	var dataFS fs.FS
	if conf.DataDir != "" {
		dataFS = os.DirFS(conf.DataDir)
	}

	var templateFS fs.FS
	if conf.Templates != "" {
		templateFS = os.DirFS(conf.Templates)
	} else {
		logger.Fatal().Msgf("no template folder specified")
	}

	var staticFS fs.FS
	if conf.StaticFiles != "" {
		staticFS = os.DirFS(conf.StaticFiles)
	} else {
		logger.Fatal().Msgf("no static files folder specified")
	}

	var pagesFS fs.FS
	if conf.PagesFiles != "" {
		pagesFS = os.DirFS(conf.PagesFiles)
	}

	var embeddings *openai.ClientV2
	if string(conf.OpenAIApiKey) != "" {
		kv := openai.NewKVGCache(gcache.New(256).LRU().Build())
		embeddings = openai.NewClientV2(string(conf.OpenAIApiKey), kv, logger)
	}

	httpClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: conf.Revcat.Insecure},
		},
	}
	revcatClient := client.NewClient(
		httpClient,
		conf.Revcat.Endpoint,
		nil,
		func(ctx context.Context, req *http.Request, gqlInfo *clientv2.GQLRequestInfo, res any, next clientv2.RequestInterceptorFunc) error {
			userAny := ctx.Value("user")
			groups := []string{"global/guest"}
			if user, ok := userAny.(*server.User); ok {
				groups = user.Groups
			}
			bearer := fmt.Sprintf("Bearer %s", conf.Revcat.Apikey)
			claims := &GroupClaims{
				Subject:   "revcatfront",
				Issuer:    "revcatfront",
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute * 5)),
				IssuedAt:  jwt.NewNumericDate(time.Now()),
				Groups:    strings.Join(groups, ";"),
			}
			token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
			tokenString, err := token.SignedString([]byte(conf.JWTKey))
			if err != nil {
				req.Header.Set("Authorization", bearer)
				return next(ctx, req, gqlInfo, res)
			}
			req.Header.Set("Authorization", bearer+"."+tokenString)
			return next(ctx, req, gqlInfo, res)
		})

	var collagePos = map[string][]image.Rectangle{}
	if conf.DataDir != "" {
		collageFilename := filepath.Join(conf.DataDir, "collage/collage.json")
		fp, err := os.Open(collageFilename)
		if err != nil {
			logger.Fatal().Msgf("cannot open %s: %v", collageFilename, err)
		}
		if err := json.UnmarshalRead(fp, &collagePos); err != nil {
			fp.Close()
			logger.Fatal().Msgf("cannot decode %s: %v", collageFilename, err)
		}
		fp.Close()
	}

	var authConfig map[string]string
	if len(conf.Auth) > 0 {
		authConfig = map[string]string{}
		for _, a := range conf.Auth {
			authConfig[a.User] = a.Password
		}
	}

	locations := map[string][]net.IPNet{}
	for _, loc := range conf.Locations {
		locations[loc.Group] = []net.IPNet{}
		for _, net := range loc.Networks {
			locations[loc.Group] = append(locations[loc.Group], net.IPNet)
		}
	}

	var baseFilter = []*client.InFilter{}
	if err := json.Unmarshal([]byte(conf.BaseFilter), &baseFilter); err != nil {
		logger.Fatal().Err(err).Msgf("cannot unmarshal base filter '%s'", conf.BaseFilter)
	}
	ctrl, err := server.NewController(server.ControllerConfig{
		Name:                conf.Name,
		LocalAddr:           conf.LocalAddr,
		ExternalAddr:        conf.ExternalAddr,
		SearchAddr:          conf.SearchAddr,
		DetailAddr:          conf.DetailAddr,
		ProtoHTTP:           conf.ProtoHTTP,
		Auth:                authConfig,
		Cert:                cert,
		TemplateFS:          templateFS,
		StaticFS:            staticFS,
		DataFS:              dataFS,
		PagesFS:             pagesFS,
		Client:              revcatClient,
		ZoomPos:             collagePos,
		MediaserverBase:     conf.MediaserverBase,
		MediaserverKey:      string(conf.MediaserverKey),
		MediaserverTokenExp: time.Duration(conf.MediaserverTokenExp),
		Bundle:              bundle,
		Collections:         conf.Collections,
		Catalogs:            conf.Catalogs,
		Medias:              conf.Medias,
		Estates:             conf.Estates,
		Topics:              conf.Topics,
		FieldMapping:        conf.FieldMapping,
		Embeddings:          embeddings,
		TemplateDebug:       conf.Templates != "",
		ZoomOnly:            conf.ZoomOnly,
		LoginURL:            conf.Login.URL,
		LoginIssuer:         conf.Login.Issuer,
		LoginJWTKey:         string(conf.Login.JWTKey),
		LoginJWTAlgs:        conf.Login.JWTAlg,
		Locations:           locations,
		FacetInclude:        conf.FacetInclude,
		FacetExclude:        conf.FacetExclude,
		BaseFilter:          baseFilter,
		Mode:                conf.Mode,
		Logger:              logger,
	})
	if err != nil {
		logger.Fatal().Msgf("cannot create controller: %v", err)
	}
	ctrl.Start()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	fmt.Println("press ctrl+c to stop server")
	<-ctx.Done()
	fmt.Println("shutting down server...")

	if err := ctrl.Stop(); err != nil {
		logger.Fatal().Msgf("cannot stop server: %v", err)
	}
}
