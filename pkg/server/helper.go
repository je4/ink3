package server

import (
	"io"
	"net/url"
	"strings"

	"github.com/je4/revcat/v2/tools/client"
)

func parseSearchType(s string) client.SearchType {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case string(client.SearchTypeAuthor):
		return client.SearchTypeAuthor
	case string(client.SearchTypeEstate):
		return client.SearchTypeEstate
	case string(client.SearchTypeTitle):
		return client.SearchTypeTitle
	case string(client.SearchTypeFulltext):
		return client.SearchTypeFulltext
	case string(client.SearchTypeCollection):
		return client.SearchTypeCollection
	case string(client.SearchTypeSignature):
		return client.SearchTypeSignature
	default:
		return client.SearchTypeAll
	}
}

func parseSortOrder(s string) client.SortOrder {
	if strings.EqualFold(strings.TrimSpace(s), string(client.SortOrderDesc)) {
		return client.SortOrderDesc
	}
	return client.SortOrderAsc
}

func emptyIfNil(str *string) string {
	if str == nil {
		return ""
	}
	return *str
}

// parseFacetIdentifier splits an identifier like `cat:"foo"` into prefix and unquoted value.
func parseFacetIdentifier(identifier string) (prefix, value string, ok bool) {
	prefix, raw, found := strings.Cut(identifier, ":")
	if !found {
		return "", "", false
	}
	return prefix, strings.Trim(raw, "\" "), true
}

// copyQueryParams copies non-empty query parameters for the given keys from src.
func copyQueryParams(src url.Values, keys ...string) url.Values {
	dst := url.Values{}
	for _, k := range keys {
		if v := src.Get(k); v != "" {
			dst.Set(k, v)
		}
	}
	return dst
}

type nopWriteCloser struct {
	io.Writer
}

func (nopWriteCloser) Close() error { return nil }

func writeNopCloser(w io.Writer) io.WriteCloser {
	return nopWriteCloser{Writer: w}
}

type size struct {
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

func CalcAspectSize(width, height, maxWidth, maxHeight int64) size {
	aspect := float64(width) / float64(height)
	maxAspect := float64(maxWidth) / float64(maxHeight)
	if aspect > maxAspect {
		return size{
			Width:  maxWidth,
			Height: int64(float64(maxWidth) / aspect),
		}
	}
	return size{
		Width:  int64(float64(maxHeight) * aspect),
		Height: maxHeight,
	}
}
