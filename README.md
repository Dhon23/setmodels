# setmodels

A tiny Go web app: fetch the `/models` endpoint of any OpenAI-compatible
provider, browse the list, and copy-paste ready-made config snippets for
agent tools (**goose**, **dsh**, **opencode**).

## Run

    go build -o setmodels .
    ./setmodels -addr  :8090 (loopback only — `setmodels -addr 127.0.0.1:8090`)

Open http://localhost:8090 — or use the terminal UI on the same binary:

    ./setmodels tui

Both frontends share one server-side state file
(`~/.config/setmodels/state.json`, override with `SETMODELS_STATE`): config
tabs, active tab, preview views, and one provider session per preset
(Provider ID, form fields and last-fetch cache). Switching preset starts
that preset's own clean session, and checking models writes only the
active tab by default — tick **Apply to all tabs** (web) or press `w`
(TUI) to write every tab whose Provider ID matches the session. Either
way one provider's models can never overwrite another provider's config
(goose keeps one file per provider). The server enforces this too: a
mismatched `POST /api/apply` is rejected with 409 and writes nothing. The
provider API key is never written there — it stays in memory only
(browser session / TUI process).

### TUI keys

Press **`h`** for the full key list (grouped overlay; `esc` closes).
Essentials: `←/→` switch config · `n` new · `e` edit · `b` backup · `d`
remove (twice to confirm) · `p` provider form · `f` fetch · `space` toggle
+ apply immediately · `w` apply scope (active tab/all tabs) · `s` sort ·
`/` filter · `tab` switch pane · `r` raw/formatted preview · `q` quit.
Narrow terminals stack the panes; `Tab` moves between them.

## How it works

- **Left panel** — pick a preset (Kenari, OpenAI, OpenRouter, Groq, Ollama,
  LM Studio, or Custom), adjust base URL / models path, optionally paste an
  API key, and hit *Fetch models*. The server proxies the request (no CORS
  issues) and sends the key as `Authorization: Bearer` + `x-api-key`.
- Click a model to generate configs. The key is only held in page memory;
  it is never logged or stored.
- **Right panel** — the *Output Preview* shows the generated config for the
  selected tool with line numbers and syntax highlighting, plus a Copy
  button.

## Generated configs

| Tool | File | Notes |
|------|------|-------|
| goose | `~/.config/goose/config.yaml` | openai-compatible provider, key via env var |
| dsh | `~/.dsh/settings.json` | provider block + defaultProvider/defaultModel |
| opencode | `~/.config/opencode/opencode.json` | `@ai-sdk/openai-compatible`, key as `{env:VAR}` |

Every snippet reads the API key from an environment variable (prefilled
per preset, e.g. `KENARI_API_KEY`) — no secrets land in config files.

## API

- `POST /api/fetch` `{baseUrl, path, apiKey}` → `{models:[{id,owned_by}]}`
- `POST /api/config` `{provider, baseUrl, model, envVar}` → `{snippets:[{tool,format,content}]}`

Single binary, no external dependencies; the UI is embedded via `go:embed`.


The web UI binds to loopback by default and rejects non-local Host / bad Origin headers, because its API can read and write the config files you point it at.
