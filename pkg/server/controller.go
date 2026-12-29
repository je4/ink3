package server

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html/template"
	"image"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/je4/basel-collections/v2/directus"
	"github.com/je4/revcat/v2/tools/client"
	"github.com/je4/utils/v2/pkg/openai"
	"github.com/je4/utils/v2/pkg/zLogger"
	"github.com/nicksnyder/go-i18n/v2/i18n"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"golang.org/x/text/language"
)

// baseData contains template fields shared across all rendered HTML and text views.
type baseData struct {
	Name       string
	Lang       string
	RootPath   string
	Exhibition bool
	KI         bool
	Params     template.URL
	//Search       template.URL
	Cursor     string
	SearchAddr string
	DetailAddr string
	Page       string
	LoginURL   string
	Self       string
	User       *User
	Mode       string
	Back       string
}

// CollFacetType describes a collection, catalog, media type, estate, or topic
// facet entry loaded from TOML configuration or Markdown front matter.
type CollFacetType struct {
	Id int64 `toml:"id" json:"id"`
	//Name       string `toml:"name" json:"name"`
	Count      int    `toml:"count" json:"count"`
	Title      string `toml:"title" json:"title"`
	Url        string `toml:"url" json:"url"`
	Identifier string `toml:"identifier" json:"identifier"`
	Image      string `toml:"image" json:"image"`
	Contact    string `toml:"contact" json:"contact"`
}

var supportedLangs = []string{"de", "en", "fr", "it"}

// ControllerConfig holds the configuration required to construct a Controller.
type ControllerConfig struct {
	Name                string
	LocalAddr           string
	ExternalAddr        string
	SearchAddr          string
	DetailAddr          string
	ProtoHTTP           bool
	Auth                map[string]string
	Cert                *tls.Certificate
	TemplateFS          fs.FS
	StaticFS            fs.FS
	DataFS              fs.FS
	PagesFS             fs.FS
	Client              client.RevCatGraphQLClient
	ZoomPos             map[string][]image.Rectangle
	MediaserverBase     string
	MediaserverKey      string
	MediaserverTokenExp time.Duration
	Bundle              *i18n.Bundle
	Collections         []*CollFacetType
	Catalogs            []*CollFacetType
	Medias              []*CollFacetType
	Estates             []*CollFacetType
	Topics              []*CollFacetType
	FieldMapping        map[string]string
	Embeddings          *openai.ClientV2
	TemplateDebug       bool
	ZoomOnly            bool
	LoginURL            string
	LoginIssuer         string
	LoginJWTKey         string
	LoginJWTAlgs        []string
	Locations           map[string][]net.IPNet
	FacetInclude        []string
	FacetExclude        []string
	BaseFilter          []*client.InFilter
	Mode                string
	Logger              zLogger.ZLogger
}

// NewController creates a new Controller instance.
func NewController(cfg ControllerConfig) (*Controller, error) {
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
		),
		goldmark.WithRendererOptions(
			html.WithHardWraps(),
			html.WithXHTML(),
		),
	)
	ctrl := &Controller{
		name:                cfg.Name,
		localAddr:           cfg.LocalAddr,
		externalAddr:        cfg.ExternalAddr,
		searchAddr:          cfg.SearchAddr,
		detailAddr:          cfg.DetailAddr,
		protoHTTP:           cfg.ProtoHTTP,
		md:                  md,
		auth:                cfg.Auth,
		srv:                 nil,
		cert:                cfg.Cert,
		templateFS:          cfg.TemplateFS,
		staticFS:            cfg.StaticFS,
		dataFS:              cfg.DataFS,
		pagesFS:             cfg.PagesFS,
		zoomPos:             cfg.ZoomPos,
		templateDebug:       cfg.TemplateDebug,
		templateCache:       make(map[string]any),
		logger:              cfg.Logger,
		client:              cfg.Client,
		fieldMapping:        cfg.FieldMapping,
		mediaserverBase:     cfg.MediaserverBase,
		mediaserverKey:      cfg.MediaserverKey,
		mediaserverTokenExp: cfg.MediaserverTokenExp,
		bundle:              cfg.Bundle,
		embeddings:          cfg.Embeddings,
		zoomOnly:            cfg.ZoomOnly,
		languageMatcher:     language.NewMatcher(cfg.Bundle.LanguageTags()),
		collections:         cfg.Collections,
		catalogs:            cfg.Catalogs,
		medias:              cfg.Medias,
		estates:             cfg.Estates,
		topics:              cfg.Topics,
		loginURL:            cfg.LoginURL,
		loginIssuer:         cfg.LoginIssuer,
		loginJWTKey:         cfg.LoginJWTKey,
		loginJWTAlgs:        cfg.LoginJWTAlgs,
		locations:           cfg.Locations,
		facetInclude:        cfg.FacetInclude,
		facetExclude:        cfg.FacetExclude,
		baseFilter:          cfg.BaseFilter,
		mode:                cfg.Mode,
	}
	ctrl.logger.Info().Msgf("Zoom only: %v", ctrl.zoomOnly)
	if err := ctrl.init(); err != nil {
		return nil, fmt.Errorf("cannot initialize controller: %w", err)
	}
	return ctrl, nil
}

