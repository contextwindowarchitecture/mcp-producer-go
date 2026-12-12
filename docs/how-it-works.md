# How mcp-producer-go works

This document explains what the library does with a Model Context Protocol result, for a reader who knows MCP and has not read the Context Window Architecture specification. `README.md` has the install and the two calls; `docs/decisions.md` has every default; `docs/hosting.md` has the findings from running it.

The slides under `svg/slides/` present the same material in ten diagrams, the last three on the Open Data Hub path, the cluster runs and the agent as a pod. Sections: 1 the terms, 2 what the library does and does not do, 3 the path from a result to a payload, 4 the packages, 5 the hooks and why each is one, 6 the SDK's cache and `expired`, 7 what a host supplies, 8 the worked example, 9 outside and inside OpenShift AI.

## 1. The terms

Context Window Architecture (CWA) is a specification for what goes into a model request. Its terms, as this document uses them:

| Term | Meaning |
| :-- | :-- |
| Item | One piece of text bound for the model, with fields that say where it came from, how much to trust it and where it goes: `id`, `slot`, `body`, `source`, `source_version`, `freshness`, `scope`, `authority`, `trust`, `lineage`, `injection_risk`, `eligibility` |
| Slot | The place an item takes in the request. This library writes two: `evidence.tool_results` for what a tool call observed, and `evidence.knowledge` for reference material the user or application chose |
| Producer | A component that emits items. An MCP server, through this library, is one producer of kind `mcp` |
| Batch | What one producer hands over for one model call: `{ items, excluded }`, where `excluded` lists candidates the producer itself dropped and why |
| Snapshot | Every producer's batch for one model call plus the route policy, the budget, the capability grant and the renderer name, frozen before assembly |
| Route policy | The application's rules for one kind of request: which producers may fill which slots, with what limits |
| Assembler | The component that takes a snapshot and produces the request body and a trace. This library does not assemble; `assembler-go` does |
| Payload | The request body the assembler produced in the renderer's shape. With `cwa-messages/v1`: `system`, `tools` and one user message |
| Trace | The assembler's record of what it included, excluded, compressed and refused, with the token counts and a hash of the result |
| Capability | A tool definition the model may call. Tool definitions are not items of this producer; they go to a capability policy that admits or declines each one |
| Rule R-n | A numbered requirement of the specification. The ones this document cites: R-7 history as text, R-10 and R-15 untrusted content and capabilities, R-12 one snapshot per call, R-13 and R-18 reranking and variants, R-16 budgets |

## 2. What the library does and does not do

It does:

- Map a `tools/call` result, a `resources/read` result and the embedded resources of a `prompts/get` result into items, reading MCP wire JSON.
- Turn each tool definition of `tools/list` into a proposal, the canonical definition with its hash, for a capability policy.
- Collect the items of one model call into a batch and validate the batch against the published schema.
- Attach to the official Go SDK's `mcp.Client` as middleware so the two steps above happen as results arrive.
- Report what it did not emit and why.

It does not:

- Call a server. The host makes every `tools/call` and `resources/read`; the library sees the exchange.
- Decide which tools the model may use. It proposes; the host's capability policy decides. `producer.Validate` refuses a batch that carries a `governance.capabilities` item, so a host cannot bypass the policy by accident.
- Build the snapshot or the request. The host freezes the snapshot from every producer's batch; the assembler renders it.
- Call a model. The example agent does, to show a complete loop; the library has no model client.
- Render, count tokens or shorten text. The assembler does; the library passes variants the host computed.
- Hold a session or a conversation. Every batch is for one model call.

## 3. The path from a result to a payload

The diagram is `svg/how-it-works.svg`. Its source is `how-it-works.mmd` at the repository root, repeated here.

