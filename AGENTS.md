# AGENTS.md

Command-line client and terminal app for the platform API (Go). This repo is public: no internal hostnames, customer data or tokens in code, tests, issues or PRs. `README.md` documents every command and key.

## Commands

```bash
make build              # dist/trustattic
make test               # unit tests with -race, no Docker
make test-integration   # against real platform and cloudapi containers, needs Docker
make generate           # regenerate internal/client from spec/api.yaml; CI fails on a diff
```

## Layout

| Path | Role |
|---|---|
| `spec/api.yaml` | copy of platform's `api.yaml` |
| `internal/client/` | generated API client |
| `internal/action/` | what can be done, once for both front ends: paging, lookups, checks |
| `internal/commands/` | the commands |
| `internal/tui/` | the terminal app |

## Rules

- Never edit `internal/client/client.gen.go`. Change `spec/api.yaml` and run `make generate`.
- A platform release opens the PR `update-api-spec` with the new spec and client. `TestEveryOperationIsClaimedOrSkipped` fails there until each new operation has an action, or an entry with a reason in `skipped` (`internal/action/action_test.go`).
- Put logic that a command and a screen share in `internal/action`, not in either of them.
- Before you change a screen, read `k9s-style-cli.md` in `tech-design`. Update `README.md` when a command, flag or key changes.
- CI uses GitHub-hosted runners, one of them Windows.

## Release

Every push to `master` with green CI is released to customers, a change of docs too: the next minor version, or the next patch when the merged PR has the label `patch`. Put the label on a PR that adds no feature. Never push a tag.

## Documentation

New designs and plans live in the `tech-design` repo, not in `docs/` here.
