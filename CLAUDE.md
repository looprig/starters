# CLAUDE.md — starters

`starters` holds runnable Looprig programs users copy with `gonew`. Each
top-level directory (`cli-agent`, `browser-app`) is its own module,
`github.com/looprig/starters/<dir>`, tagged `<dir>/vX.Y.Z`. There is no root
module and no `go.work`; never add either.

## Rules

- **Published versions only.** Pins must name tags that exist on the
  dependency's remote. No `replace`, no vendoring. A `GOWORK=off` failure
  means an upstream release is owed.
- **A starter is a template, not a library.** Everything is `package main`,
  commented for a reader who will change it. Keep each file small enough to
  read in one sitting; prefer the supported one-option APIs
  (`loop.WithWorkspaceAccess`, `loop.WithReadOnlyAccess`, `stack.Start`) over
  hand-built plumbing.
- **Keyless by default.** With no `LOOPRIG_PROVIDER` a starter runs a
  scripted `inference/inferencetest` model, and its tests use it too.
- **Never print a credential.** `browser-app` writes a minted dev token to a
  0600 file; examples show `$(cat ...)`, not the value.
- **`go.mod` stays tidy** (`make tidy-check`): `gonew` copies it verbatim.
- **`browser-app/web/dist` is not committed** except `.gitkeep`, which keeps
  `//go:embed` valid before the SPA is built.
- Docs claims must hold: README behaviour statements are backed by a test in
  the module (`agent_test.go`, `app_test.go`).

## Verifying

```sh
GOWORK=off GOTOOLCHAIN=go1.26.11 make check
make gonew-smoke    # after committing: templates HEAD
```

## Releasing

Tag each changed module separately (`git tag -a cli-agent/v0.1.1`), after
every dependency it names is published. Record new tags in the workspace's
`repositories.mk` `NESTED_MODULE_RELEASES`.
