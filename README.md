# mcp-producer-go

mcp-producer-go is a Go library that turns the results a Model Context Protocol (MCP) client receives into Context Window Architecture (CWA) producer batches, for applications that assemble model context with a CWA assembler.

[![ci](https://github.com/contextwindowarchitecture/mcp-producer-go/actions/workflows/ci.yml/badge.svg)](https://github.com/contextwindowarchitecture/mcp-producer-go/actions/workflows/ci.yml)
![Go 1.26+](https://img.shields.io/badge/go-1.26%2B-00ADD8)
![Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue)

**Status:** candidate reference implementation. The mapper, tool-definition proposals, the allow-list stub policy, a fixture corpus of 31 cases with its runner, the go-sdk binding, an example host that freezes a snapshot and runs `assembler-go` on it, and the `MCPServer` discovery package for Open Data Hub are in place with their tests. Three runs against an OpenShift AI 3.5.6 cluster are recorded under `examples/agent/runs/2026-12-12/`, one of them from a pod the repository's manifest deploys.

| If you want to | Go to |
| :-- | :-- |
| Understand CWA and this producer from nothing | [`docs/start-here.md`](docs/start-here.md), a reading order with times |
| Read the same material as one interactive page | [`docs/index.html`](docs/index.html): open it in a browser, or serve `docs/` with GitHub Pages |
| Put the producer in an application | [How an application uses it](#how-an-application-uses-it) |
| Run the tests and the fixtures | [Checks](#checks), [Fixtures](#fixtures) |
| See it work with a model in the loop | [The example agent](#the-example-agent) |
| Deploy it beside a server on OpenShift AI | [On the cluster](#on-the-cluster), [`docs/odh.md`](docs/odh.md) |
| Read the design, or present it | [`docs/how-it-works.md`](docs/how-it-works.md), the [slides](svg/slides/README.md) |

<p align="center"><img src="svg/slides/02-where.svg" alt="Where a producer sits in CWA: the producers, the application's freeze, the assembler, the payload and the trace, with this library as the producer of kind mcp" width="900"></p>

## Contents

- [How an application uses it](#how-an-application-uses-it)
- [Repository layout](#repository-layout)
- [Prerequisites](#prerequisites)
- [Checks](#checks)
- [Fixtures](#fixtures)
- [The example host](#the-example-host)
- [The example agent](#the-example-agent)
  - [On the cluster](#on-the-cluster)
- [Discovery on Open Data Hub](#discovery-on-open-data-hub)
- [Upstream](#upstream)
- [The embedded contract](#the-embedded-contract)
- [Documents](#documents)
- [License](#license)

## How an application uses it

The library attaches to an MCP client as sending middleware from the official Go SDK, `github.com/modelcontextprotocol/go-sdk`. Each `tools/call` and `resources/read` result the client receives becomes one `evidence.tool_results` or `evidence.knowledge` item, and the items for one model call are returned as one batch, `{ items, excluded }`, valid against the published `producer_batch.schema.json`. A host that uses another MCP client calls the mapper directly with the decoded JSON-RPC result. The rules come from `guides/mcp.md` in the specification repository; the choices the guide leaves open are in `docs/decisions.md`.

<p align="center"><img src="svg/how-it-works.svg" alt="The path from a JSON-RPC result to the model request: the client, the binding, the mapper, the policy, the freeze and the assembler" width="900"></p>

### With the Go SDK

Two calls: `gosdk.Attach` before `Connect`, and `binding.Batch()` at the freeze.

```go
client := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "1"}, gosdk.ClientOptions(nil))
binding := gosdk.Attach(client, producer.Context{ProducerID: "crm-mcp", Scope: scope}, gosdk.Options{})
session, err := client.Connect(ctx, transport, nil)
// ... tools/list, tools/call and resources/read through session as usual ...
proposals, fresh, err := binding.Proposals() // tool definitions for the capability policy
batch, report := binding.Batch()             // the items of this model call
err = producer.Validate(batch)
```

`docs/hosting.md` covers the binding, including what the SDK's own result cache means for it.

### With another MCP client

The mapper, package `producer`, takes the decoded result directly.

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

- `MapResource` does the same for one `resources/read`, with `Read.Purpose` choosing between `evidence.tool_results` and `evidence.knowledge`; `ResourceItems` emits the resources embedded in a `prompts/get` result.
- `Call.ID` is the host's id for the model's tool call and becomes the item's id; a read's or prompt's items take the host's id plus `#` and the entry index.
- `suppressed` lists content the mapper did not emit and why: user-only blocks, images and audio without a `Describer`, JSON-RPC errors, `input_required` results and results with no text.
- The application adds `producer: { id, kind: "mcp" }` when it freezes the snapshot.

### Tool definitions

Tool definitions from `tools/list` never become items of this producer. Package `capability` turns each into a `Proposal`, the canonical definition the model would see with its hash, and the application's capability policy decides. Package `capability/allowlist` is a stub policy for tests and examples: it admits listed tools, pins the hash it reviewed and returns the snapshot's grant. `producer.Validate` refuses a batch that carries a `governance.capabilities` item, so a host cannot bypass the policy by accident.

## Repository layout

| Path | What it holds |
| :-- | :-- |
| `producer/` | The mapper: `Context`, `Call`, `Read`, `Options`, `Hooks`, `MapCall`, `MapResource`, `Validate`; `producer/wire/` holds the MCP wire types |
| `capability/` | `Proposal`, the `Policy` interface, and the `allowlist` stub |
| `gosdk/` | `Attach`: the binding to `github.com/modelcontextprotocol/go-sdk` as client middleware |
| `canon/` | RFC 8785 canonical JSON and the `sha256:` helpers |
| `conformance/` | 31 cases, the runner, the report and the in-process test server |
| `cmd/mcp-producer/` | `map`, `report` and `probe` |
| `internal/contract/` | The schemas, codes and defaults embedded from the specification, pinned by `cwa.lock.json` |
| `examples/host/` | The application around the producer against the test server, with the round trip through `assembler-go` in its tests |
| `examples/agent/` | A host with a model in the loop, its own module; `runs/` holds the recorded runs CI replays |
| `discovery/mcpserver/` | Finds `MCPServer` objects the MCP lifecycle operator manages, its own module |
| `deploy/odh/` | The server manifest, the agent manifest, the pod entrypoint and the cleanup script; the `Dockerfile` at the root builds the agent image |
| `docs/` | The documents listed under [Documents](#documents) |
| `svg/` | The diagram, the ten slides, the style template and the checker |
| `upstream/` | What this repository proposes to the specification and to the operator |

## Prerequisites

- Go 1.26 or newer.

## Checks

```sh
gofmt -l .
go vet ./...
go test ./...
MCP_EVERYTHING_URL=http://localhost:3001/mcp go test ./gosdk -run TestEverything
(cd examples/agent && gofmt -l . && go vet ./... && go test ./...)
(cd discovery/mcpserver && gofmt -l . && go vet ./... && go test ./...)
```

- `gofmt -l .` prints nothing when every file is formatted.
- The fourth line runs the cross-check against `npx -y @modelcontextprotocol/server-everything@2.4.1 streamableHttp`; without the variable the test is skipped.
- The agent module's tests replay every run kept under `examples/agent/runs/` without a model, a server or a network.

CI (`.github/workflows/ci.yml`) runs these on every push:

| Job | What it runs |
| :-- | :-- |
| `go 1.26.x`, `go 1.27.x` | The three root commands and the agent module's checks; the discovery module's checks on 1.27 |
| `diagrams follow docs/SVG-STYLE.md` | `svg/tools/svgcheck.cjs` on the diagram and the ten slides |
| `every commit is signed off` | A `Signed-off-by` line on every commit in the push |

## Fixtures

`conformance/cases/<id>/` holds one case each: a recorded MCP response in `input.json`, the host context and options the case exercises, and the batch and report this implementation must produce. `go test ./conformance` runs every case and fails when `conformance-report.json` is stale. `docs/fixtures.md` defines the files. The cases are language-neutral JSON, written to be lifted into the specification repository's `conformance/producer/`.

```sh
go run ./cmd/mcp-producer map -all      # rewrite every case's expected files from its input.json
go run ./cmd/mcp-producer report        # rewrite conformance-report.json
go run ./cmd/mcp-producer probe -testserver call pods_table
go run ./cmd/mcp-producer probe -url http://localhost:3001/mcp -record conformance/cases/<id>/input.json -id c1 call <tool> '{"arg":1}'
```

`probe` connects over Streamable HTTP (`-url`, with `-token-file` for a server that wants the caller's bearer token and `-ca-file` for its CA), stdio (`-cmd`) or to the in-process test server (`-testserver`), prints one result and with `-record` appends it to a case's `input.json`. `conformance/testserver` is a go-sdk server that returns the shapes the reference server never emits: embedded resources, resource links, annotated blocks, image and audio, a Status-style error with `structuredContent`, a paged table, cache hints on reads and a prompt with an embedded resource.

## The example host

`examples/host` is the application around the producer, written against the in-process test server: it connects, lists the tools, lets the allow-list stub decide which the model may call, makes one call, freezes a snapshot with the batch under `producer: { id, kind: "mcp" }` and runs `assembler-go` on it. It prints the rendered payload and the trace rows.

```sh
go run ./examples/host
go run ./examples/host -url http://localhost:3001/mcp -allow get-structured-content -call get-structured-content -args '{"location":"Chicago"}'
```

The route policy is the `odh-agent-loop` draft and the profile the specification's `tool-agent` placement. The host's tests run the round trip and show, through the assembler, what each of its checks does to this producer's batches:

- producer rows ahead of assembler rows in the trace;
- `producer_slot_not_allowed`, `untrusted_content_unmarked` and `tier_upgrade_not_allowed`;
- a rejected snapshot when one producer heads two batches;
- `superseded` for two reads of one object under `supersede: source`, and none for two pages of one list;
- a `token_budget` that takes the head variant and then `over_budget`.

`docs/hosting.md` describes the round trip.

## The example agent

`examples/agent` is the host with a model in the loop, in its own module so the library's `go.mod` carries no model SDK. Per model call it takes each server's batch, freezes a snapshot with the grant, the task state, the model's earlier turns and the question, runs `assembler-go`, sends the payload with the admitted tools native, and runs every tool call the model asks for through the guard and the client, so the next call sees the results as observations. It stops when the model answers without a tool call.

| Profile | Servers | Question |
| :-- | :-- | :-- |
| `checkout` (default) | The reference filesystem server over `npx` and the git server over `uvx`, both confined to one checkout | About that checkout's conformance cases and commit history |
| `cluster` | The `openshift-mcp-server` the MCP lifecycle operator deployed, over Streamable HTTP with the caller's bearer token, as producer `<namespace>/<name>` | About that namespace (`profiles.go`; `docs/odh.md` describes the path) |

```sh
cd examples/agent
go run . -root ../.. -record runs/$(date -u +%F)/anthropic   # needs ant auth login, or ANTHROPIC_API_KEY, in this shell
go run . -replay runs/<date>/anthropic                       # needs nothing: replays the recording and compares every file
go run . -root ../.. -provider openai -base-url http://localhost:8000/v1 -model <id> -token-env MODEL_TOKEN
go run . -profile cluster -mcp-url http://localhost:18080/mcp -mcp-token-file <file> -record runs/$(date -u +%F)/cluster-anthropic   # oc port-forward to the server; oc whoami -t > <file>
```

The cluster profile's flags:

| Flag | Default | Meaning |
| :-- | :-- | :-- |
| `-mcp-url` | `http://localhost:18080/mcp` | The server's Streamable HTTP endpoint, or a port-forward to it |
| `-mcp-token-file` | none | A file holding the caller's bearer token, sent on every request; `oc whoami -t > <file>` on a laptop, the mounted service account token in a pod |
| `-mcp-ca-file` | none | A PEM file with the CA that signed the server's certificate, when `spec.transport.tls` is enabled |
| `-mcp-producer` | `cwa-poc/openshift-mcp-server` | The producer id, the `MCPServer`'s `<namespace>/<name>`; the route's key for the server |
| `-user` | `caller` | `scope.user`: the caller whose token is forwarded |
| `-tenant` | the producer's namespace | `scope.tenant`; the snapshot schema requires one |

The model flags (`-provider`, `-model`, `-effort`, `-max-tokens`, `-budget`, `-base-url`, `-token-env`) are the same in both profiles; `go run . -h` lists them all.

A run writes every snapshot, payload, trace, request and response, each server's exchanges and the clock under its directory; `-replay` runs the loop again from those files alone and reports any file that differs. The runs under `examples/agent/runs/` are the worked examples of `docs/how-it-works.md`, and `runs/2026-12-12/` holds the three runs against a cluster; `docs/hosting.md` lists what the agent needed that the library did not give.

### On the cluster

`deploy/odh/agent.yaml` runs the agent as a pod in the server's namespace, so no port-forward is needed and the caller is the pod's service account: a Role that reads what the five allowed tools read and lists `MCPServer` objects, a binary `BuildConfig`, and a Deployment whose entrypoint (`deploy/odh/cwa-run`) discovers the server through `discovery/mcpserver`, lists its tools through the producer, runs the agent once with the service account's token and records under `/runs`, then keeps the pod up. The model defaults to a vLLM server on the same cluster; the file's header says how to point it at the Messages API with a Secret you create. The `Dockerfile` builds the agent, the `mcp-producer` command and the discovery list from this checkout.

<p align="center"><img src="svg/slides/10-pod-path.svg" alt="The agent as a pod: the build, the Deployment, the service account and its Role, the entrypoint's three steps, the API server, the server and the model" width="900"></p>

```sh
oc apply -f deploy/odh/agent.yaml
oc -n cwa-poc start-build cwa-agent --from-dir=. --follow
oc -n cwa-poc logs deploy/cwa-agent                                   # discovery, the tool list, the run and its check
oc -n cwa-poc cp $(oc -n cwa-poc get pod -l app.kubernetes.io/name=cwa-agent -o jsonpath='{.items[0].metadata.name}'):/runs ./runs-from-pod
oc -n cwa-poc exec deploy/cwa-agent -- cwa-run once                   # run again in the same pod
```

`runs/2026-12-12/pod-openai` is one such run, copied out and replayed in CI like the others.

The Deployment sets the entrypoint's environment:

| Variable | Default in `agent.yaml` | Meaning |
| :-- | :-- | :-- |
| `CWA_PRODUCER` | `cwa-poc/openshift-mcp-server` | The `MCPServer` to discover and call |
| `CWA_PROVIDER`, `CWA_MODEL` | `openai`, `qwen3-8b` | The model client and model id |
| `CWA_BASE_URL` | the vLLM predictor's pod port in `mortgage-cwa` | The chat-completions root; a headless Service resolves to the pod, so the port is the container's |
| `CWA_EFFORT`, `CWA_MAX_TOKENS`, `CWA_BUDGET` | empty, `4000`, `10000` | Passed through to the agent |
| `ANTHROPIC_API_KEY` | from the optional Secret `cwa-agent-anthropic` | Needed only with `CWA_PROVIDER=anthropic` |
| `POD_NAMESPACE`, `POD_SERVICE_ACCOUNT` | from the downward API | Name the caller: `system:serviceaccount:<namespace>:<account>` |

`deploy/odh/cleanup.sh` removes everything the two manifests and the build created, by kind and name so that it works under either API version; `--namespace` removes the namespace instead.

## Discovery on Open Data Hub

`discovery/mcpserver` is a separate module (own `go.mod`, Go 1.27) that finds the servers the MCP lifecycle operator manages: `MCPServer` objects with the opt-in label whose `Accepted`, `Available` and `Verified` conditions are `True` and whose `status.verifiedEndpointURL` is set.

- `List` reads them once, each named namespace on its own so that a Role suffices; `Reconciler` watches them under a controller-runtime manager.
- Where the cluster serves only `mcp.x-k8s.io/v1alpha1`, as OpenShift AI 3.5 does, both read that version and convert it.
- `cmd/list` prints what `List` returns, or with `-producer <namespace>/<name>` only that server's endpoint, from a kubeconfig or from a pod's service account.
- The producer id is `<namespace>/<name>`; `status.serverInfo` is never identity.
- `deploy/odh/openshift-mcp-server.yaml` deploys `openshift-mcp-server` with the label, `read_only`, `stateless` and per-caller `passthrough` authentication; `docs/odh.md` describes the path.

```sh
cd discovery/mcpserver && go test ./...
```

## Upstream

`upstream/` holds the drafts this repository proposes to the projects it depends on: one issue per open question in `guides/mcp.md` and the one this repository found, each citing the default in `docs/decisions.md` and the fixture that shows it; the proposal for `conformance/producer/` in the specification repository; a note to the MCP lifecycle operator on the opt-in label; and the steps to list this implementation. `upstream/README.md` records what has been filed.

## The embedded contract

`internal/contract/` embeds the item, batch and route-policy schemas, the exclusion and refusal codes and the slot defaults from the specification repository, pinned by commit and SHA-256 in `internal/contract/cwa.lock.json`. The package's tests hold the embedded files to the lock. To move to a newer specification commit, with a checkout of [contextwindowarchitecture/contextwindowarchitecture](https://github.com/contextwindowarchitecture/contextwindowarchitecture) beside this repository:

```sh
go generate ./internal/contract
```

Commit the refreshed files and the lock together.

## Documents

| Document | What it covers |
| :-- | :-- |
| [`docs/start-here.md`](docs/start-here.md) | A reading order for a new visitor, the terms, where each open question meets its decision, and how to contribute |
| [`docs/index.html`](docs/index.html) | One self-contained page in three parts: CWA, the producer within MCP, and the path on OpenShift AI. Its interactive parts use five conformance cases, call 2 of `runs/2026-12-11/anthropic-2`, the server manifest and the three cluster runs. No build and no dependencies; a browser opens it from disk |
| [`docs/how-it-works.md`](docs/how-it-works.md) | The path from a JSON-RPC result to the model request, each package's part, every hook and why it is one, the SDK's cache, what a host supplies, and the recorded run as the worked example; for a reader who knows MCP and has not read the specification. Its diagram is `svg/how-it-works.svg`, drawn from `how-it-works.mmd` |
| [`svg/slides/`](svg/slides/README.md) | Ten SVG slides that present the producer in reading order, each standing alone; they supplement `docs/how-it-works.md` |
| [`docs/SVG-STYLE.md`](docs/SVG-STYLE.md) | How the diagram and the slides are drawn: `svg/sno.svg` is the template whose `<style>` and `<defs>` every file carries, `svg/example.svg` the visual reference, and `svg/tools/svgcheck.cjs` the checker CI runs (`npm install --prefix svg/tools` once, then `node svg/tools/svgcheck.cjs svg/how-it-works.svg svg/slides/*.svg`) |
| [`docs/decisions.md`](docs/decisions.md) | The defaults this library takes where `guides/mcp.md` leaves a choice open, the item-field defaults it carries from the guide, and the choices the cluster run settled |
| [`docs/fixtures.md`](docs/fixtures.md) | The fixture file layout, the built-in hooks a case may name, and how to regenerate expectations |
| [`docs/hosting.md`](docs/hosting.md) | Binding to the Go SDK, the SDK's cache, the round trip through `assembler-go`, the model in the loop with its recording, replay and findings, and the result shapes of `openshift-mcp-server` and `server-everything` |
| [`docs/odh.md`](docs/odh.md) | The operator path on Open Data Hub and OpenShift AI: the `MCPServer` manifest, the discovery package, identity under `passthrough`, the cluster run and cleanup |
| `guides/mcp.md`, `guides/producers.md` | In the specification repository: the rules this library implements |

## License

Apache-2.0. See `LICENSE` and `NOTICE`.
