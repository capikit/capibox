# The panel of capibox

What a browser shows: a SvelteKit app built into static files, which the Go
program embeds (`internal/ui`) and serves. It talks to the server only through
`/api/v1`. How a screen is written and checked is in
[docs/development.md](../../../docs/development.md#the-panel).

Only `bun` is used (never node, npm or npx):

```sh
bun install
bun run dev        # http://localhost:5173, against the server at http://127.0.0.1:7171
CAPIBOX_API=http://127.0.0.1:7999 bun run dev   # against another one

bun run check      # types
bun test src       # unit tests
bun run lint
bun run build      # what the program embeds
bun run e2e        # the panel in a browser, against a server of its own (e2e/serve.sh)
CAPIBOX_BIN=../../../dist/capibox bun screenshots/guide.mjs   # the pictures of the docs (docs/images)
```
