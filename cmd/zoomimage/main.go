package main

import (
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"flag"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"log"
	"math"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/je4/ink3/v2/config"
	"github.com/je4/revcat/v2/tools/client"
	"github.com/je4/utils/v2/pkg/zLogger"
	"github.com/rs/zerolog"
	"golang.org/x/image/draw"
)

var (
	configfile  = flag.String("config", "", "location of toml configuration file")
	zoomHeight  = flag.Int("height", 150, "thumbnail height in pixels")
	aspectRatio = flag.Float64("aspect", 16.0/9.0, "target collage aspect ratio (width/height)")
	outDir      = flag.String("out", "", "output directory for collage files (defaults to <datadir>/collage)")
	pageSize    = flag.Int64("pagesize", 100, "GraphQL search page size (max 500)")
)

var mediaserverRegexp = regexp.MustCompile(`^mediaserver:([^/]+)/([^/]+)$`)

type imgData struct {
	signature string
	img       image.Image
}

func fetchThumbnail(httpClient *http.Client, urlStr string) (image.Image, error) {
	resp, err := httpClient.Get(urlStr)
	if err != nil {
		return nil, fmt.Errorf("cannot load url %s: %w", urlStr, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("cannot get image: %v - %s", resp.StatusCode, resp.Status)
	}
	img, _, err := image.Decode(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("cannot decode image %s: %w", urlStr, err)
	}
	return img, nil
}

func main() {
	flag.Parse()

	if *zoomHeight <= 0 {
		log.Fatalf("height must be > 0, got %d", *zoomHeight)
	}
	if *aspectRatio <= 0 {
		log.Fatalf("aspect must be > 0, got %f", *aspectRatio)
	}
	if *pageSize <= 0 || *pageSize > 500 {
		log.Fatalf("pagesize must be between 1 and 500, got %d", *pageSize)
	}

	var cfgFS fs.FS
	var cfgFile string
	if *configfile != "" {
		cfgFS = os.DirFS(filepath.Dir(*configfile))
		cfgFile = filepath.Base(*configfile)
	} else {
		cfgFS = config.ConfigFS
		cfgFile = "revcatfront.toml"
	}

	conf := &ZoomImageConfig{
		LogLevel: "DEBUG",
	}
	if err := LoadZoomImageConfig(cfgFS, cfgFile, conf); err != nil {
		log.Fatalf("cannot load toml from [%v] %s: %v", cfgFS, cfgFile, err)
	}

	var out io.Writer = os.Stdout
	if conf.LogFile != "" {
		fp, err := os.OpenFile(conf.LogFile, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0644)
		if err != nil {
			log.Panicf("cannot open logfile %s: %v", conf.LogFile, err)
		}
		defer func() { _ = fp.Close() }()
		out = fp
	}

	output := zerolog.ConsoleWriter{Out: out, TimeFormat: time.RFC3339}
	_logger := zerolog.New(output).With().Timestamp().Logger().Level(zLogger.LogLevel(conf.LogLevel))
	var logger zLogger.ZLogger = &_logger

	collagePath := *outDir
	if collagePath == "" {
		collagePath = filepath.Join(conf.DataDir, "collage")
	}
	if err := os.MkdirAll(collagePath, 0755); err != nil {
		logger.Panic().Err(err).Msgf("cannot create collage directory %s", collagePath)
	}

	var filters []*client.InFilter
	if strings.TrimSpace(conf.BaseFilter) != "" {
		if err := json.Unmarshal([]byte(conf.BaseFilter), &filters); err != nil {
			logger.Panic().Err(err).Msg("cannot unmarshal basefilter")
		}
	}

	gqlHTTPClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: conf.Revcat.Insecure},
		},
	}
	revcatClient := client.NewClient(gqlHTTPClient, conf.Revcat.Endpoint, nil, func(ctx context.Context, req *http.Request, gqlInfo *clientv2.GQLRequestInfo, res any, next clientv2.RequestInterceptorFunc) error {
		req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", conf.Revcat.Apikey))
		return next(ctx, req, gqlInfo, res)
	})

	mediaHTTPClient := &http.Client{
		Timeout: 3600 * time.Second,
	}
	mediaserverBase := strings.TrimRight(conf.MediaserverBase, "/")

	searchInput := client.SearchInput{
		Type:   client.SearchTypeAll,
		Query:  "",
		Filter: filters,
		Sort: []*client.SortField{
			{Field: "signature.keyword", Order: client.SortOrderAsc},
		},
	}
	page := &client.PageInput{
		Size: pageSize,
	}

	var images []imgData
	var width int64
	var counter int64
	for {
		result, err := revcatClient.Search(context.Background(), searchInput, page)
		if err != nil {
			logger.Panic().Err(err).Msg("cannot execute GraphQL search")
		}
		edges := result.GetSearch().GetEdges()
		if len(edges) == 0 {
			break
		}
		for _, edge := range edges {
			counter++
			entrySig := edge.GetBase().GetSignature()
			for _, mediaList := range edge.GetMedia() {
				mType := mediaList.GetType()
				for _, media := range mediaList.GetItems() {
					matches := mediaserverRegexp.FindStringSubmatch(media.GetURI())
					if matches == nil {
						logger.Error().Msgf("invalid url format: %s", media.GetURI())
						break
					}
					collection := matches[1]
					mediaSig := matches[2]
					logger.Info().Msgf("Loading %s", media.GetURI())
					switch mType {
					case "image":
						if media.GetMimetype() == "image/x-canon-cr2" {
							logger.Warn().Msg("ignoring mime type image/x-canon-cr2")
							continue
						}
					case "video":
						mediaSig += "$$timeshot$$3"
					case "audio":
						mediaSig += "$$poster"
					case "pdf":
						mediaSig += "$$poster"
					default:
						logger.Warn().Msgf("invalid media type - %s", mType)
						break
					}
					msURL := fmt.Sprintf("%s/%s/%s/resize/autorotate/formatpng/size%d0x%d", mediaserverBase, collection, mediaSig, *zoomHeight, *zoomHeight)
					logger.Info().Msgf("loading media: %s", msURL)
					img, err := fetchThumbnail(mediaHTTPClient, msURL)
					if err != nil {
						logger.Error().Err(err).Msgf("cannot load thumbnail %s", msURL)
						break
					}
					if img.Bounds().Dy() == 0 {
						logger.Error().Msgf("invalid image height 0 for %s", msURL)
						break
					}
					dstWidth := (*zoomHeight * img.Bounds().Dx()) / img.Bounds().Dy()
					if dstWidth <= 0 {
						logger.Error().Msgf("invalid scaled image width %d for %s", dstWidth, msURL)
						break
					}
					dst := image.NewRGBA(image.Rect(0, 0, dstWidth, *zoomHeight))
					draw.ApproxBiLinear.Scale(dst, dst.Rect, img, img.Bounds(), draw.Over, nil)
					images = append(images, imgData{signature: entrySig, img: dst})
					width += int64(dst.Bounds().Dx())
				}
			}
		}
		pageInfo := result.GetSearch().GetPageInfo()
		if !pageInfo.GetHasNextPage() || pageInfo.GetEndCursor() == "" {
			break
		}
		cursor := pageInfo.GetEndCursor()
		page = &client.PageInput{
			Size:   pageSize,
			Cursor: &cursor,
		}
	}

	logger.Info().Msgf("scanned %d entries, loaded %d images", counter, len(images))
	if len(images) == 0 {
		logger.Warn().Msg("no images loaded; nothing to render")
		return
	}

	targetArea := float64(*zoomHeight) * float64(width) * (1 + 0.05 / *aspectRatio)
	w := math.Sqrt(*aspectRatio * targetArea)
	h := targetArea / w
	intDx := int(w)
	intDy := int(h)
	logger.Info().Msgf("target area: %f, width: %d, height: %d", targetArea, intDx, intDy)

	rand.Shuffle(len(images), func(i, j int) { images[i], images[j] = images[j], images[i] })
	collage := image.NewRGBA(image.Rectangle{
		Min: image.Point{},
		Max: image.Point{X: intDx, Y: intDy},
	})

	row := 0
	posX := 0
	positions := map[string][]image.Rectangle{}
	for i := 0; i < len(images); i++ {
		posY := row * *zoomHeight
		img := images[i]
		logger.Info().Msgf("collage image #%d of %d", i+1, len(images))
		draw.Copy(collage,
			image.Point{X: posX, Y: posY},
			img.img,
			img.img.Bounds(),
			draw.Over,
			nil)
		positions[img.signature] = append(positions[img.signature], image.Rectangle{
			Min: image.Point{X: posX, Y: posY},
			Max: image.Point{X: posX + img.img.Bounds().Dx(), Y: posY + img.img.Bounds().Dy()},
		})
		posX += img.img.Bounds().Dx()
		if posX > intDx {
			posX = 0
			row++
			// repeat cropped image on the next row
			i--
		}
		if (row+1)**zoomHeight > intDy {
			logger.Info().Msgf("collage %d images of %d", i+1, len(images))
			break
		}
	}

	collagePNG := filepath.Join(collagePath, "collage.png")
	fp, err := os.Create(collagePNG)
	if err != nil {
		logger.Panic().Err(err).Msg("cannot create collage file")
	}
	logger.Info().Msgf("encoding collage: %d x %d", intDx, intDy)
	if err := png.Encode(fp, collage); err != nil {
		_ = fp.Close()
		logger.Panic().Err(err).Msg("cannot encode collage png")
	}
	if err := fp.Close(); err != nil {
		logger.Panic().Err(err).Msg("cannot close collage file")
	}

	collageJSON := filepath.Join(collagePath, "collage.json")
	fp, err = os.Create(collageJSON)
	if err != nil {
		logger.Panic().Err(err).Msg("cannot create collage json file")
	}
	if err := json.MarshalWrite(fp, positions); err != nil {
		_ = fp.Close()
		logger.Panic().Err(err).Msg("cannot marshal json")
	}
	if err := fp.Close(); err != nil {
		logger.Panic().Err(err).Msg("cannot close collage json file")
	}

	collageJSONL := filepath.Join(collagePath, "collage.jsonl")
	fp, err = os.Create(collageJSONL)
	if err != nil {
		logger.Panic().Err(err).Msg("cannot create collage jsonl file")
	}
	for signature, rects := range positions {
		jsonBytes, err := json.Marshal(map[string]any{
			"signature": signature,
			"rects":     rects,
		})
		if err != nil {
			_ = fp.Close()
			logger.Panic().Err(err).Msg("cannot marshal JSONL")
		}
		jsonBytes = append(jsonBytes, '\n')
		if _, err := fp.Write(jsonBytes); err != nil {
			_ = fp.Close()
			logger.Panic().Err(err).Msg("cannot store JSONL")
		}
	}
	if err := fp.Close(); err != nil {
		logger.Panic().Err(err).Msg("cannot close collage jsonl file")
	}

	sigFile := filepath.Join(collagePath, "signatures.txt")
	fp, err = os.Create(sigFile)
	if err != nil {
		logger.Panic().Err(err).Msg("cannot create signatures file")
	}
	for signature := range positions {
		if _, err := fp.Write([]byte(signature + "\n")); err != nil {
			_ = fp.Close()
			logger.Panic().Err(err).Msg("cannot store signatures")
		}
	}
	if err := fp.Close(); err != nil {
		logger.Panic().Err(err).Msg("cannot close signatures file")
	}
}
