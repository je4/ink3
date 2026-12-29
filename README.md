# RevCatFront

**Revolving Histories – Catalogue Frontend** (`github.com/je4/ink3/v2`)

RevCatFront is the Go web frontend and Model Context Protocol (MCP) server for the **RevCat** cultural heritage catalogue. It renders localized HTML and Markdown views using **Gin** and Go templates, enforces JWT and IP-based access control groups when querying the upstream RevCat GraphQL API, serves static assets and curated Markdown pages, signs protected mediaserver URLs, and exposes a Streamable HTTP **MCP server** for AI-assisted archive discovery.

## Features

- **Localized Web Frontend (`de`, `en`, `fr`, `it`)** with automatic language detection from the `lang` cookie and `Accept-Language` header, backed by `go-i18n` TOML catalogs (embedded defaults in `config/`).
- **Faceted Search & Multi-View Rendering**: `/grid`, `/table`, and `/list` views supporting free-text, phrase, boolean (`AND`/`OR`/`NOT`, `&&`/`||`/`!`, `+`/`-`), parenthesized groups, and `field:value` filters parsed via `participle/v2`.
- **Entry Detail & Export Endpoints**: HTML detail pages (`/detail/:signature/:lang`), raw JSON (`/detailjson/:signature/:lang`), Markdown text export (`/detailtext/:signature/:lang`), collection text index (`/detailtextlist/:collection` via Directus), and embedded **Foliate.js** EPUB viewer (`/foliateviewer`).
- **Interactive Zoom Collage**: coordinate-to-signature lookup (`/zoom/signature/:PosX/:PosY`) and exhibition-ready zoom view (`/zoom/:lang`), with optional `zoomonly` mode.
- **Model Context Protocol (MCP) Server (`/mcp/*`)**: Streamable HTTP endpoint exposing catalog discovery tools (`get_collections`, `get_estates`, `get_topics`, `get_categories`, `search`/`get_search`, `detail`/`get_detail`) and Markdown resource templates (`collection://`, `estate://`, `topic://`).
- **JWT & Location-Based Access Control**: validates SSO/OIDC JWTs from `Authorization: Bearer`, `?token=`, or the `token` cookie, re-issues 8-hour HS512 session cookies, augments groups from configured CIDR `[[locations]]`, and propagates signed group claims to upstream RevCat GraphQL requests.
- **Signed Mediaserver URLs & Local Cache Proxy**: generates HS256-signed media URLs via template helpers, accompanied by `cmd/mediaservercache` for encrypted local media caching and pre-warming.
- **Curated Markdown Pages (`/pages/*`)**: renders GitHub Flavored Markdown with YAML front matter (`goldmark`) and automatically builds collection, estate, and topic facets when not explicitly defined in TOML.
- **Embedded Defaults & TLS**: ships with embedded `config/revcatfront.toml`, i18n catalogs, and self-signed localhost TLS certificates (`data/certs/`).

## High-Level Architecture

```mermaid
flowchart LR
    Browser[Browser / User] -->|HTTPS / HTTP| Gin
    MCPClient[AI / MCP Client] -->|Streamable HTTP /mcp/*| Gin
    BasicUser[Basic Auth / SSO User] -->|Bearer / Cookie / ?token=| Gin

    subgraph RevCatFront["RevCatFront Server (cmd/revcatfront)"]
        Gin[Gin Router & Middleware\npkg/server/controller.go]
        Auth[AuthHandler & Location CIDR\npkg/server/auth.go]
        Templates[Go HTML/Text Templates\npkg/server/templates.go]
        Parser[Participle Query Parser\npkg/server/queryparser.go]
        MCP[MCP Server\npkg/server/mcp.go]
        MD[Markdown Indexer & Renderer\ngoldmark + YAML]

        Gin --> Auth
        Auth --> Templates
        Auth --> Parser
        Auth --> MCP
        Auth --> MD
    end

    RevCatFront -->|GraphQL + Bearer.HS512_JWT| RevCat[(RevCat GraphQL API)]
    RevCatFront -.->|Optional collection list| Directus[(Directus CMS)]
    RevCatFront -.->|Optional embeddings| OpenAI[(OpenAI API)]
    Browser -->|Signed HS256 URL| MediaSrv[(Mediaserver / mediaservercache)]
```

## Quick Start

### Prerequisites

- **Go 1.27** (as specified in `go.mod`)
- Access to a running **RevCat GraphQL API** endpoint
- Local template and static asset directories (configured via `templates` and `staticfiles` in TOML, typically from the sibling `ink3web` repository)

### Build and Run

```bash
# Run with embedded default config
go run ./cmd/revcatfront

# Run with an external TOML configuration file
go run ./cmd/revcatfront -config /path/to/revcatfront.toml

# Force plain HTTP instead of HTTPS (useful behind a reverse proxy)
go run ./cmd/revcatfront -config /path/to/revcatfront.toml -http
```

With the default embedded configuration (`config/revcatfront.toml`), the server listens on `https://localhost:8445`:

- Web frontend: `https://localhost:8445/`
- Version check: `https://localhost:8445/version`
- MCP endpoint: `https://localhost:8445/mcp/`

### Run Tests

```bash
go test ./...
```

### Docker

```bash
docker build -t revcatfront:latest .
docker run --rm -p 8445:8445 \
  -v /path/to/revcatfront.toml:/config/revcatfront.toml:ro \
  -v /path/to/data:/app/data \
  revcatfront:latest
```

## Project Layout

```text
revcatfront/
├── cmd/
│   ├── revcatfront/        # Main HTTP/HTTPS frontend & MCP server binary
│   ├── mediaservercache/   # Encrypted local mediaserver cache & pre-warmer
│   └── vocLang/            # Vocabulary TOML slug generator CLI
├── config/                 # Embedded default TOML config, i18n catalogs, and embed.go
├── data/certs/             # Embedded fallback localhost TLS certs and CA
├── docs/                   # Comprehensive Markdown documentation & Mermaid diagrams
├── docker/pki/             # Pinned SSH known_hosts and bastion ssh_config for deploys
├── pkg/
│   ├── appconfig/          # Shared TOML config structs and generic LoadTOMLConfig
│   └── server/             # Gin controller, auth, handlers, templates, query parser, MCP
├── Dockerfile              # Multi-stage Go 1.27 -> Alpine container build
├── LICENSE                 # Apache License 2.0
└── NOTICE                  # Copyright and attribution notice
```

## Documentation

- [Architecture & Data Flows](docs/architecture.md) — Component overview, authentication & JWT propagation, Markdown indexing, mediaserver URL signing, and TLS handling.
- [Routes, Search & Templates](docs/routes-and-api.md) — Complete HTTP route reference, search query parser syntax and pipeline, custom template functions, and i18n workflow.
- [MCP Server Reference](docs/mcp.md) — Streamable HTTP transport, registered resource templates, tools, schemas, and Inspector instructions.
- [CLI Tools, Configuration & Deployment](docs/cli-and-config.md) — All `cmd/` utilities, `mediaservercache` architecture, TOML configuration reference, Docker build, and CI/CD pipelines.
- [i18n Maintenance Notes](config/i18n.md) — Quick `goi18n merge` commands for updating translation catalogs.

## License

Licensed under the **Apache License, Version 2.0**. See [LICENSE](LICENSE) and [NOTICE](NOTICE) for details.