```mermaid
flowchart LR
  %% The host makes every MCP request; the library sees the exchange.
  %% Items never carry governance.capabilities; the policy's items do.
  %% One snapshot per model call (R-12).
  S(["MCP server"])
  B["gosdk binding<br/>sending middleware"]
  M["producer.Mapper<br/>MapCall"]
  BA["producer.Batch<br/>{ items, excluded }"]
  C["capability.Propose<br/>id, canonical body, hash"]
  P["capability policy<br/>allowlist stub"]
  H(["host batches"])
  SN[("snapshot<br/>frozen by the host")]
  A["assembler-go<br/>Assemble"]
  MO["model request"]
  T[("trace")]
  S -->|"tools/call result, JSON-RPC"| B
  S -->|"tools/list result"| B
  B -->|"wire.CallToolResult"| M
  M -->|"items, suppressed"| BA
  B -->|"wire.Tool"| C
  C -->|"proposals"| P
  P -->|"admitted items, grant"| SN
  BA -->|"producer: { id, kind: mcp }"| SN
  H -->|"instructions, state, history, query"| SN
  SN -->|"snapshot.json"| A
  A -->|"payload.json"| MO
  A -->|"trace.json"| T
```

Step by step, for one tool call:

1. **The host calls the tool.** `session.CallTool` on the SDK client, as in any MCP host. The call carries the model's `tool_use` id, which the host gives the binding through `Options.ID` or lets the binding number as `call_<n>`.
2. **The binding sees the result.** The sending middleware runs after the SDK receives the JSON-RPC response. It converts the SDK's `CallToolResult` to the library's `wire.CallToolResult` through its JSON form, so the mapping equals the mapping of the same bytes from any other client.
3. **The mapper builds the item.** `MapCall` applies the rules of the specification's MCP guide, as `docs/decisions.md` lists them. The body is `structuredContent` in canonical JSON when present, else the text blocks joined by a blank line. `source` is the host's domain source from `Hooks.Source`, else `mcp:<tool>?<sha256 of canonical arguments>`. `source_version` is `sha256:` of the body. `freshness` is `Call.ReceivedAt`. `scope` is copied from the context the host bound. `authority` is `observation`, `trust` is `unverified`, `lineage` is `verbatim`, `injection_risk` is `untrusted_content` unless the route lists the server as verified. `eligibility` is `<producer> <tool> result`. An embedded resource in the result becomes its own item with id `<call id>#<block index>`.
4. **What is not emitted is reported.** A block marked `audience: ["user"]`, an image or audio block without a `Describer`, a JSON-RPC error, an `input_required` result and a result with no text yield no item and one `Suppressed` entry with a `why`. The entry is not an exclusion: no exclusion code of the specification fits content that was never a candidate.
5. **The batch collects the items.** `binding.Batch()` returns the items of the calls since the last `Batch()`, with any `excluded` rows the binding itself wrote (section 6). `producer.Validate` checks the batch against the embedded `producer_batch.schema.json`.
6. **Tool definitions become proposals.** `binding.Proposals()` returns one `capability.Proposal` per tool of the last `tools/list`: id `tool:<producer>/<name>`, body the canonical JSON of `name`, `description` and `inputSchema`, and the SHA-256 of that body. `title`, `icons`, `annotations` and `_meta` are not in the body or the hash; annotations ride beside it for a policy that trusts the server. The host's capability policy returns the admitted ones as `governance.capabilities` items under its own producer identity, the declined ones with `not_listed`, `hash_changed` or `unknown_route`, and the snapshot's `capabilities` grant.
7. **The host freezes the snapshot.** One batch per producer, each with `producer: { id, kind }` added by the host, plus the route policy, profile, budget, tokenizer, renderer, scope and the grant. The example agent's snapshot has six batches: the instructions, the capability policy, one per MCP server, the loop state, and the conversation (section 8).
8. **The assembler renders.** `assembler.Assemble(snapshot, Options{})` returns the payload and the trace, or a refusal and the trace, or `SnapshotRejectedError` for a snapshot it will not assemble. The trace names every item included, excluded, compressed or refused, the tokens each took, the defaults it filled and the hash of the payload.
9. **The host sends the payload.** With `cwa-messages/v1`, `system` holds the instructions, `tools` holds the admitted definitions as text, and the one user message holds the history, the state, the observations and the query as tagged blocks. The next model call starts at step 1 with a new snapshot.

## 4. The packages

