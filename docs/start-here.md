# Start here

A reading order through this repository for someone new to Context Window Architecture (CWA), to this producer, or to both. Each step names what to read, how long it takes, and what it settles. The README is the reference for running things; this document is the order to read them in.

Sections: 1 what you need, 2 the reading order, 3 the terms, 4 where each question meets its decision, 5 what the repository does not do, 6 contributing.

[`index.html`](index.html) in this directory holds steps 2, 3 and 8 below as one interactive page: the request taken apart, the path of one result, the fixtures, the operator path and the cluster runs. Open it in a browser from a checkout, or serve this directory with GitHub Pages.

## 1. What you need

| For | Needed |
| :-- | :-- |
| Reading | Nothing. Every document and diagram is in the repository |
| Running the tests | Go 1.26 or newer; no network, no model, no server |
| The cross-check against the reference server | Node.js, for `npx -y @modelcontextprotocol/server-everything@2.4.1` |
| The example agent with a model | A Messages API sign-in or key in your own shell, or an OpenAI-compatible endpoint; a replay needs neither |
| The cluster path | An OpenShift AI or Open Data Hub cluster with the MCP lifecycle operator, and `oc` logged in |
| The diagram checker | Node.js 22.12 or newer; `npm install --prefix svg/tools` |

A checkout of the specification repository, [contextwindowarchitecture/contextwindowarchitecture](https://github.com/contextwindowarchitecture/contextwindowarchitecture), beside this one helps for step 1 and is required only to refresh the embedded contract (`go generate ./internal/contract`).

## 2. The reading order

| Step | Read | Time | What it settles |
| --: | :-- | --: | :-- |
| 1 | `guides/mcp.md` in the specification repository, then the item and producer batch schemas under its `schema/` | 1 h | What a producer owes the assembler. Everything here answers that guide; without it the item fields, the exclusion codes and the rules R-10, R-12 and R-15 read as arbitrary |
| 2 | [`how-it-works.md`](how-it-works.md) with [`svg/how-it-works.svg`](../svg/how-it-works.svg) open beside it | 45 min | Sections 1 to 3: the terms and one result's path from JSON-RPC to the model request. Section 5: why each hook is a hook. Section 8: a recorded run, file by file |
| 3 | The ten slides under [`svg/slides/`](../svg/slides/README.md), in order | 20 min | The same material in less text: the problem, where a producer sits, the item, the batch, the host loop, a run, status, the Open Data Hub path, the cluster runs, the agent as a pod. Enough on its own for a reader who will not open step 2 |
| 4 | The code, in the README's order: `producer/`, `capability/`, `gosdk/`, then `examples/host/main_test.go` | 1 h | The mapper, the allow-list stub and what a real policy owes, the binding, and the round trip through `assembler-go` with what each of its checks does to a batch. `go test ./...` runs in under a minute |
| 5 | Five cases under `conformance/cases/`, one per shape: `call-text-blocks`, `call-structured-content`, `read-ttl-expires`, `tool-proposal-hash-changed`, `call-is-error-structured`; then [`fixtures.md`](fixtures.md) | 30 min | The behavioural contract: an `input.json` and the batch it must produce. The cases teach the mapping faster than the code does |
| 6 | One recorded run under `examples/agent/runs/`, then the findings table in [`hosting.md`](hosting.md) | 30 min | Every snapshot, payload, trace, request and response of a run with a model in the loop, and the list of what the host needed that the library or the specification did not give. That table is the list of known limits |
| 7 | [`decisions.md`](decisions.md), then `upstream/` | 30 min | Every default taken where the guide leaves a choice, and the questions as filed: `discussion.md`, `spec/01` to `08`, `operator/opt-in-label.md`. Section 4 below ties each question to its decision and its fixture |
| 8 | [`odh.md`](odh.md), `deploy/odh/`, and `openshift-ai.md` in the planning repository | 30 min | The operator path, discovery across two API versions, identity under `passthrough`, and the three runs against a cluster. Only with a cluster to hand; the README's "On the cluster" section reproduces the pod run in four commands and `cleanup.sh` undoes it |

Steps 1 to 3 are enough to review the design. Steps 4 to 6 are enough to change the code. Steps 7 and 8 are for a contribution to the specification or to the cluster path.

## 3. The terms

Section 1 of `how-it-works.md` defines the terms in full. The ones a visitor meets first:

| Term | Meaning here |
| :-- | :-- |
| Item | One piece of text bound for the model, with the fields that say where it came from, how far to trust it and where it goes |
| Slot | The place an item takes in the request; this library writes `evidence.tool_results` and `evidence.knowledge` |
| Producer | A component that emits items; an MCP server, through this library, is one producer of kind `mcp`, identified by an id the application chooses |
| Batch | What one producer hands over for one model call: `{ items, excluded }` |
| Excluded | A candidate the producer dropped, with one of four codes: `expired`, `revoked`, `superseded`, `duplicate_content` |
| Suppressed | Content the mapper never made a candidate (user-only blocks, images without a describer, errors), reported beside the batch and not in it |
| Proposal | A tool definition from `tools/list`, canonical and hashed, offered to the capability policy; never an item of this producer |
| Capability policy | The application's decision about which tools the model may call; the repository ships a stub that admits an allow-list and pins hashes |
| Snapshot | Every producer's batch for one model call plus the route policy, budget, grant and renderer, frozen before assembly |
| Assembler | What turns a snapshot into the request body and a trace; `assembler-go`, not this library |
| Route policy | The application's rules for one kind of request: which producers may fill which slots, with what limits, and whether a producer's output is `verified` |
| R-10, R-12, R-15 | Specification rules: untrusted content is marked and never elevated; one frozen snapshot per model call; MCP output is evidence and which tools the model may call is decided outside the model |

## 4. Where each question meets its decision

The specification's guide leaves seven choices open and this repository found an eighth. Each has a filed issue, a default in `decisions.md` section 1, and the fixture that shows the default.

| Question | Filed as | Decision row | Fixture |
| :-- | :-- | --: | :-- |
| Source or call key | `upstream/spec/01-source-or-call-key.md`, issue 19 | 1 | `call-key-by-call`, `source-cluster-prefix` |
| `audience: ["user"]` content | `spec/02-audience-user.md`, issue 20 | 2 | `call-audience-user` |
| Images, audio, blobs | `spec/03-images-audio-blobs.md`, issue 21 | 3 | `call-image-described`, `call-image-suppressed`, `read-blob-suppressed` |
| Prompts | `spec/04-prompts.md`, issue 22 | 4 | `prompt-embedded-resource` |
| Pinning the capability grant | `spec/05-capability-grant-pinning.md`, issue 23 | 5 | `tool-proposal-canonical`, `tool-proposal-hash-changed` |
| `_meta` hints | `spec/06-meta-hints.md`, issue 24 | 6 | none: the hints are ignored |
| Producer fixtures | `spec/07-producer-conformance-cases.md`, issue 18 | 7 | all of `conformance/cases/` |
| `isError` with `structuredContent` | `spec/08-is-error-structured-content.md`, issue 25 | 8 | `call-is-error-structured` |

The issues are in the specification repository, under discussion 17, which `upstream/discussion.md` reproduces. The cluster decisions, which raise no specification question, are section 5 of `decisions.md`; the one open point of discovery, the opt-in label name, is `upstream/operator/opt-in-label.md`, drafted and not filed.

## 5. What the repository does not do

Section 2 of `how-it-works.md` has the full list. In short: it does not assemble (that is `assembler-go`), does not decide which tools the model may call (the application's policy does), does not rerank or compress items, does not call a model, and does not treat the operator's `Verified` condition or the server's self-reported name as identity or trust. The example host and agent show one way to supply what it leaves to the application; they are examples, not a framework.

## 6. Contributing

- Every commit carries a `Signed-off-by` line with the author's name and address; CI's `signoff` job rejects a push without one.
- Before a push: `gofmt -l .`, `go vet ./...`, `go test ./...` at the root and in `examples/agent` and `discovery/mcpserver`; the README's Checks section lists the commands.
- A change to the mapping regenerates the fixtures (`go run ./cmd/mcp-producer map -all` and `report`), and the diff of `expected.batch.json` is the review.
- A new diagram or slide follows [`SVG-STYLE.md`](SVG-STYLE.md), starts from `svg/sno.svg`, has its source block in the matching `.mmd`, and passes `node svg/tools/svgcheck.cjs`, which CI runs.
- A change to behaviour, configuration or a flag updates the document that describes it; the README's Documents section says which that is.
