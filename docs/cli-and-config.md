# CLI Tools, Configuration & Deployment

This document covers the three binaries under `cmd/`, the complete TOML configuration schema for `revcatfront`, the Docker image, and the CI/CD deployment workflows.

## CLI Binaries

### 1. `cmd/revcatfront` — Main Web Frontend & MCP Server

```bash
go run ./cmd/revcatfront [flags]
```

| Flag | Default | Description |
| :--- | :--- | :--- |
| `-config` | `""` (embedded `config/revcatfront.toml`) | Path to an external TOML configuration file. |
| `-http` | `false` | Force plain HTTP instead of HTTPS (`protohttp = true`). |
| `-protohttp` | `false` | Alias for `-http`. |

The server listens for `SIGINT` and `SIGTERM` and shuts down gracefully with a 10-second timeout via `Controller.Stop()`.

### 2. `cmd/mediaservercache` — Encrypted Local Media Cache & Pre-Warmer

Provides an offline-capable, CFB-encrypted local cache and HTTPS server for mediaserver derivatives referenced by `collage/collage.json`.

```bash
# Pre-populate / migrate local cache files from upstream mediaserver
go run ./cmd/mediaservercache -config /path/to/revcatfront.toml -init

# Start the HTTPS cache server (listens on mediaserver.localaddr)
go run ./cmd/mediaservercache -config /path/to/revcatfront.toml
```

| Flag | Default | Description |
| :--- | :--- | :--- |
| `-config` | `""` (embedded `config/revcatfront.toml`) | Path to the TOML configuration file. |
| `-init` | `false` | Download and encrypt all derivatives for signatures in `<datadir>/collage/collage.json`. |

#### Cache Key & Migration Flow

```mermaid
flowchart TD
    Req[Request or -init path\ncol/sig/action/params...] --> Norm[Lowercase & sort param segments]
    Norm --> Hash[Compute SHA-1 hex digest]
    Hash --> Layout["Path: {basedir}/cache/{h0}/{h1}/{hash}.dat + .mime"]
    Layout --> Check{Mode?}
    Check -->|Serve| Stat{Exists?}
    Stat -->|Yes| Decrypt[prefixCrypt.NewDecryptReader\nhttp.ServeContent + Content-Type]
    Stat -->|No| Miss[404 cache miss]
    Check -->|-init| Legacy{Legacy path or\nunencrypted file?}
    Legacy -->|Yes| Migrate[Move to 2-level subdir &\nencrypt into .dat]
    Legacy -->|No| Cached{.dat + .mime exist?}
    Cached -->|Yes| Skip[Cache hit]
    Cached -->|No| Fetch[HTTP GET from mediaserverbase\nencrypt & save .dat + .mime]
```

Derivatives fetched by `-init` depend on media type:
- **Poster (`image`)**: `/resize/size200x200/formatPNG/autorotate`
- **Image**: `/resize/size800x400/formatJPEG/autorotate`, `/resize/size100x1000/formatPNG/autorotate`
- **Audio**: `$$poster/resize/size640x480/formatPNG/autorotate`, `$$web$$1/master`
- **Video**: `$$web/master` plus 600×480 aspect-scaled poster timeshot (`$$timeshot$$3`) and thumbnail timeshots at `3, 8, 12, 17, 22`
- **PDF**: `/master`

### 3. `cmd/vocLang` — Vocabulary Slug Generator

Reads vocabulary labels from a text file, trims blank lines, sorts and deduplicates them, and emits TOML entries with German-transliterated slug keys:

```bash
go run ./cmd/vocLang -f terms.txt
# Output example:
# voc_aktionskunst = "Aktionskunst"
```

## TOML Configuration Reference (`revcatfront.toml`)

Configuration is loaded via `pkg/appconfig.LoadTOMLConfig` with fallback to `revcatfront.toml` in the current working directory if the requested path does not exist. Secret fields use `configutil.EnvString` (supporting `%%ENV_VAR%%` placeholders).

### Top-Level Keys

