# Architecture & Data Flows

This document describes the runtime architecture, request lifecycle, authentication and ACL group propagation, Markdown indexing, mediaserver URL signing, and TLS configuration of **RevCatFront**.

## Component Architecture

```mermaid
flowchart TB
    subgraph Entrypoints["cmd/"]
        Main[cmd/revcatfront\nMain server]
        Cache[cmd/mediaservercache\nMedia cache proxy]
        Voc[cmd/vocLang\nSlug CLI]
    end

    subgraph Config["Shared Configuration & Assets"]
        AppCfg[pkg/appconfig\nLoadTOMLConfig & structs]
        CfgFS[config/embed.go\nEmbedded TOML & i18n]
        CertFS[data/certs/embed.go\nEmbedded TLS certs]
    end

    subgraph Server["pkg/server"]
        Ctrl[Controller\ncontroller.go]
        Auth[AuthHandler & JWT\nauth.go]
        HIndex[Pages / Index / Zoom\nhandler.go]
        HSearch[Search Views\nhandler_search.go]
        HDetail[Detail / Text / JSON / EPUB\nhandler_detail.go]
        QP[Query Parser\nqueryparser.go]
        Tpl[Template Engine & FuncMap\ntemplates.go]
        DFS[DefaultIndexFS\ndefaultIndexFS.go]
        MCP[MCP Server\nmcp.go]
    end

    Main --> AppCfg
    Main --> CfgFS
    Main --> CertFS
    Main --> Ctrl
    Cache --> AppCfg
    Cache --> CfgFS
    Cache --> CertFS
    Cache --> Ctrl

    Ctrl --> Auth
    Ctrl --> HIndex
    Ctrl --> HSearch
    Ctrl --> HDetail
    Ctrl --> DFS
    Ctrl --> MCP
    HSearch --> QP
    HIndex --> Tpl
    HSearch --> Tpl
    HDetail --> Tpl
```

## Request & Authentication Lifecycle

Every incoming HTTP request passes through CORS (`AllowAllOrigins: true`), `AuthHandler`, and optional HTTP Basic Auth (when `[[auth]]` entries are configured in TOML).

### Token Extraction & Session Cookie Flow

1. `AuthHandler` looks for a JWT in the following priority order:
   1. `Authorization: Bearer <token>` header
   2. `?token=<token>` query parameter
   3. `token` HTTP-only cookie
2. The token signature is validated against `login.jwtkey` using only the algorithms listed in `login.jwtalg`.
3. The issuer (`iss`) must match `login.issuer` or `"revcatfront"`.
4. Location-derived groups are computed from `ctx.ClientIP()` against the CIDR ranges in `[[locations]]`.
5. Claim groups (`groups`, semicolon-delimited) are appended to the location groups, and the resulting `*User` is stored in the Gin context under `"user"`.
6. If the token did **not** originate from the cookie, `revcatfront` re-signs an HS512 session token (8-hour expiry, issuer `"revcatfront"`) and sets it as an `HttpOnly` cookie (`Max-Age` 1380 seconds, `Secure` when HTTPS is active).
7. On invalid or expired tokens, the cookie is cleared and the request is aborted with `401 Unauthorized`.

### Upstream RevCat GraphQL Group Propagation

`cmd/revcatfront/main.go` installs a `gqlgenc` request interceptor on the RevCat GraphQL client. For every outgoing GraphQL call, it extracts the request's `*server.User` (defaulting to `["global/guest"]`), signs a 5-minute HS512 `GroupClaims` JWT with `jwtkey`, and sends:

```text
Authorization: Bearer <revcat.apikey>.<signed_group_jwt>
```

If signing fails, it falls back to sending `Bearer <revcat.apikey>`.

