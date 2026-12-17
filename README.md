# canvas-reader-mcp

Read-only Figma MCP server — connects through a Figma plugin instead of the REST API. No API token, no rate limits. Works with Cursor, Claude, GitHub Copilot, and any MCP-compatible client.

## Setup

**1. Download the server binary**

Grab the archive for your platform from [GitHub Releases](https://github.com/hmstudio-labs/canvas-reader/releases), extract it, and put `canvas-reader-mcp` on your `PATH` (or note its full path).

**2. Configure your MCP client**

```bash
claude mcp add -s project canvas-reader-mcp -- /path/to/canvas-reader-mcp
```

Or `.mcp.json` / `.vscode/mcp.json`:

```json
{
  "mcpServers": {
    "canvas-reader-mcp": {
      "command": "/path/to/canvas-reader-mcp"
    }
  }
}
```

**3. Install the Figma plugin**

Download `plugin.zip` from the same release and unzip it (or build from source with `make build-ts`). Then:

1. In Figma Desktop: **Plugins → Development → Import plugin from manifest**
2. Select the extracted `manifest.json`
3. Run the plugin inside any Figma file — it connects to the server at `127.0.0.1:1994` (click the address in the plugin to change it)

## Tools (21)

| Tool | Description |
|------|-------------|
| `get_document` | Full current page tree |
| `get_metadata` | File name, pages, current page |
| `get_pages` | All pages (IDs + names) |
| `get_selection` | Currently selected nodes |
| `get_node` | Single node by ID |
| `get_nodes_info` | Multiple nodes by ID |
| `get_design_context` | Depth-limited tree with `detail` level and component dedupe |
| `search_nodes` | Find nodes by name/type in a subtree |
| `scan_text_nodes` | All text nodes in a subtree |
| `scan_nodes_by_types` | Nodes matching a type list |
| `get_viewport` | Viewport center, zoom, visible bounds |
| `get_styles` | Paint, text, effect, grid styles |
| `get_variable_defs` | Variable collections and values |
| `get_local_components` | Components and component sets |
| `get_annotations` | Dev-mode annotations |
| `get_fonts` | Fonts used on the current page |
| `get_reactions` | Prototype reactions on a node |
| `get_screenshot` | Base64 image export |
| `save_screenshots` | Export images to disk |
| `export_frames_to_pdf` | Multi-page PDF from frames |
| `export_tokens` | Design tokens as JSON or CSS |

Hidden layers are excluded from results.

## Development

```bash
make test        # Go tests + plugin (bun) tests
make build       # Go binary + plugin dist
```

Requires Go 1.26+ and [bun](https://bun.sh).

## License

MIT
