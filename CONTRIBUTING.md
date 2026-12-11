# Contributing

## Commits

- Every commit carries a `Signed-off-by` line with your name and email, as `git commit -s` writes it. It certifies the [Developer Certificate of Origin](https://developercertificate.org). CI rejects a commit without one.
- Subject lines take the form `type: summary`, with `type` one of `feat`, `fix`, `test`, `docs`, `build`, `ci`, `chore`. The summary is a sentence fragment in the imperative, under 72 characters.
- One change per commit. A commit that changes behaviour updates the documentation that describes it.

## Before a pull request

```sh
gofmt -l .
go vet ./...
go test ./...
```

All three must pass.

## The embedded contract

The files under `internal/contract/cwa/` are copied from the specification repository by `go generate ./internal/contract`, never edited by hand. Run it against a committed checkout and commit the files with `internal/contract/cwa.lock.json` in the same change.

## Decisions

`docs/decisions.md` records each choice the library makes where `guides/mcp.md` leaves one open. A change to a recorded default names the specification issue or revision that settled it.