| Package | Part in the path | Imports |
| :-- | :-- | :-- |
| `producer/wire` | The MCP wire types the mapper reads: `CallToolResult`, `ReadResourceResult`, `GetPromptResult`, `Tool`, `Error`, decoded from JSON-RPC results | standard library |
| `canon` | RFC 8785 canonical JSON, for `structuredContent` bodies, argument hashes and proposal hashes | standard library |
| `internal/contract` | The specification's schemas and guides, embedded and pinned by `cwa.lock.json`; `go generate` refreshes them | none |
| `producer` | `Mapper` with `MapCall`, `MapResource`, `ResourceItems`; `Batch`, `Validate`, `Report`; `Context`, `Options`, `Hooks` | `wire`, `canon`, `contract` |
| `capability` | `Propose` and `ProposeAll` from `wire.Tool`; `Policy` interface; `Request`, `Result`, `Grant`, `Declined` | `producer`, `wire`, `canon` |
| `capability/allowlist` | The stub policy: a file of routes, tool ids and reviewed hashes; pins a hash at first sight; declines a changed one | `capability` |
| `gosdk` | `Attach`, `Binding.Batch`, `Binding.Proposals`, `ClientOptions`, `ForKnowledge`; the only package of the root module that imports the Go SDK | `producer`, `capability`, `canon`, go-sdk |
| `conformance` | The 31 cases under `conformance/cases/`, the runner and the in-process test server; each case is wire JSON in and a batch out, compared byte for byte | `producer`, `capability`, `allowlist`, `contract`, `canon` |
| `cmd/mcp-producer` | `map` rewrites a case's expected files from its input, `report` rewrites `conformance-report.json`, `probe` lists, calls and reads against a live server | `conformance`, `gosdk` |
| `examples/internal/cwa` | The route policy, profile, allow-list and snapshot builder the two examples share | `producer`, `capability`, `allowlist` |
| `examples/host` | One model call against the test server, with the assembler; its tests show each exclusion the assembler applies to this producer's items | `gosdk`, `cwa`, assembler-go |
| `examples/agent` | Own module. The loop with a model, two MCP servers, a recorder and a byte-for-byte replay (section 8) | `gosdk`, `cwa`, assembler-go, a model SDK |
| `discovery/mcpserver` | Own module. Finds a server's endpoint from the Open Data Hub operator's `MCPServer` status; `docs/odh.md` | controller-runtime |

The core, `producer` and `capability`, imports no MCP SDK and no Kubernetes package. A host with another MCP client decodes the JSON-RPC result into the wire types and calls the mapper; the fixtures hold the bytes it should produce.

## 5. The hooks, and why each is one

The MCP guide of the specification leaves some fields to the host because only the host knows them. Each is a function in `producer.Hooks`; a hook that returns the zero value leaves the default. `docs/decisions.md` has the full table; this is the reasoning.