// hasPathSegment reports whether any parent directory segment of pathName
// matches segment case-insensitively.
func hasPathSegment(pathName, segment string) bool {
	dir := path.Dir(filepath.ToSlash(pathName))
	for dir != "." && dir != "/" && dir != "" {
		base := path.Base(dir)
		if strings.EqualFold(base, segment) {
			return true
		}
		parent := path.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return false
}

// init initializes the controller, sets up routes and middleware.
func (ctrl *Controller) init() error {
	// create list with type/id and path for markdowns
	ctrl.markdowns = map[string]map[string]string{}
	if ctrl.pagesFS != nil {
		if err := fs.WalkDir(ctrl.pagesFS, ".", func(pathName string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if strings.ToLower(path.Ext(pathName)) != ".md" {
				return nil
			}
			mdData, err := fs.ReadFile(ctrl.pagesFS, pathName)
			if err != nil {
				return fmt.Errorf("cannot read file %s: %w", pathName, err)
			}
			meta, markdown := ctrl.parseMarkdown(mdData, pathName)
			itemType := strings.ToLower(meta["type"])
			if hasPathSegment(pathName, "topics") || hasPathSegment(pathName, "topic") || meta["topictitle"] != "" {
				itemType = "topic"
				meta["type"] = "topic"
			} else if hasPathSegment(pathName, "estates") || hasPathSegment(pathName, "estate") || meta["estatetitle"] != "" {
				if itemType == "" {
					itemType = "estate"
					meta["type"] = "estate"
				}
			} else if hasPathSegment(pathName, "collections") || hasPathSegment(pathName, "collection") || meta["collectiontitle"] != "" {
				if itemType == "" {
					itemType = "collection"
					meta["type"] = "collection"
				}
			}

			title := cmp.Or(meta[itemType+"title"], meta["topictitle"], meta["estatetitle"], meta["collectiontitle"], meta["title"])
			if itemType == "" || title == "" || len(markdown) == 0 {
				return nil
			}
			meta["path"] = pathName
			name := strings.ToLower(fmt.Sprintf("%s.%s", itemType, title))
			if ctrl.logger != nil {
				ctrl.logger.Info().Msgf("adding markdown [%s] --> %s", name, pathName)
			}
			ctrl.markdowns[name] = meta
			return nil
		}); err != nil {
			return fmt.Errorf("cannot walk pagesFS: %w", err)
		}
	}

	if len(ctrl.estates) == 0 {
		ctrl.estates = ctrl.buildFacetItemsFromMarkdowns("estate")
	}
	if len(ctrl.collections) == 0 {
		ctrl.collections = ctrl.buildFacetItemsFromMarkdowns("collection")
	}
	if len(ctrl.topics) == 0 {
		ctrl.topics = ctrl.buildFacetItemsFromMarkdowns("topic")
	}

	// refresh template files to ensure they are up-to-date
	if err := ctrl.refreshTemplateFiles(); err != nil {
		return fmt.Errorf("cannot refresh template files: %w", err)
	}
	// set up gin router with default configuration and CORS/Auth middleware
	router := gin.Default()
	corsConfig := cors.DefaultConfig()
	corsConfig.AllowAllOrigins = true
	router.Use(cors.New(corsConfig), ctrl.AuthHandler)
	if len(ctrl.auth) > 0 {
		router.Use(gin.BasicAuth(ctrl.auth))
	}
	// serve static and data files
	router.StaticFS("/static", NewDefaultIndexFS(http.FS(ctrl.staticFS), "index.html"))
	if ctrl.dataFS != nil {
		router.StaticFS("/data", NewDefaultIndexFS(http.FS(ctrl.dataFS), "index.html"))
	}

	if ctrl.pagesFS != nil {
		router.GET("/pages/*any", ctrl.pagePage)
	}

	// version endpoint
	router.GET("/version", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"version": Version,
		})
	})
	// root redirect based on language detection
	router.GET("/", ctrl.redirectExternalWithLang("/", false))

	// language-specific home page or redirect to zoom if configured
	router.GET("/:lang", ctrl.zoomOrHandler(ctrl.indexPage))

	// imprint page redirects and handlers
	router.GET("/impressum", ctrl.redirectExternalWithLang("/impressum", false))
	router.GET("/impressum/:lang", ctrl.zoomOrHandler(ctrl.impressumPage))

	// contact page redirects and handlers
	router.GET("/kontakt", ctrl.redirectExternalWithLang("/kontakt", false))
	router.GET("/kontakt/:lang", ctrl.zoomOrHandler(ctrl.kontaktPage))

	// zoom-related endpoints
	router.GET("/zoom/signature/:PosX/:PosY", ctrl.zoomSignature)
	router.GET("/zoom/:lang", ctrl.zoomPage)
	router.GET("/zoom", ctrl.redirectExternalWithLang("/", true))

	// grid, table, and list view endpoints (search)
	for _, view := range []string{"grid", "table", "list"} {
		router.GET("/"+view, ctrl.redirectRelativeWithLang("/"+view))
		router.POST("/"+view+"/:lang", func(c *gin.Context) {
			ctrl.searchPage(c, view)
		})
		router.GET("/"+view+"/:lang", func(c *gin.Context) {
			ctrl.searchPage(c, view)
		})
	}

	// detail view endpoints
	router.GET("/detailtext/:signature/:lang", ctrl.detailText)
	router.GET("/detailjson/:signature/:lang", ctrl.detailJSON)
	router.GET("/detailtextlist/:collection", ctrl.detailTextList)
	router.GET("/detail/:signature/:lang", ctrl.detail)

	router.GET("/detail/:signature", func(c *gin.Context) {
		lang := ctrl.detectLang(c)
		detailAddr := ctrl.detailAddr
		if GetUser(c).IsLoggedIn() {
			detailAddr = ctrl.searchAddr
		}
		newURL := fmt.Sprintf("%s/detail/%s/%s", detailAddr, c.Param("signature"), lang)
		if c.Request.URL.RawQuery != "" {
			newURL += "?" + c.Request.URL.RawQuery
		}
		c.Redirect(http.StatusTemporaryRedirect, newURL)
	})

	// foliate viewer endpoint for EPUBs
	router.GET("/foliateviewer", ctrl.foliateViewer)

	ctrl.initMCP(router)

	// configure and initialize the HTTP server
	var tlsConfig *tls.Config
	if ctrl.cert != nil && !ctrl.protoHTTP {
		tlsConfig = &tls.Config{
			Certificates: []tls.Certificate{*ctrl.cert},
		}
	}
	ctrl.srv = &http.Server{
		Addr:              ctrl.localAddr,
		Handler:           router,
		TLSConfig:         tlsConfig,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	return nil
}

