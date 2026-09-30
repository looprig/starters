# looprig/starters

Complete, runnable Looprig programs to copy and change. Each is its own Go
module; take one with [`gonew`](https://pkg.go.dev/golang.org/x/tools/cmd/gonew),
which copies it and renames the module:

```sh
go run golang.org/x/tools/cmd/gonew@latest github.com/looprig/starters/cli-agent example.com/myapp
go run golang.org/x/tools/cmd/gonew@latest github.com/looprig/starters/browser-app example.com/myapp
```

| Starter | What it is | Built on |
|---|---|---|
| [`cli-agent`](cli-agent/) | A terminal coding assistant: file tools on your repository, reads allowed, writes approved at the prompt (or "always" for the run), resumable sessions on local disk. | `harness` (`loop.WithWorkspaceAccess`), `tools`, `fsstore`, `llm` |
| [`browser-app`](browser-app/) | A multi-user web app in one process: sign in, create sessions, live streamed text, reasoning and tool steps, approve writes in the browser, restart and restore. | `stack` (Factory + in-process Host), `tools`, `@looprig/client` + `@looprig/react` |

Both run **without a key** (a scripted model from `inference/inferencetest`),
and with a real provider by setting `LOOPRIG_PROVIDER`, `LOOPRIG_MODEL` and
`LOOPRIG_API_KEY`. Each README covers the keyless run, the real-provider run,
and a production checklist.

## Versions

Each starter pins **published** Looprig versions only, with no `replace` and
no `go.work`, so what you copy builds as-is. Starters are tagged as nested
modules (`cli-agent/v0.1.0`, `browser-app/v0.1.0`) and re-pinned at the end of
every Looprig release wave. `gonew` without a version takes the latest tag.

## Developing this repository

```sh
make check          # per module: gofmt, go mod tidy -diff, go vet, staticcheck, SPA build, go test -race, go build
make gonew-smoke    # gonew each starter from this checkout's HEAD and build + test the copy
```

CI runs both on every push, and a weekly job moves every Looprig
requirement to `@latest` to catch drift before a user does.

## License

Apache-2.0. See [LICENSE](LICENSE).
