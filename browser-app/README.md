# browser-app starter

A multi-user web app on Looprig in one process: sign in, create agent
sessions, watch replies stream word by word with reasoning and live tool
steps, approve the agent's file writes from the browser, and send more
input. Reload the page, or restart the process, and every conversation is
still there. It is a starting point to copy and change, not a library.

```mermaid
%%{init: {"theme": "dark"}}%%
flowchart LR
  B["Browser<br/>React + @looprig/react"] -- "REST /v1 + ClientLink WebSocket" --> F[Factory]
  F -- "HostLink WebSocket (loopback)" --> H["Host<br/>(in-process)"]
  H --> R["harness rig<br/>file tools + current_time"]
  F --> C[("data/control<br/>SessionStore")]
  H --> C
  R --> J[("data/journal/dev<br/>harness journal")]
  R --> W[("data/workspaces/dev/&lt;session&gt;")]
  F -. "reads /journal" .-> J
```

| Piece | What it is here |
|---|---|
| `github.com/looprig/stack` | The whole composition in one call (`app.go`): Factory (public API, browser realtime link, CSRF, command admission and placement), one in-process pooled Host, and the Host runtime adapter. Factory still reaches the Host over a loopback WebSocket, exactly as it would a remote Host. |
| Agent (`agent.go`) | A harness loop with `Glob`, `Grep`, `ReadFile`, `EditFile`, `WriteFile` (`github.com/looprig/tools`) and a `current_time` tool, working in a private directory per session. |
| Access gate | `loop.WithWorkspaceAccess`: reads in the session's directory run; a write there opens a permission gate that any signed-in viewer answers in the browser (Approve / Approve always / Deny); everything else is denied. `LOOPRIG_READ_ONLY=1` uses `loop.WithReadOnlyAccess` and drops the write tools. |
| Storage | `stack/localdisk`: `fsstore` roots under `data/`, adapted with `storage.WithBoundedBlobReaders`, plus `data/snapshots` for workspace snapshots. |
| Identity | **Development only**: `stack/devauth`, any username plus a shared token. |
| UI | `web/`, Vite + React + TypeScript on `@looprig/client` and `@looprig/react` 0.3.0 from npm, embedded into the binary. |

## Get it

Requires Go 1.26.11 or later and Node 22 or later.

```sh
go run golang.org/x/tools/cmd/gonew@latest github.com/looprig/starters/browser-app example.com/myapp
cd myapp
```

`gonew` copies this module into `./myapp` and renames it to
`example.com/myapp`. Everything is in package `main`.

## Run it without a key

```sh
(cd web && npm ci && npm run build)   # once; Go embeds web/dist
go run .
```

```text
WARN msg="DEVELOPMENT IDENTITY: this process accepts development credentials ..."
browser-app listening on http://127.0.0.1:8080 (model inferencetest/scripted, data in .../data)
DEV sign-in (development only): http://127.0.0.1:8080/dev/login, any username, token $(cat .../data/dev-token)
```

The dev token is a credential, so it is never printed: it is written to
`data/dev-token` (mode 0600), or taken from `LOOPRIG_DEV_TOKEN` if you set
it (at least 16 bytes; it then stays the same across restarts).

Open the URL, sign in with any username and the token, and create a session.
The keyless scripted model reasons for a moment, calls `current_time`, and
streams a reply that quotes your message. Start a session with
`write notes.txt hello` and the model asks to write that file: an approval
card appears, and the file lands in `data/workspaces/dev/<session>/` only
after someone approves. Sign in as a second user in another browser: both can
open the same session, watch it live, and answer its gates.

`go run .` works before the UI is built too: the API is up, and the page tells
you to build the UI.

### Drive it with curl

```sh
T="alice:$(cat data/dev-token)"
SID=$(uuidgen | tr A-Z a-z); CID=$(uuidgen | tr A-Z a-z)
curl -H "Authorization: Bearer $T" -H 'Content-Type: application/json' \
  -d '{"version":1,"command_id":"'$CID'","session_id":"'$SID'","agent_id":"assistant","blocks":[{"type":"text","Text":"write hello.txt hi"}]}' \
  http://127.0.0.1:8080/v1/sessions
curl -H "Authorization: Bearer $T" http://127.0.0.1:8080/v1/sessions/$SID/gates     # the pending write
# answer it: POST /v1/sessions/$SID/gates/<gate_id> with
#   {"version":1,"command_id":"<new uuid>","session_id":"$SID","gate_id":"<gate_id>",
#    "action":"Approve","values":{},"expected_open_journal_seq":<opened_journal_seq>}
curl -H "Authorization: Bearer $T" http://127.0.0.1:8080/v1/sessions/$SID/journal
```

A bearer request skips CSRF; the browser uses the `looprig_dev` cookie and
Factory's CSRF token instead. Note the block field is `Text`, Core's
content-block encoding.

### Work on the UI

```sh
go run .                 # terminal 1: Factory on :8080
cd web && npm run dev    # terminal 2: Vite on :5173, proxying /v1 and /dev to :8080
```

