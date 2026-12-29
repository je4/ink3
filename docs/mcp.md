# MCP Server Reference

RevCatFront embeds a **Model Context Protocol (MCP)** server (`pkg/server/mcp.go`) mounted at `/mcp/*` using the official Go SDK (`github.com/modelcontextprotocol/go-sdk/mcp`) over **Streamable HTTP**.

## Connecting with MCP Inspector

```bash
npx @modelcontextprotocol/inspector --server-url https://localhost:8445/mcp/ --transport http
```

## Architecture & Request Flow

```mermaid
sequenceDiagram
    actor AI as AI Client / MCP Inspector
    participant Gin as Gin Router (/mcp/*)
    participant MCP as StreamableHTTPHandler\nmcp.NewServer
    participant Ctrl as Controller
    participant RevCat as RevCat GraphQL API
    participant MD as Indexed Markdown Pages

    AI->>Gin: POST /mcp/ (JSON-RPC tool or resource call)
    Gin->>MCP: Delegate via gin.WrapH
    alt Description tool or resource template
        MCP->>Ctrl: getCollectionDescription / getEstateDescription / getTopicDescription
        Ctrl->>MD: Lookup in ctrl.markdowns (by title or ID)
        MD-->>Ctrl: Markdown content
    else search / get_search / detail / get_detail / get_categories
        MCP->>Ctrl: search / getDetail / getCategories
        Ctrl->>RevCat: GraphQL Query (with ACL filters & baseFilter)
        RevCat-->>Ctrl: Matching entries & facets
    end
    Ctrl-->>MCP: Structured JSON result + Markdown TextContent / EmbeddedResource
    MCP-->>AI: MCP JSON-RPC response
```

## Resource Templates

| URI Template | Name | MIME Type | Description |
| :--- | :--- | :--- | :--- |
| `collection://{title}` | `collection_description` | `text/markdown` | Returns the Markdown description for a collection by URL-unescaped title. |
| `estate://{title}` | `estate_description` | `text/markdown` | Returns the Markdown description for an estate/holding by URL-unescaped title. |
| `topic://{title}` | `topic_description` | `text/markdown` | Returns the Markdown description for a topic by URL-unescaped title. |

Missing resources return `mcp.ResourceNotFoundError`.

## Registered Tools

All tools are registered through the helper `addTool`, which automatically derives and normalizes JSON input/output schemas from the Go argument and result structs.

| Tool Name | Input Struct | Output Struct | Description |
| :--- | :--- | :--- | :--- |
| `get_collections` | `struct{}` | `GetCollectionsResult` | Lists configured (or Markdown-derived) collections with `id` and `title`. |
| `get_collection_description` | `DescriptionArgs` (`title`, `id`) | `DescriptionResult` | Returns the collection's Markdown description as both an `EmbeddedResource` (`collection://...`) and structured JSON. |
| `get_estates` | `struct{}` | `GetEstatesResult` | Lists configured (or Markdown-derived) estates with `id` and `title`. |
| `get_estate_description` | `DescriptionArgs` (`title`, `id`) | `DescriptionResult` | Returns the estate's Markdown description as both an `EmbeddedResource` (`estate://...`) and structured JSON. |
| `get_topics` | `struct{}` | `GetTopicsResult` | Lists configured (or Markdown-derived) topics with `id` and `title`. |
| `get_topic_description` | `DescriptionArgs` (`title`, `id`) | `DescriptionResult` | Returns the topic's Markdown description as both an `EmbeddedResource` (`topic://...`) and structured JSON. |
| `get_categories` | `GetCategoriesArgs` | `GetCategoriesResult` | Queries RevCat for a `category.keyword` facet aggregation (up to 1,000 categories) and returns names and counts. |
| `search` / `get_search` | `SearchArgs` | `SearchResult` | Searches the catalog with query syntax, facet filters, and offset/cursor pagination. Returns Markdown summary text plus structured JSON. |
| `detail` / `get_detail` | `DetailArgs` | `DetailResult` | Fetches full entry metadata, persons, notes, references, and media URLs by `signature` (or `id`) and optional `lang`. |

> **Aliases**: Both `search` / `get_search` and `detail` / `get_detail` are registered identically to accommodate different client naming conventions.

## `search` / `get_search` Parameters & Query Syntax

| Field | Type | Default | Notes |
| :--- | :--- | :--- | :--- |
| `query` | `string` | `""` | Primary query string (parsed by `parseQuery`). |
| `search` | `string` | `""` | Alias accepted for compatibility with search clients. |
| `collections` | `[]string` | `nil` | Exact collection titles (from `get_collections`). |
| `topics` | `[]string` | `nil` | Exact topic titles (from `get_topics`). |
| `estates` | `[]string` | `nil` | Exact estate titles (from `get_estates`). |
| `from` | `int64` | `0` | 0-based offset for offset pagination. |
| `pageSize` | `int64` | `36` | Number of results per page. |
| `cursor` | `string` | `""` | End cursor token from `pageInfo.endCursor`. |

The tool description is generated dynamically by `buildSearchToolDescription(ctrl.fieldMapping)`. It documents all supported query operators (free text, phrases, `AND`/`OR`/`NOT`, `&&`/`||`/`!`, `+`/`-`, parentheses, `field:value`) and lists either the configured `fieldmapping` keys or the default set (`author`, `title`, `category`, `collection`, `signature`, `abstract`, `fulltext`).

## `detail` / `get_detail` Parameters

| Field | Type | Notes |
| :--- | :--- | :--- |
| `signature` | `string` | Archive/catalog signature of the entry. |
| `id` | `string` | Alternative identifier field mapped to signature lookup. |
| `lang` | `string` | Preferred language code for localized metadata fields. |