// detectLang determines the preferred supported language from the lang cookie and Accept-Language header.
func (ctrl *Controller) detectLang(c *gin.Context) string {
	var cookieLang string
	if cookie, err := c.Request.Cookie("lang"); err == nil {
		cookieLang = cookie.Value
	}
	accept := c.Request.Header.Get("Accept-Language")
	langTag, _ := language.MatchStrings(ctrl.languageMatcher, cookieLang, accept)
	langBase, _ := langTag.Base()
	lang := langBase.String()
	if !slices.Contains(supportedLangs, lang) {
		return "en"
	}
	return lang
}

// redirectExternalWithLang redirects the request to externalAddr + prefix +
// detected language, optionally preserving the original query string.
func (ctrl *Controller) redirectExternalWithLang(prefix string, keepQuery bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		lang := ctrl.detectLang(c)
		target, err := url.JoinPath(ctrl.externalAddr, prefix, lang)
		if err != nil {
			ctrl.logger.Error().Err(err).Msgf("cannot join path '%s' and '%s'", ctrl.externalAddr, lang)
			c.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot join path '%s' and '%s': %v", ctrl.externalAddr, lang, err))
			return
		}
		if keepQuery && c.Request.URL.RawQuery != "" {
			target += "?" + c.Request.URL.RawQuery
		}
		c.Redirect(http.StatusTemporaryRedirect, target)
	}
}