Open http://localhost:5173. `FACTORY_URL` points the proxy elsewhere.

## Run it with a real model

The same variables as the cli-agent starter:

| Variable | Meaning |
|---|---|
| `LOOPRIG_PROVIDER` | `openai`, `anthropic`, `ollama`, `llama.cpp`, `lmstudio`, or another provider that `llm`'s `auto.New` can construct from a model and one key (`openrouter`, `groq`, `google`, ...). Unset means the scripted model. |
| `LOOPRIG_MODEL` | The provider's model name. |
| `LOOPRIG_API_KEY` | The key. Local providers need none. |
| `LOOPRIG_BASE_URL` | Optional: an OpenAI-compatible endpoint, or a non-default local port. |
| `LOOPRIG_API_FORMAT` | Optional: `openai`, `openai-responses`, `anthropic` or `gemini`. Set it for a provider that does not speak the default (`anthropic` for Anthropic, `openai` otherwise): `gemini` for `google`, `openai-responses` for `azure`, `anthropic` for `minimax` and `google-vertex-anthropic`. |
| `LOOPRIG_CONTEXT_WINDOW` | Optional: context window in tokens (default 128000). |

```sh
LOOPRIG_PROVIDER=anthropic LOOPRIG_MODEL=claude-sonnet-4-5 LOOPRIG_API_KEY=... go run .
LOOPRIG_PROVIDER=ollama LOOPRIG_MODEL=qwen3 go run .
```

Two providers need a code change in `provider.go`: `auto.New` refuses
`bedrock`, which needs AWS SigV4 credentials (`bedrock.New`), and `phala`,
which needs an attestation acceptance policy (`phala.New`). Providers whose
credential is not a static API key (`google-vertex`, `github-copilot`,
`gitlab`, `sap-ai-core`, `snowflake-cortex`) receive `LOOPRIG_API_KEY` as an
already-issued token; the starter does not obtain or refresh it.

Other settings: `LOOPRIG_ADDR` (default `127.0.0.1:8080`), `LOOPRIG_DATA`
(default `./data`), `LOOPRIG_DEV_TOKEN`, `LOOPRIG_READ_ONLY=1`.

## Files

| File | What it does |
|---|---|
| `main.go` | Environment, signals, the HTTP server, the shutdown budget. |
| `app.go` | The composition: `localdisk` storage, `devauth`, the agent, `stack.Start`. |
| `agent.go` | The rig each session runs: tools, access gate, workspace, `current_time`. |
| `provider.go` | Model selection from the environment, and the keyless script. |
| `ui.go` | Serves the embedded `web/dist` with an SPA fallback. |
| `app_test.go` | Boots the app; creates a session and sends input over REST; reads the journal; answers a write gate through Factory and checks the file; restarts over the same data and restores; refuses a legacy data directory. |
| `web/` | The React app: session list, transcript with live previews, approval cards, composer. |

## Test

```sh
GOWORK=off go test -race ./...
(cd web && npm ci && npm run typecheck && npm run build)
```

## Before you ship it

- **Identity:** replace `stack/devauth`. Give `stack.Options.Identity` an
  `identity.Verifier` over your identity provider (a signed session cookie or
  an OIDC token) and a `factory.Authorizer` with real ownership rules; today
  every user in the tenant can read, drive and approve writes in every
  session. Then drop `AllowDevelopmentIdentity`. The CSRF `SharedKey` must be
  the same bytes in every replica, and `Origins` must list your real origin.
- **Storage:** `localdisk` is `fsstore` for one process on one machine. For
  several processes use backends that implement `storage.BlobReaderLifecycle`
  natively (`natsstore`, or `pgstore` with `s3store`) for the control store,
  each tenant's journal and the workspace snapshots, and move Hosts out with
  `stack.RemoteHosts{}` plus `stack.ServeHost`. Session workspaces then need
  storage every Host can reach.
- **Termination grace:** give `Stop` and your platform (Kubernetes
  `terminationGracePeriodSeconds`, systemd `TimeoutStopSec`) more than the
  Host drain's `Grace + 2×IdleBoundary`, which is 20 seconds at the stack
  defaults (`shutdownBudget` in `main.go` is 30). A session waiting at an
  approval gate is not idle, so its release waits out the whole `Grace`
  before the Host abandons it with the gate preserved for the next start; a
  shorter budget kills the process mid-abandon. If you raise
  `stack.Limits.Host.Drain`, raise both.
- **Approvals:** "Approve always" lasts for that session while the process
  runs. Keep it across restarts with a durable `gate.RuleStore` in
  `loop.WorkspaceAccess.Rules`.
- **Commands:** `WithWorkspaceAccess` denies `command.execute`. If you add a
  Bash tool, run it under `github.com/looprig/sandbox`, call `sandbox.Init()`
  as the first statement of `main`, and declare the tool's capture safety
  honestly in `app.go`.
- **Compatibility:** change `compatibilityID` in `app.go` when a new build
  cannot restore an old journal.
- **Data directories** use fsstore's v0.6.0 layout. An older directory is
  refused with "move or delete": there is no migration, and retrying cannot
  help.
