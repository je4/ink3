package server

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/je4/revcat/v2/tools/client"
	"gopkg.in/yaml.v3"
)

// cloneFacetsByID returns per-request copies of the given facets indexed by ID so concurrent requests never mutate shared state.
func cloneFacetsByID(items []*CollFacetType) map[int64]*CollFacetType {
	out := make(map[int64]*CollFacetType, len(items))
	for _, item := range items {
		cp := *item
		out[item.Id] = &cp
	}
	return out
}

// buildFacetLookup builds a map from parsed identifier value to the facet copy for O(1) count updates.
func buildFacetLookup(items map[int64]*CollFacetType) map[string]*CollFacetType {
	lookup := make(map[string]*CollFacetType, len(items))
	for _, item := range items {
		if _, val, ok := parseFacetIdentifier(item.Identifier); ok {
			lookup[val] = item
		}
	}
	return lookup
}

// applyFacetCounts updates facet copy counts from GraphQL facet values.
func applyFacetCounts(values []*client.FacetValueFragment, target map[int64]*CollFacetType) {
	lookup := buildFacetLookup(target)
	for _, val := range values {
		strVal := val.GetFacetValueString()
		if strVal == nil {
			continue
		}
		if item, ok := lookup[strVal.GetStrVal()]; ok {
			item.Count = int(strVal.GetCount())
		}
	}
}

// buildInfoFacet builds a GraphQL term facet and matching tag filter from a
// list of configured facet items, validating each identifier prefix.
func (ctrl *Controller) buildInfoFacet(name, field, expectedPrefix string, items []*CollFacetType) (*client.InFacet, error) {
	facet := &client.InFacet{
		Term: &client.InFacetTerm{
			Name:        name,
			Field:       field,
			Size:        200,
			MinDocCount: 0,
			Include:     []string{},
			Exclude:     []string{},
		},
		Query: &client.InFilter{
			BoolTerm: &client.InFilterBoolTerm{
				Field:  "tags.keyword",
				Values: []string{},
				And:    false,
			},
		},
	}
	for _, item := range items {
		prefix, val, ok := parseFacetIdentifier(item.Identifier)
		if !ok {
			continue
		}
		facet.Term.Include = append(facet.Term.Include, val)
		if prefix != expectedPrefix {
			return nil, fmt.Errorf("unknown %s identifier '%s'", name, item.Identifier)
		}
		facet.Query.BoolTerm.Values = append(facet.Query.BoolTerm.Values, val)
	}
	return facet, nil
}

// renderFacetInfoPage loads facet counts for collections and catalogs from
// RevCat and renders an informational page template (impressum or kontakt).
func (ctrl *Controller) renderFacetInfoPage(c *gin.Context, templateName, prefix string, exclude ...string) {
	lang := ctrl.getLang(c)

	files := ctrl.getTemplatesByPrefix(prefix, exclude...)
	tpl, err := ctrl.loadHTMLTemplate(templateName, files)
	if err != nil {
		ctrl.logger.Error().Err(err).Msgf("cannot load template '%s'", templateName)
		c.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot load template '%s': %v", templateName, err))
		return
	}

	collFacet, err := ctrl.buildInfoFacet("collections", "category.keyword", "cat", ctrl.collections)
	if err != nil {
		ctrl.logger.Error().Err(err).Msg(err.Error())
		c.AbortWithStatusJSON(http.StatusInternalServerError, err.Error())
		return
	}
	catFacet, err := ctrl.buildInfoFacet("catalogs", "catalog.keyword", "catalog", ctrl.catalogs)
	if err != nil {
		ctrl.logger.Error().Err(err).Msg(err.Error())
		c.AbortWithStatusJSON(http.StatusInternalServerError, err.Error())
		return
	}

	var size int64 = 1
	var sort []*client.SortField
	if sortField := c.Query("sortField"); sortField != "" {
		sort = append(sort, &client.SortField{
			Field: sortField,
			Order: parseSortOrder(c.Query("sortOrder")),
		})
	}
	facets := []*client.InFacet{collFacet}
	if len(catFacet.Query.BoolTerm.Values) > 0 {
		facets = append(facets, catFacet)
	}
	result, err := ctrl.client.Search(c, client.SearchInput{
		Type:   client.SearchTypeAll,
		Query:  "",
		Facets: facets,
		Sort:   sort,
	}, &client.PageInput{Size: &size})
	if err != nil {
		ctrl.logger.Error().Err(err).Msgf("cannot search for '%s'", "")
		c.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot search for '%s': %v", "", err))
		return
	}

	data := &struct {
		baseData
		Collections map[int64]*CollFacetType `json:"collections"`
		Catalogs    map[int64]*CollFacetType `json:"catalogs"`
	}{
		baseData:    ctrl.getBaseData(c, lang, "../"),
		Collections: cloneFacetsByID(ctrl.collections),
		Catalogs:    cloneFacetsByID(ctrl.catalogs),
	}

	for _, facet := range result.GetSearch().GetFacets() {
		switch facet.GetName() {
		case "collections":
			applyFacetCounts(facet.GetValues(), data.Collections)
		case "catalogs":
			applyFacetCounts(facet.GetValues(), data.Catalogs)
		}
	}

	if err := tpl.Execute(c.Writer, data); err != nil {
		ctrl.logger.Error().Err(err).Msgf("cannot execute template '%s'", templateName)
		c.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot execute template '%s': %v", templateName, err))
		return
	}
}