// redirectRelativeWithLang redirects the request to a relative path suffixed
// with the detected language while preserving any query string.
func (ctrl *Controller) redirectRelativeWithLang(prefix string) gin.HandlerFunc {
	return func(c *gin.Context) {
		target := prefix + "/" + ctrl.detectLang(c)
		if c.Request.URL.RawQuery != "" {
			target += "?" + c.Request.URL.RawQuery
		}
		c.Redirect(http.StatusTemporaryRedirect, target)
	}
}

// zoomOrHandler redirects to /zoom/:lang when zoomOnly mode is enabled;
// otherwise it delegates to handler.
func (ctrl *Controller) zoomOrHandler(handler gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if ctrl.zoomOnly {
			lang := c.Param("lang")
			target, err := url.JoinPath(ctrl.externalAddr, "/zoom", lang)
			if err != nil {
				ctrl.logger.Error().Err(err).Msgf("cannot join path '%s' and '%s'", ctrl.externalAddr, lang)
				c.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot join path '%s' and '%s': %v", ctrl.externalAddr, lang, err))
				return
			}
			c.Redirect(http.StatusTemporaryRedirect, target)
			return
		}
		handler(c)
	}
}

// langAvailable checks if a language is available in the i18n bundle.
func (ctrl *Controller) langAvailable(lang string) bool {
	for _, l := range ctrl.bundle.LanguageTags() {
		b, _ := l.Base()
		if b.String() == lang {
			return true
		}
	}
	return false
}

// getLang extracts the language from the request parameters and falls back to "de" if not available.
func (ctrl *Controller) getLang(c *gin.Context) string {
	lang := c.Param("lang")
	if !ctrl.langAvailable(lang) {
		lang = "de"
	}
	return lang
}

// getMediathekEntry retrieves a mediathek entry from the GraphQL client.
func (ctrl *Controller) getMediathekEntry(c *gin.Context, id string) (*client.MediathekEntries_MediathekEntries, error) {
	if id == "" {
		return nil, errors.New("id missing")
	}

	source, err := ctrl.client.MediathekEntries(c, []string{id})
	if err != nil {
		return nil, fmt.Errorf("cannot get source '%s': %w", id, err)
	}
	if source == nil || len(source.MediathekEntries) == 0 {
		return nil, fmt.Errorf("source '%s' not found", id)
	}
	return source.MediathekEntries[0], nil
}

// getBaseData populates the baseData struct with request-specific information.
func (ctrl *Controller) getBaseData(c *gin.Context, lang string, rootPath string) baseData {
	user := GetUser(c)
	detailAddr := ctrl.detailAddr
	if user.IsLoggedIn() {
		detailAddr = ctrl.searchAddr
	}

	return baseData{
		Name:       ctrl.name,
		Lang:       lang,
		RootPath:   rootPath,
		SearchAddr: ctrl.searchAddr,
		DetailAddr: detailAddr,
		LoginURL:   ctrl.loginURL,
		Self:       fmt.Sprintf("%s%s", ctrl.externalAddr, c.Request.URL.String()),
		User:       user,
		Mode:       ctrl.mode,
	}
}

// Controller coordinates HTTP/HTTPS routing, authentication, template
// rendering, Markdown page indexing, RevCat GraphQL access, and the MCP server.
type Controller struct {
	localAddr           string
	externalAddr        string
	srv                 *http.Server
	cert                *tls.Certificate
	logger              zLogger.ZLogger
	templateFS          fs.FS
	templateFiles       []string // list of all .gohtml and .gotmpl template files
	staticFS            fs.FS
	dataFS              fs.FS
	pagesFS             fs.FS
	dir                 *directus.Directus
	templateDebug       bool
	templateCache       map[string]any
	templateMutex       sync.Mutex
	client              client.RevCatGraphQLClient
	mediaserverBase     string
	bundle              *i18n.Bundle
	languageMatcher     language.Matcher
	searchAddr          string
	detailAddr          string
	zoomPos             map[string][]image.Rectangle
	embeddings          *openai.ClientV2
	zoomOnly            bool
	protoHTTP           bool
	auth                map[string]string
	collections         []*CollFacetType
	catalogs            []*CollFacetType
	medias              []*CollFacetType
	estates             []*CollFacetType
	topics              []*CollFacetType
	fieldMapping        map[string]string
	loginURL            string
	loginIssuer         string
	loginJWTKey         string
	loginJWTAlgs        []string
	locations           map[string][]net.IPNet
	mediaserverKey      string
	mediaserverTokenExp time.Duration
	facetInclude        []string
	facetExclude        []string
	mode                string
	baseFilter          []*client.InFilter
	name                string
	md                  goldmark.Markdown
	markdowns           map[string]map[string]string
}

