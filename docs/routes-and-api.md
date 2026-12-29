# Routes, Search & Templates

This document covers all HTTP endpoints exposed by `pkg/server`, the search query parser grammar and transformation pipeline, the template loading and helper system, and internationalization (i18n).

## HTTP Route Reference

| Method | Path | Handler | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/version` | inline | Returns JSON `{"version": "<server.Version>"}`. |
| `GET` | `/` | `redirectExternalWithLang` | Temporary redirect (307) to `<externaladdr>/<lang>`. |
| `GET` | `/:lang` | `zoomOrHandler(indexPage)` | Renders the catalog home page with collection, catalog, and media-type facet counts (or redirects to `/zoom/:lang` if `zoomonly = true`). |
| `GET` | `/impressum` | `redirectExternalWithLang` | Redirects to `<externaladdr>/impressum/<lang>`. |
| `GET` | `/impressum/:lang` | `zoomOrHandler(impressumPage)` | Renders the imprint page with collection and catalog counts. |
| `GET` | `/kontakt` | `redirectExternalWithLang` | Redirects to `<externaladdr>/kontakt/<lang>`. |
| `GET` | `/kontakt/:lang` | `zoomOrHandler(kontaktPage)` | Renders the contact page with collection and catalog counts. |
| `GET` | `/zoom` | `redirectExternalWithLang` | Redirects to `<externaladdr>/<lang>` preserving query parameters. |
| `GET` | `/zoom/:lang` | `zoomPage` | Renders the interactive zoom collage view (`?exhibition` flag supported). |
| `GET` | `/zoom/signature/:PosX/:PosY` | `zoomSignature` | Returns the JSON signature string whose bounding rectangle in `collage/collage.json` contains `(PosX, PosY)`. |
| `GET` | `/grid`, `/table`, `/list` | `redirectRelativeWithLang` | Redirects to `/<view>/<lang>` preserving query parameters. |
| `GET`, `POST` | `/grid/:lang`, `/table/:lang`, `/list/:lang` | `searchPage(c, view)` | Executes a faceted RevCat search and renders `search_grid.gohtml` with `Page` set to the selected view. |
| `GET` | `/detail/:signature` | inline | Redirects to `<detailAddr>/detail/<signature>/<lang>` (uses `searchAddr` for logged-in users). |
| `GET` | `/detail/:signature/:lang` | `detail` | Renders `detail.gohtml` for a catalog entry (`?iframe`, `?exhibition`, `?ki`, and search state params supported). Deduplicates parent category prefixes to keep the most specific categories. |
| `GET` | `/detailjson/:signature/:lang` | `detailJSON` | Returns the raw GraphQL `MediathekEntries` object as JSON. |
| `GET` | `/detailtext/:signature/:lang` | `detailText` | Renders `detail_text.gotmpl` with `Content-Type: text/markdown; charset=utf-8`. |
| `GET` | `/detailtextlist/:collection` | `detailTextList` | Streams plain-text `/detailtext/<sig>/<lang>` URLs for all entries in a Directus collection ID (requires `ctrl.dir`). |
| `GET` | `/foliateviewer?epub=...` | `foliateViewer` | Renders `foliatejsviewer.gohtml` pointing to `<mediaserverbase>/<media>/master`. |
| `GET` | `/pages/*any` | `pagePage` | Serves static files under `pagesfiles`, or renders `.md` files (defaulting trailing `/` to `readme.md`) with YAML front matter (`redirect` triggers HTTP 302). |
| `GET` | `/static/*` | `DefaultIndexFS` | Serves static frontend assets with directory `index.html` and PDF.js path rewriting. |
| `GET` | `/data/*` | `DefaultIndexFS` | Serves files from `datadir` (when configured). |
| `ANY` | `/mcp/*any` | `StreamableHTTPHandler` | Model Context Protocol endpoint (see [MCP Server Reference](mcp.md)). |

> **Note**: `Controller.qr` is implemented in `pkg/server/handler_detail.go` to stream PNG QR codes for a `?url=` query parameter, though QR codes in templates are normally rendered inline as base64 data URIs via the `qrCode` template function.

### Search Query Parameters (`/grid/:lang`, `/table/:lang`, `/list/:lang`)

| Parameter | Default | Description |
| :--- | :--- | :--- |
| `search` | `""` | Search query string parsed by `parseQuery`. |
| `searchtype` | `ALL` | One of `ALL`, `AUTHOR`, `ESTATE`, `TITLE`, `FULLTEXT`, `COLLECTION`, `SIGNATURE`. |
| `collections` | `""` | Comma-separated numeric collection IDs. |
| `catalogs` | `""` | Comma-separated numeric catalog IDs. |
| `medias` | `""` | Comma-separated numeric media-type IDs. |
| `vocabulary` | `""` | Comma-separated vocabulary tag strings (`AND`-combined on `tags.keyword`). |
| `from` | `0` | 0-based offset for offset pagination. |
| `pagesize` | `36` | Page size (applied when `cursor` is empty). |
| `cursor` | `""` | Cursor token for cursor-based pagination (overrides `from` / `pagesize`). |
| `sortField` | `""` | Optional RevCat sort field. |
| `sortOrder` | `ASC` | `ASC` or `DESC`. |
| `exhibition` | unset | Presence enables exhibition mode in template `baseData`. |
| `ki` | unset | Presence sets `KI = true` in template `baseData`. |

## Search Query Parser (`pkg/server/queryparser.go`)

User search queries are parsed with **participle/v2** to separate structured `field:value` filters from free-text and boolean search expressions before sending them to RevCat's GraphQL API.

```mermaid
flowchart LR
    Raw[Raw search string] --> Trim{Empty?}
    Trim -->|Yes| Empty["filter={}, query=''"]
    Trim -->|No| Parse[participle queryParser.ParseString]
    Parse -->|Error| Fallback[fallbackParseQuery regex]
    Fallback --> Out[filter map + cleaned query]
    Parse -->|AST| Extract[extractExpressions]
    Extract -->|key:value| FilterMap[filter map]
    Extract -->|"AND/&& -> +, OR/&#124;&#124; -> &#124;, NOT/! -> -"| Tokens[token slice]
    Tokens --> Sanitize[sanitizeTokens\nstrip dangling/duplicate ops]
    Sanitize --> Join[joinTokens\nformat spacing & parens]
    Join --> Out
    FilterMap --> Out
```

### Supported Syntax

- **Free text**: `Performance Basel`
- **Phrases**: `"Digital Art"`, `'John Doe'`
- **Boolean operators**: `AND` / `&&` → `+`, `OR` / `||` → `|`, `NOT` / `!` → `-`
- **Prefix operators**: `+required`, `-excluded`
- **Grouping**: `(Performance OR Konzert) AND NOT Basel`
- **Field filters**: `author:"John Doe"`, `category:Video` — extracted into the `filter` map and mapped to Elasticsearch fields via `fieldmapping` in TOML (unknown field names return HTTP 500 in `searchPage`).

## Template System (`pkg/server/templates.go`)

Templates are discovered from `templates` (`TemplateFS`) for `.gohtml` (HTML via `html/template`) and `.gotmpl` (plain text/Markdown via `text/template`).

### Loading Rule (`getTemplatesByPrefix`)

For any page prefix (e.g., `search_`, `detail_`, `index_`), the controller loads:
- All template files whose name starts with that prefix, **plus**
- All shared template files that contain **no underscore** (e.g., `head.gohtml`, `nav.gohtml`, `footer.gohtml`).
- Explicit exclusions prevent conflicting entry templates from overriding each other's `define` blocks.

When `templates` is non-empty, `TemplateDebug` is enabled, bypassing `templateCache` so template edits take effect immediately without restarting.

### Custom Template Functions

All [Sprig v3](https://masterminds.github.io/sprig/) functions are included, extended with:

| Function | Description |
| :--- | :--- |
| `vocTag` | Splits `voc:voc_<parent>:voc_<child>` into `[parent, child]`. |
| `qrCode` | Generates a transparent PNG QR code returned as a `data:image/png;base64,...` `template.URL`. |
| `langName` | Formats a source language code in the target language (`de`, `en`, `fr`, `it`). |
| `runeString` | Converts a `rune` to `string`. |
| `digits` | Splits an `int` into a slice of digit runes. |
| `ptrString` | Safely dereferences a `*string` (returns `""` if `nil`). |
| `staticRef` | Resolves `staticRef(type, id)` to a Markdown page path in `ctrl.markdowns`. |
| `toHTMLif` | Returns `template.HTML` only if the string contains non-wrapper HTML elements. |
| `toHTML`, `toURL`, `toJS`, `toJSStr` | Trusted-type casts for Go `html/template`. |
| `localize` | Looks up a message ID in the `go-i18n` bundle for a given language (falls back to the key). |
| `slug` | Converts text to an underscore-separated slug for a given language. |
| `map` | Finds the value for a key in `[]*client.KeyValueFragment`. |
| `calcAspectSize` | Exposes `CalcAspectSize(w, h, maxW, maxH)`. |
| `multiLang` | Converts `[]*client.MultiLangFragment` into `*translate.MultiLangString`. |
| `name` | Returns the current template name. |
| `nl2br` | Converts newlines to `<br>\n` unless the string already contains HTML tags. |
| `medialink` | Builds a mediaserver URL with optional HS256 JWT token. |
| `sortMediaItems` | Returns a copy of `[]*client.MediaItemFragment` sorted by `Name`. |

## Internationalization (i18n)

Supported languages are `de`, `en`, `fr`, and `it`. Language resolution follows two paths:

- **Redirects (`detectLang`)**: matches the `lang` cookie and `Accept-Language` header against the `i18n.Bundle` matcher, falling back to `"en"` if unsupported.
- **Explicit routes (`getLang`)**: reads `:lang` from the URL path and falls back to `"de"` if not present in the `i18n.Bundle`.

See `config/i18n.md` for the `goi18n merge` commands used to update `active.*.toml` and `translate.*.toml`.