| Hook | Why only the host can supply it | Default when absent |
| :-- | :-- | :-- |
| `Source` | A domain source such as `k8s:<cluster>/<kind>/<namespace>/<name>` lets two reads of one object supersede each other (the route's `supersede: source`). The library sees a tool name and arguments; only the host knows which arguments name the same object | `mcp:<tool>?<sha256 of arguments>`: two identical calls supersede, two different ones do not |
| `Version` | Some results name a version of their own, such as a `resourceVersion`. The library cannot find it in an arbitrary result | `sha256:` of the body |
| `Eligibility` | The text that says when the item applies is the application's language | `<producer> <tool> result` |
| `Redactor` | What is sensitive depends on the deployment. The hook marks the item `lineage: redacted` so the change is visible | none |
| `Describer`, `DescribeResource` | Text for an image, audio or blob needs a model or a service the library does not have. The hook names the lineage it produced, `extracted` or `generated` | the block is suppressed as `non_text` |
| `Rerank` | A knowledge item needs a relevance score against the query (R-13, R-18); ranking is the application's, before the freeze | the read falls back to `evidence.tool_results` and is reported as `no_rerank` |
| `ResourceSource`, `ReadSource` | A domain source for a resource, as `Source` is for a call | the resource URI |
| `Variants` | Shorter forms of a body let the assembler shorten before it omits (R-16, R-18). The host computes and caches them by content hash; the library passes them | none |

Three options sit beside the hooks for the same reason. `KeyByCall` appends the call id to the source so two side-effecting calls with the same arguments never supersede; only the host knows which tools have effects, and `KeyByCallFromAnnotations` reads the server's `readOnlyHint` when the route marks the server verified. `TokenBudgets` caps the body of a named tool whose results are unbounded, such as a log. `NoVariants` names tools whose output must stay whole, such as a result that carries a token the next call must present.

What is not a hook: the body rule, the authority, the trust and the injection-risk fields. Those are fixed by the specification, and a host that could change them could make an observation look like an instruction.

## 6. The SDK's cache and `expired`

go-sdk caches `tools/list`, `resources/list` and `resources/read` results whose `ttlMs` is positive and serves a repeat from the cache without sending it. A served request never reaches the middleware, so the binding would not see a read the SDK answered itself.

The binding therefore keeps the items of every read with a positive `ttlMs`, with their original `freshness` and `expires`, and puts them in every `Batch()` until one of three things: the items expire, the server sends `resources/updated` for the URI, or the host reads the URI again. The first `Batch()` after the `ttlMs` has elapsed lists the items in `excluded` with reason `expired` and stage `producer`, which is what the MCP guide asks for a cached read reused in a later snapshot. Later batches omit them. A host that wants each read's items once sets `Options.DropCachedReads`.

For `tools/list` the cache costs nothing: a cached list is the list the proposals were built from. `tools/list_changed` empties the SDK's cache and marks the proposals stale; `Proposals()` reports `fresh: false` until the host lists again. A server without `ttlMs` stays fresh until `list_changed`. A stateless server sends no notifications, so a host lists at the start of each session.

The example agent's replay server has to advertise the recorded `ttlMs`. Without it the SDK sent a second `tools/list` the recording never had, and the replay drifted (finding 6 in `docs/hosting.md`).

## 7. What a host supplies

| Supplied | Where | Why the library cannot |
| :-- | :-- | :-- |
| The producer id | `Context.ProducerID` | It is the name the route policy lists the server under |
| The scope | `Context.Scope`: tenant, user, session, task, locale, step | The request's keys; the server never sends them. A `cacheScope: private` read without tenant or user is an error |
| Whether the server is verified | `Context.Verified` | A claim about the deployment, from the route policy |
| The call id | `Call.ID`, or `gosdk.Options.ID` | It is the model's `tool_use` id, so the observation and the call that made it share one id |
| The receipt time | `Call.ReceivedAt`, or `gosdk.Options.Now` | Freshness is the host's clock; a fixed clock makes a recording replayable |
| The read's purpose | `Read.Purpose`, or `gosdk.ForKnowledge(ctx, query)` | Whether the user chose the resource or a tool loop observed it is the application's knowledge |
| The capability policy | Any `capability.Policy`; `allowlist` is a stub | Deciding what the model may call is a review, with a pinned hash per tool |
| `producer: { id, kind: "mcp" }` on the batch | At the freeze | The batch is the producer's; the identity line is the snapshot's |
| The other batches | Instructions, state, history, query | Those are other producers; this one emits evidence only |
| The assembler, the tokenizer, the renderer | The snapshot's fields | Rendering and counting are the assembler's |

## 8. The worked example

`examples/agent/runs/2026-12-11/anthropic-2` is a complete run with a model in the loop, kept in the repository and replayed by `TestRecordedRuns` on every CI run without a network. The task: find the conformance cases that list rule R-15 and the commit that added per-tool token budgets, using the reference filesystem server and the git server on this checkout. The route is `checkout-qa` with producers `fs` and `git`, each listed for `evidence.tool_results`; the allow-list admits five filesystem tools and two git tools.

The second call shows every step of section 3 in files. The model's first call had asked for `list_allowed_directories`; its result is the one observation.

`calls/02/snapshot.json`, the frozen input, has six batches:

| Batch | Producer | Items |
| :-- | :-- | :-- |
| `policy-registry` | `policy` | `policy:checkout-qa` in `governance.instructions` |
| `capability-policy` | `capability_policy` | Seven `governance.capabilities` items, `tool:fs/directory_tree` to `tool:git/git_show`, each `authority: governing` with the canonical definition as its body and `source_version: poc/v1+sha256:<hash>` |
| `fs` | `mcp` | One `evidence.tool_results` item, the observation |
| `git` | `mcp` | none |
| `state-svc` | `state` | `task:state` in `state.task`: "Model call 2 of at most 12." |
| `conversation` | `interaction` | `turn:2` in `interaction.history`, the model's first turn as text, `authority: untrusted`, `lineage: generated`; `turn:1` in `interaction.query` |

The observation, as the mapper emitted it and the host added nothing to:

```json
{
  "id": "toolu_019UinJnnygCgWtTMkE7gSxs",
  "slot": "evidence.tool_results",
  "body": "{\"content\":\"Allowed directories:\\n/Users/mhillsma/Development/misc/cwa/openshift-ai/mcp-producer-go\"}",
  "source": "mcp:list_allowed_directories?44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a",
  "source_version": "sha256:400860b1026dcc943624b9feef1b8d803df572f0fa10b2a6da32c3147d000d24",
  "freshness": "2026-12-11T19:48:07.428204Z",
  "scope": { "task": "answer", "tenant": "example", "user": "operator" },
  "authority": "observation",
  "trust": "unverified",
  "lineage": "verbatim",
  "injection_risk": "untrusted_content",
  "eligibility": "fs list_allowed_directories result"
}
```

The id is the model's `tool_use` id. The source hash is the SHA-256 of `{}`, the call's arguments. The body is the server's text block as sent; this server wraps its text in a JSON object of its own.

`calls/02/trace.json`: `result.input_tokens` 2,028, twelve items included and none excluded. The capability items took 102 to 370 tokens each, the observation 26, the query 97. `defaults_filled` lists the fields the assembler filled on items that left them out, such as `token_budget` and `conflict_policy` on the instructions item. `context.snapshot_digest` is the hash of the snapshot bytes.

`calls/02/payload.json`, what the assembler rendered. `system` holds the instructions; `tools` holds the seven definitions as text; the user message is:

```text
<history id="turn:2" speaker="assistant">
tool_use toolu_019UinJnnygCgWtTMkE7gSxs list_allowed_directories {}
</history>
<task id="task:state">
Model call 2 of at most 12.
</task>
<observation id="toolu_019UinJnnygCgWtTMkE7gSxs">
{"content":"Allowed directories:\n/Users/mhillsma/Development/misc/cwa/openshift-ai/mcp-producer-go"}
</observation>
<query id="turn:1">
In the checkout you have tools for, each directory under conformance/cases holds a case.json ...
</query>
```

`calls/02/request.json` and `response.json` are the model request the agent built from the payload and the model's answer: two tool calls, `directory_tree` on `conformance/cases` and `git_log` with 50 commits. Each ran through the guard, which admits a call only when `tool:<server>/<name>` is in the grant's `allowed_ids`, and each result became an observation in call 3 under its `tool_use` id. `mcp/fs/calls.json` and `mcp/git/calls.json` hold every JSON-RPC exchange; `clock.json` holds every clock reading. The replay serves the exchanges from an in-memory server, the clock from the file and the model from `response.json`, and the four snapshots, payloads, traces, requests and responses come out byte for byte.

The run's figures, and twelve more findings from building and running the loop, are in `docs/hosting.md`.

## 9. Outside and inside OpenShift AI

Nothing in sections 3 to 8 names a platform. The library needs an MCP transport, a clock, a producer id and a scope; the example agent runs on a laptop with two stdio servers and a hosted model, and its tests run in CI with neither.

Inside OpenShift AI the same library is placed differently and changes nothing in the path:

- The server is found instead of configured: `discovery/mcpserver` reads the endpoint from the MCP lifecycle operator's `MCPServer` status (`verifiedEndpointURL`, or `address.url` from the `v1alpha1` API that OpenShift AI 3.5 serves), and the host connects over Streamable HTTP.
- The identity is the caller's: under `passthrough` the host forwards the user's token, so `Context.Scope` carries the user the cluster knows and the tenant the host chooses, since the snapshot schema requires one and the platform has none; a `cacheScope: private` read is scoped to them.
- `openshift-mcp-server` with `stateless = true` sends no notifications, so the host lists tools per session (section 6).
- Its error results carry `isError` with `structuredContent`; the body rule keeps the text and the structure (decision 8).

`docs/odh.md` has the manifest, the operator path and what the run on a cluster found. The three runs against an OpenShift AI 3.5.6 cluster, two through a port-forward with the Messages API and with a model the cluster serves, and one from a pod in the server's namespace, are `examples/agent/runs/2026-12-12/cluster-anthropic`, `cluster-openai` and `pod-openai`.md`, The cluster runs.