// Start starts the HTTP/HTTPS server.
func (ctrl *Controller) Start() error {
	go func() {
		if ctrl.srv.TLSConfig == nil {
			fmt.Printf("starting server at http://%s\n", ctrl.localAddr)
			if err := ctrl.srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				// unexpected error. port in use?
				ctrl.logger.Err(err).Msgf("server on '%s' ended", ctrl.localAddr)
			}
		} else {
			fmt.Printf("starting server at https://%s\n", ctrl.localAddr)
			if err := ctrl.srv.ListenAndServeTLS("", ""); !errors.Is(err, http.ErrServerClosed) {
				// unexpected error. port in use?
				ctrl.logger.Err(err).Msgf("server on '%s' ended", ctrl.localAddr)
			}
		}
		// always returns error. ErrServerClosed on graceful close
	}()

	return nil
}

// buildFacetItemsFromMarkdowns extracts CollFacetType instances from indexed markdown metadata.
func (ctrl *Controller) buildFacetItemsFromMarkdowns(itemType string) []*CollFacetType {
	if ctrl.markdowns == nil {
		return nil
	}
	itemTypeLower := strings.ToLower(itemType)
	seen := make(map[string]bool)
	var items []*CollFacetType

	for _, meta := range ctrl.markdowns {
		if !strings.EqualFold(meta["type"], itemTypeLower) {
			continue
		}
		title := cmp.Or(meta[itemTypeLower+"title"], meta["title"], meta["estatetitle"], meta["collectiontitle"], meta["topictitle"])
		if title == "" {
			continue
		}
		titleKey := strings.ToLower(title)
		if seen[titleKey] {
			continue
		}
		seen[titleKey] = true

		var id int64
		idStr := cmp.Or(meta[itemTypeLower+"id"], meta["id"], meta["estateid"], meta["collectionid"], meta["topicid"])
		if idStr != "" {
			if parsed, err := strconv.ParseInt(strings.TrimSpace(idStr), 10, 64); err == nil {
				id = parsed
			}
		}

		var count int
		countStr := cmp.Or(meta[itemTypeLower+"count"], meta["count"])
		if countStr != "" {
			if parsed, err := strconv.Atoi(strings.TrimSpace(countStr)); err == nil {
				count = parsed
			}
		}
		facet := &CollFacetType{
			Id:         id,
			Title:      title,
			Identifier: cmp.Or(meta[itemTypeLower+"identifier"], meta["identifier"]),
			Url:        cmp.Or(meta[itemTypeLower+"url"], meta["url"]),
			Image:      cmp.Or(meta[itemTypeLower+"image"], meta["image"], meta["poster"]),
			Contact:    cmp.Or(meta[itemTypeLower+"contact"], meta["contact"]),
			Count:      count,
		}
		items = append(items, facet)
	}

	slices.SortFunc(items, func(a, b *CollFacetType) int {
		if a.Id != 0 && b.Id != 0 {
			return cmp.Or(cmp.Compare(a.Id, b.Id), strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)))
		}
		if a.Id != 0 {
			return -1
		}
		if b.Id != 0 {
			return 1
		}
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})

	var maxId int64
	for _, item := range items {
		if item.Id > maxId {
			maxId = item.Id
		}
	}
	for _, item := range items {
		if item.Id == 0 {
			maxId++
			item.Id = maxId
		}
	}

	return items
}

func (ctrl *Controller) getEstates() []*CollFacetType {
	if len(ctrl.estates) > 0 {
		return ctrl.estates
	}
	return ctrl.buildFacetItemsFromMarkdowns("estate")
}

func (ctrl *Controller) getCollections() []*CollFacetType {
	if len(ctrl.collections) > 0 {
		return ctrl.collections
	}
	return ctrl.buildFacetItemsFromMarkdowns("collection")
}

func (ctrl *Controller) getTopics() []*CollFacetType {
	if len(ctrl.topics) > 0 {
		return ctrl.topics
	}
	return ctrl.buildFacetItemsFromMarkdowns("topic")
}

// Stop gracefully shuts down the HTTP/HTTPS server with a timeout.
func (ctrl *Controller) Stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return ctrl.srv.Shutdown(ctx)
}