| Key | Type | Default (`main.go`) | Description |
| :--- | :--- | :--- | :--- |
| `name` | `string` | `"performance"` | Instance name (also used in the MCP server name). |
| `localaddr` | `string` | `"localhost:81"` | Bind address for the HTTP/HTTPS listener. |
| `externaladdr` | `string` | `"http://localhost:81"` | Public base URL used in redirects and `Self` links. |
| `searchaddr` | `string` | `""` | Base URL for search views (and `DetailAddr` for logged-in users). |
| `detailaddr` | `string` | `""` | Base URL for detail links served to guest users. |
| `protohttp` | `bool` | `false` | Serve plain HTTP instead of TLS and downgrade `https://` URLs. |
| `tlscert` / `tlskey` | `string` | `""` | Paths to external TLS certificate and key PEM files. |
| `logfile` | `string` | `""` | Log output file path (empty writes to stdout). |
| `loglevel` | `string` | `"DEBUG"` | Zerolog level string. |
| `templates` | `string` | *(required)* | Directory containing `.gohtml` and `.gotmpl` templates. |
| `staticfiles` | `string` | *(required)* | Directory served at `/static`. |
| `pagesfiles` | `string` | `""` | Optional Markdown pages directory served at `/pages/*` and indexed for facets/MCP. |
| `datadir` | `string` | `""` | Optional data directory served at `/data`; must contain `collage/collage.json`. |
| `zoomonly` | `bool` | `false` | Redirects `/:lang`, `/impressum/:lang`, and `/kontakt/:lang` to `/zoom/:lang`. |
| `mode` | `string` | `"auto"` | Frontend display mode passed to templates. |
| `facetinclude` | `[]string` | `["voc:.*"]` | Regex patterns included in the `vocabulary` facet. |
| `facetexclude` | `[]string` | `[]` | Regex patterns excluded from the `vocabulary` facet. |
| `basefilter` | `string` | JSON array | JSON-encoded `[]*client.InFilter` always applied to index and search queries. |
| `fieldmapping` | `map[string]string` | `{}` | Maps query filter keys (e.g., `author`) to RevCat/Elasticsearch field names. |
| `jwtkey` | `EnvString` | `""` | Signing key for HS512 `GroupClaims` JWTs sent to RevCat. |
| `jwtalg` | `string` | `""` | Configured JWT algorithm identifier. |
| `openaiapikey` | `EnvString` | `""` | Optional API key enabling `openai.ClientV2` with a 256-entry LRU cache. |
| `mediaserverbase` | `string` | `""` | Base URL for generated media links. |
| `mediaserverkey` | `EnvString` | `""` | Secret key for signing HS256 mediaserver access tokens. |
| `mediaservertokenexp` | `Duration` | `0s` | Lifetime of signed mediaserver URL tokens. |

### Nested Sections

| Section | Fields | Purpose |
| :--- | :--- | :--- |
| `[revcat]` | `endpoint`, `insecure`, `apikey` (`EnvString`) | Upstream RevCat GraphQL endpoint configuration. |
| `[login]` | `jwtkey` (`EnvString`), `jwtalg` (`[]string`), `linktokenexp`, `url`, `issuer` | SSO/OIDC login URL and incoming JWT verification rules. |
| `[directus]` | `baseurl`, `token` (`EnvString`), `cachetime`, `catalogid` | Optional Directus CMS settings. |
| `[locale]` | `default`, `folder`, `available` (`[]string`) | Default language, optional external catalog directory (empty uses embedded `config.ConfigFS`), and enabled languages. |
| `[[auth]]` | `user`, `password` | Optional HTTP Basic Auth accounts applied globally. |
| `[[locations]]` | `group`, `networks` (`[]CIDR`) | IP ranges mapped to ACL group names injected into `User.Groups`. |
| `[[collections]]`, `[[catalogs]]`, `[[medias]]`, `[[estates]]`, `[[topics]]` | `id`, `identifier`, `title`, `url`, `image`, `contact`, `count` | Facet metadata entries (`collections`, `estates`, and `topics` fall back to indexed Markdown front matter when omitted). |
| `[mediaserver]` | `localaddr`, `externaladdr`, `tlscert`, `tlskey`, `basedir` | Used by `cmd/mediaservercache` only. |

## Docker & CI/CD

### Multi-Stage `Dockerfile`

1. **Builder stage (`golang:1.27`)**: downloads dependencies and builds a static binary with `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/revcatfront ./cmd/revcatfront`.
2. **Runner stage (`alpine`)**: installs `ca-certificates` and `tzdata`, copies the binary to `/app/revcatfront`, copies `config/` to `/config/`, creates `/app/cache` and `/app/data`, exposes port `8445`, and runs:

```text
/app/revcatfront -config /config/revcatfront.toml
```

### Automated Pipelines

- **GitHub Actions (`.github/workflows/docker-publish.yml`)**: triggers on `v*` tags (and manual `workflow_dispatch` restricted to `v*` refs).
  1. Builds and pushes multi-tag images (`semver`, `sha`, `latest`) to `ghcr.io/<repository>`.
  2. Connects to `v001340.fhnw.ch` via bastion jump host using pinned keys in `docker/pki/` (`known_hosts`, `ssh_config`) and restarts `revcat_front_v3` via `sudo systemctl restart`.
- **GitLab CI (`.gitlab-ci.yml`)**: triggers on `v*` tags and uses shared `fhnw-go-docker-deploy` components (`build`, `publish`, `deploy`) targeting `revcat_front` on `v001340.fhnw.ch`.
