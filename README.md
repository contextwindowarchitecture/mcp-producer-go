# mcp-producer-go

mcp-producer-go is a Go library that turns the results a Model Context Protocol (MCP) client receives into Context Window Architecture (CWA) producer batches, for applications that assemble model context with a CWA assembler.

Status: candidate reference implementation. The mapper for `tools/call` and `resources/read` results and for the resources embedded in prompts is in place with its tests, as are tool-definition proposals and the allow-list stub policy; the go-sdk middleware and the fixtures follow.

## How an application uses it

The library attaches to an MCP client as sending middleware from the official Go SDK, `github.com/modelcontextprotocol/go-sdk`. Each `tools/call` and `resources/read` result the client receives becomes one `evidence.tool_results` or `evidence.knowledge` item, and the items for one model call are returned as one batch, `{ items, excluded }`, valid against the published `producer_batch.schema.json`. A host that uses another MCP client calls the mapper directly with the decoded JSON-RPC result. The rules come from `guides/mcp.md` in the specification repository; the choices the guide leaves open are in `docs/decisions.md`.

The mapper, package `producer`, is the part that exists today:

```go
m := producer.New(
    producer.Context{ProducerID: "crm-mcp", Scope: producer.Scope{Tenant: "northwind", User: "u_91"}},
    producer.Options{},
    producer.Hooks{Source: func(c producer.Call) string { return orderSource(c) }},
)
items, suppressed, err := m.MapCall(producer.Call{
    ID: "obs:call_01", Tool: "lookup_order", Arguments: args, // the call as sent
    Result: &result,                                          // wire.CallToolResult, decoded from the response
    ReceivedAt: receivedAt,
})
batch := producer.NewBatch()
batch.Add(items...)
err = producer.Validate(batch)
```

`MapResource` does the same for one `resources/read`, with `Read.Purpose` choosing between `evidence.tool_results` and `evidence.knowledge`, and `ResourceItems` emits the resources embedded in a `prompts/get` result. `Call.ID` is the host's id for the model's tool call and becomes the item's id; a read's or prompt's items take the host's id plus `#` and the entry index. `suppressed` lists content the mapper did not emit and why: user-only blocks, images and audio without a `Describer`, JSON-RPC errors, `input_required` results and results with no text. The application adds `producer: { id, kind: "mcp" }` when it freezes the snapshot.

Tool definitions from `tools/list` never become items of this producer. Package `capability` turns each into a `Proposal`, the canonical definition the model would see with its hash, and the application's capability policy decides; package `capability/allowlist` is a stub policy for tests and examples that admits listed tools, pins the hash it reviewed and returns the snapshot's grant. `producer.Validate` refuses a batch that carries a `governance.capabilities` item, so a host cannot bypass the policy by accident.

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