// impressumPage renders the imprint page.
func (ctrl *Controller) impressumPage(c *gin.Context) {
	ctrl.renderFacetInfoPage(c, "impressum.gohtml", "impressum_", "index.gohtml", "kontakt.gohtml", "search_grid.gohtml", "detail.gohtml", "zoom.gohtml")
}

var frontMatterRegex = regexp.MustCompile(`(?s)^[ \t]*-{3,}[ \t]*\r?\n.*?\r?\n[ \t]*-{3,}[ \t]*\r?\n?`)

// parseMarkdown strips an optional UTF-8 BOM and YAML front matter block from
// mdData, normalizes front matter keys to lowercase, and returns metadata plus
// the trimmed Markdown body.
func (ctrl *Controller) parseMarkdown(mdData []byte, name string) (map[string]string, string) {
	mdData = bytes.TrimPrefix(mdData, []byte("\xef\xbb\xbf"))
	var meta = map[string]string{}
	var body = string(mdData)
	if loc := frontMatterRegex.FindIndex(mdData); loc != nil {
		frontMatter := mdData[loc[0]:loc[1]]
		body = string(mdData[loc[1]:])

		// remove separators
		// find first newline (ends first separator)
		firstNL := bytes.IndexByte(frontMatter, '\n')
		// find last newline before the closing dashes
		lastNL := bytes.LastIndex(frontMatter[:len(frontMatter)-1], []byte("\n"))

		if firstNL != -1 && lastNL != -1 && firstNL < lastNL {
			yamlBytes := frontMatter[firstNL+1 : lastNL]
			if err := yaml.Unmarshal(yamlBytes, &meta); err != nil {
				if ctrl.logger != nil {
					ctrl.logger.Error().Err(err).Msgf("cannot decode metadata in %s", name)
				}
			}
			for k, v := range meta {
				lk := strings.ToLower(k)
				if lk != k {
					delete(meta, k)
					meta[lk] = v
				}
			}
		}
	}
	if meta["title"] == "" {
		meta["title"] = name
	}
	return meta, strings.TrimSpace(body)
}

// pagePage renders the page page.
func (ctrl *Controller) pagePage(c *gin.Context) {
	lang := ctrl.getLang(c)

	name := strings.TrimPrefix(c.Param("any"), "/")
	if strings.HasSuffix(name, "/") {
		name = path.Join(name, "readme.md")
	}
	if strings.ToLower(path.Ext(name)) != ".md" {
		c.FileFromFS(name, http.FS(ctrl.pagesFS))
		return
	}
	mdData, err := fs.ReadFile(ctrl.pagesFS, name)
	if err != nil {
		c.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot open %s: %v", name, err))
		return
	}
	// check for metadata prefix
	meta, mdContent := ctrl.parseMarkdown(mdData, name)

	if meta["redirect"] != "" {
		c.Redirect(http.StatusFound, meta["redirect"])
		return
	}

	htmlBuffer := bytes.NewBuffer(nil)
	if err := ctrl.md.Convert([]byte(mdContent), htmlBuffer); err != nil {
		c.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot render %s: %v", name, err))
		return
	}

	templateName := "page.gohtml"
	files := ctrl.getTemplatesByPrefix("page_", "index.gohtml", "impressum.gohtml", "search_grid.gohtml", "detail.gohtml", "zoom.gohtml")
	pageTemplate, err := ctrl.loadHTMLTemplate(templateName, files)
	if err != nil {
		ctrl.logger.Error().Err(err).Msgf("cannot load template '%s'", templateName)
		c.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot load template '%s': %v", templateName, err))
		return
	}

	type tplData struct {
		baseData
		HTML string
		Meta map[string]string
	}
	var data = &tplData{
		baseData: ctrl.getBaseData(c, lang, "../../"),
		HTML:     htmlBuffer.String(),
		Meta:     meta,
	}
	if c.Query("back") != "" {
		data.baseData.Back = c.Query("back")
	} else {
		data.baseData.Back = data.baseData.Self
	}

	if err := pageTemplate.Execute(c.Writer, data); err != nil {
		ctrl.logger.Error().Err(err).Msgf("cannot execute template '%s'", templateName)
		c.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot execute template '%s': %v", templateName, err))
		return
	}
}

