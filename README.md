# mcp-producer-go

mcp-producer-go is a Go library that turns the results a Model Context Protocol (MCP) client receives into Context Window Architecture (CWA) producer batches, for applications that assemble model context with a CWA assembler.

Status: candidate reference implementation. The repository holds the module skeleton, the embedded contract and the recorded design decisions. The mapper follows.

## How an application uses it

The library attaches to an MCP client as sending middleware from the official Go SDK, `github.com/modelcontextprotocol/go-sdk`. Each `tools/call` and `resources/read` result the client receives becomes one `evidence.tool_results` or `evidence.knowledge` item, and the items for one model call are returned as one batch, `{ items, excluded }`, valid against the published `producer_batch.schema.json`. A host that uses another MCP client calls the mapper directly with the decoded JSON-RPC result. The rules come from `guides/mcp.md` in the specification repository; the choices the guide leaves open are in `docs/decisions.md`.

## Prerequisites

- Go 1.26 or newer.

## Checks

```sh
gofmt -l .
go vet ./...
go test ./...
```

`gofmt -l .` prints nothing when every file is formatted. CI runs the three commands on Go 1.26 and 1.27 and checks that every commit carries a `Signed-off-by` line.

## The embedded contract

`internal/contract/` embeds the item, batch and route-policy schemas, the exclusion and refusal codes and the slot defaults from the specification repository, pinned by commit and SHA-256 in `internal/contract/cwa.lock.json`. The package's tests hold the embedded files to the lock. To move to a newer specification commit, with a checkout of [contextwindowarchitecture/contextwindowarchitecture](https://github.com/contextwindowarchitecture/contextwindowarchitecture) beside this repository:

```sh
go generate ./internal/contract
```

Commit the refreshed files and the lock together.

## Documents

- `docs/decisions.md`: the defaults this library takes where `guides/mcp.md` leaves a choice open, and the item-field defaults it carries from the guide.
- `guides/mcp.md` and `guides/producers.md` in the specification repository: the rules this library implements.

## License

Apache-2.0. See `LICENSE` and `NOTICE`.