```mermaid
sequenceDiagram
    actor User
    participant Gin as RevCatFront (AuthHandler)
    participant Handler as Route Handler
    participant GQL as RevCat GraphQL Client Interceptor
    participant RevCat as RevCat Backend

    User->>Gin: HTTP Request (Bearer / ?token= / Cookie)
    Gin->>Gin: Verify JWT (login.jwtkey, login.jwtalg, iss)
    Gin->>Gin: Resolve CIDR groups from [[locations]]
    Gin->>Gin: Merge claim.groups + location groups -> User
    alt Token was NOT from cookie
        Gin-->>User: Set-Cookie: token=<HS512 session JWT> (HttpOnly)
    end
    Gin->>Handler: Forward context with "user"
    Handler->>GQL: Execute GraphQL Search / MediathekEntries
    GQL->>GQL: Sign 5-min HS512 GroupClaims JWT (groups joined by semicolon)
    GQL->>RevCat: Authorization: Bearer <apikey>.<group_jwt>
    RevCat-->>GQL: ACL-filtered GraphQL response
    GQL-->>Handler: Typed client response
    Handler-->>User: Rendered HTML / JSON / Markdown
```

## Logged-In vs. Guest Address Routing

`getBaseData` and `/detail/:signature` switch the `DetailAddr` base URL depending on authentication state:

- **Guest users** (`User.IsLoggedIn() == false`): receive links rooted at `detailaddr`.
- **Authenticated users** (`User.IsLoggedIn() == true`, i.e., having any group other than sole `"global/guest"`): receive links rooted at `searchaddr`.

## Markdown Page Indexing & Facet Fallback

During `Controller.init()`, if `pagesfiles` (`PagesFS`) is configured, the controller walks the directory tree and indexes every `.md` file with non-empty body and metadata:

```mermaid
flowchart TD
    Walk[Walk PagesFS for *.md] --> Parse[parseMarkdown: strip BOM & YAML front matter]
    Parse --> Type{Determine itemType}
    Type -->|path contains topics/ or topictitle set| Topic[type = topic]
    Type -->|path contains estates/ or estatetitle set| Estate[type = estate]
    Type -->|path contains collections/ or collectiontitle set| Coll[type = collection]
    Type -->|meta type set| MetaType[use meta type]
    Topic --> Key[Index under lowercase itemType.title]
    Estate --> Key
    Coll --> Key
    MetaType --> Key
    Key --> Fallback{TOML facet list empty?}
    Fallback -->|Yes| Build[buildFacetItemsFromMarkdowns\nsort by Id/Title & assign missing IDs]
    Fallback -->|No| Keep[Use configured TOML facet list]
```

This indexed map (`ctrl.markdowns`) powers both:
- The `staticRef` template helper (linking collections/estates/topics to their Markdown page).
- The MCP resource templates (`collection://`, `estate://`, `topic://`) and description lookup tools.

## Mediaserver URL Signing

`Controller.mediaLink(uri, action, param, token)` translates internal `mediaserver:<collection>/<signature>` URIs into HTTP URLs under `mediaserverbase`:

1. Parses collection and signature with `^mediaserver:([^/]+)/([^/]+)$`.
2. Splits and lexicographically sorts `param` segments for canonical token subjects.
3. Formats `<mediaserverbase>/<collection>/<signature>/<action>/<param>`.
4. When `token == true`, appends `?token=<HS256 JWT>` signed with `mediaserverkey` and expiring after `mediaservertokenexp`:
   - `sub`: `mediaserver:<collection>/<signature>/<action>/<sorted_params>` (lowercased by `NewJWT`)
   - `aud`: `"mediaserver"`
   - `iss`: `"mediathek"`

## TLS & HTTP Modes

- **HTTP mode** (`protohttp = true` in TOML, or `-http` / `-protohttp` CLI flag): disables TLS and rewrites `https://` prefixes on `externaladdr`, `searchaddr`, and `detailaddr` to `http://`. Cookies are marked non-`Secure`.
- **External TLS**: when `tlscert` (and `tlskey`) is configured and HTTP mode is off, the X.509 key pair is loaded from disk.
- **Embedded fallback TLS**: when `tlscert` is empty and `externaladdr` starts with `https://`, the server loads the embedded self-signed `localhost.cert.pem` and `localhost.key.pem` from `data/certs/`.

## Static Assets & PDF.js Path Rewriting

`DefaultIndexFS` wraps `http.FS(staticFS)` (mounted at `/static`) and `http.FS(dataFS)` (mounted at `/data`). It serves `index.html` for directory requests and rewrites legacy PDF.js asset requests (`/pdfjs/lib/...` and `/pdfjs/core/...`) to `/pdfjs/lib/ui/...` and `/pdfjs/lib/core/...` if the original path does not exist.