// kontaktPage renders the contact page.
func (ctrl *Controller) kontaktPage(c *gin.Context) {
	ctrl.renderFacetInfoPage(c, "kontakt.gohtml", "kontakt_", "index.gohtml", "impressum.gohtml", "search_grid.gohtml", "detail.gohtml", "zoom.gohtml")
}

// indexPage renders the home page.
func (ctrl *Controller) indexPage(ctx *gin.Context) {
	lang := ctrl.getLang(ctx)

	templateName := "index.gohtml"
	files := ctrl.getTemplatesByPrefix("index_", "impressum.gohtml", "kontakt.gohtml", "search_grid.gohtml", "detail.gohtml", "zoom.gohtml")
	indexTemplate, err := ctrl.loadHTMLTemplate(templateName, files)
	if err != nil {
		ctrl.logger.Error().Err(err).Msgf("cannot load template '%s'", templateName)
		ctx.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot load template '%s': %v", templateName, err))
		return
	}

	collFacet := &client.InFacet{
		Term: &client.InFacetTerm{
			Name:        "collections",
			Field:       "category.keyword",
			Size:        200,
			MinDocCount: 0,
			Include:     []string{},
			Exclude:     []string{},
		},
		Query: &client.InFilter{
			ExistsTerm: &client.InFilterExistsTerm{
				Field: "signature",
			},
			BoolTerm: &client.InFilterBoolTerm{
				Field:  "category.keyword",
				Values: []string{},
				And:    false,
			},
		},
	}
	for _, coll := range ctrl.collections {
		prefix, val, ok := parseFacetIdentifier(coll.Identifier)
		if !ok {
			continue
		}
		collFacet.Term.Include = append(collFacet.Term.Include, val)
		if prefix != "cat" {
			ctrl.logger.Error().Msgf("unknown collection identifier '%s'", coll.Identifier)
			ctx.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("unknown collection identifier '%s'", coll.Identifier))
			return
		}
		collFacet.Query.BoolTerm.Values = append(collFacet.Query.BoolTerm.Values, val)
	}
	catFacet := &client.InFacet{
		Term: &client.InFacetTerm{
			Name:        "catalogs",
			Field:       "catalog.keyword",
			Size:        200,
			MinDocCount: 0,
			Include:     []string{},
			Exclude:     []string{},
		},
		Query: &client.InFilter{
			ExistsTerm: &client.InFilterExistsTerm{
				Field: "signature",
			},
		},
	}
	mediaFacet := &client.InFacet{
		Term: &client.InFacetTerm{
			Name:        "mediatypes",
			Field:       "mediatype.keyword",
			Size:        200,
			MinDocCount: 0,
			Include:     []string{},
			Exclude:     []string{},
		},
		Query: &client.InFilter{
			ExistsTerm: &client.InFilterExistsTerm{
				Field: "signature",
			},
		},
	}
	var size int64 = 1
	var sort []*client.SortField
	if sortField := ctx.Query("sortField"); sortField != "" {
		sort = append(sort, &client.SortField{
			Field: sortField,
			Order: parseSortOrder(ctx.Query("sortOrder")),
		})
	}
	filter := append([]*client.InFilter{}, ctrl.baseFilter...)
	facets := []*client.InFacet{
		collFacet,
		catFacet,
		mediaFacet,
	}
	result, err := ctrl.client.Search(ctx, client.SearchInput{
		Type:   client.SearchTypeAll,
		Query:  "",
		Facets: facets,
		Filter: filter,
		Sort:   sort,
	}, &client.PageInput{Size: &size})
	if err != nil {
		ctrl.logger.Error().Err(err).Msgf("cannot search for '%s'", "")
		ctx.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot search for '%s': %v", "", err))
		return
	}

	data := &struct {
		baseData
		Collections map[int64]*CollFacetType `json:"collections"`
		Catalogs    map[int64]*CollFacetType `json:"catalogs"`
		Medias      map[int64]*CollFacetType
	}{
		baseData:    ctrl.getBaseData(ctx, lang, ""),
		Collections: cloneFacetsByID(ctrl.collections),
		Catalogs:    cloneFacetsByID(ctrl.catalogs),
		Medias:      cloneFacetsByID(ctrl.medias),
	}

	for _, facet := range result.GetSearch().GetFacets() {
		switch facet.GetName() {
		case "collections":
			applyFacetCounts(facet.GetValues(), data.Collections)
		case "catalogs":
			applyFacetCounts(facet.GetValues(), data.Catalogs)
		case "mediatypes":
			applyFacetCounts(facet.GetValues(), data.Medias)
		}
	}

	if err := indexTemplate.Execute(ctx.Writer, data); err != nil {
		ctrl.logger.Error().Err(err).Msgf("cannot execute template '%s'", templateName)
		ctx.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot execute template '%s': %v", templateName, err))
		return
	}
}

type queryData struct {
	Search string
}

// zoomSignature handles the request for a signature based on coordinates in the zoom view.
func (ctrl *Controller) zoomSignature(c *gin.Context) {
	pxs := c.Param("PosX")
	pys := c.Param("PosY")

	posX, err := strconv.Atoi(pxs)
	if err != nil {
		ctrl.logger.Error().Err(err).Msgf("%s is not a number: %v", pxs, err)
		c.AbortWithStatusJSON(http.StatusBadRequest, fmt.Sprintf("%s is not a number: %v", pxs, err))
		return
	}
	posY, err := strconv.Atoi(pys)
	if err != nil {
		ctrl.logger.Error().Err(err).Msgf("%s is not a number: %v", pys, err)
		c.AbortWithStatusJSON(http.StatusBadRequest, fmt.Sprintf("%s is not a number: %v", pys, err))
		return
	}
	var signature string
	for sig, rects := range ctrl.zoomPos {
		for _, rect := range rects {
			if posX >= rect.Min.X && posX <= rect.Max.X {
				if posY >= rect.Min.Y && posY <= rect.Max.Y {
					signature = sig
					break
				}
			}
			if signature != "" {
				break
			}
		}
	}
	c.JSON(http.StatusOK, signature)
}

// zoomPage renders the zoom view page.
func (ctrl *Controller) zoomPage(c *gin.Context) {
	var lang = c.Param("lang")
	if !ctrl.langAvailable(lang) {
		lang = "de"
	}
	templateName := "zoom.gohtml"
	files := ctrl.getTemplatesByPrefix("zoom_", "index.gohtml", "impressum.gohtml", "kontakt.gohtml", "search_grid.gohtml", "detail.gohtml")
	zoomTemplate, err := ctrl.loadHTMLTemplate(templateName, files)
	if err != nil {
		ctrl.logger.Error().Err(err).Msgf("cannot load template '%s'", templateName)
		c.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot load template '%s': %v", templateName, err))
		return
	}

	_, isExhibition := c.GetQuery("exhibition")
	var data = &struct {
		baseData
	}{
		baseData: baseData{
			Lang:       lang,
			RootPath:   "../",
			Exhibition: isExhibition,
			SearchAddr: ctrl.searchAddr,
			DetailAddr: ctrl.detailAddr,
			Page:       "zoom",
			LoginURL:   ctrl.loginURL,
			Self:       fmt.Sprintf("%s%s", ctrl.externalAddr, c.Request.URL.Path),
			User:       GetUser(c),
			Mode:       ctrl.mode,
		},
	}
	if err := zoomTemplate.Execute(c.Writer, data); err != nil {
		ctrl.logger.Error().Err(err).Msgf("cannot execute template '%s'", templateName)
		c.AbortWithStatusJSON(http.StatusInternalServerError, fmt.Sprintf("cannot execute template '%s': %v", templateName, err))
		return
	}
}
