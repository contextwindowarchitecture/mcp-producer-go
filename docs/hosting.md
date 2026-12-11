# Hosting

What a host does with this library, and the result shapes of the two servers the fixtures and tests use. The facts about `openshift-mcp-server` come from its source at commit `40f8c6c3`; those about `@modelcontextprotocol/server-everything` from version 2.4.1 over Streamable HTTP.

## Binding to the Go SDK

```go
client := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "1"}, gosdk.ClientOptions(nil))
binding := gosdk.Attach(client, producer.Context{ProducerID: "ocp-mcp", Scope: scope}, gosdk.Options{})
session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint}, nil)

// Before the model call: list, propose, let the capability policy decide.
tools, _ := session.ListTools(ctx, nil)
proposals, fresh, _ := binding.Proposals()
result, _ := policy.Propose(capability.Request{Route: route, User: user, At: now}, proposals)

// During the model call: the client is used as usual.
session.CallTool(ctx, &mcp.CallToolParams{Name: "pods_list", Arguments: args})
session.ReadResource(gosdk.ForKnowledge(ctx, query), &mcp.ReadResourceParams{URI: uri})

// At the freeze: one batch for this model call.
batch, report := binding.Batch()
err = producer.Validate(batch)
```

| Step | Rule |
| :-- | :-- |
| One `Binding` per `mcp.Client`, one client per server | The `Context` names the server: `ProducerID`, `Scope`, `Verified` |
| `gosdk.ClientOptions` | Sets the list-changed handlers; without them the SDK never subscribes to `tools/list_changed` on a 2026-07-28 server and the proposal snapshot is refreshed only by `ttlMs` |
| `Proposals()` | One proposal per tool of the last complete `tools/list`; `fresh` is false after `tools/list_changed` or once `ttlMs` elapsed. List again before proposing when it is false |
| `Batch()` | The items mapped since the last call, plus the items of earlier reads the SDK may still serve from its cache (see below). Validate it, then freeze |
| `ForKnowledge(ctx, query)` | Marks the reads made with that context for `evidence.knowledge`; `Hooks.Rerank` must score them or they fall back to tool results |
| Ids | `call_<n>`, `read_<n>`, `prompt_<n>` per method; `Options.ID` substitutes the host's ids |
| Transport errors | A `tools/call` or `resources/read` that fails without a JSON-RPC error is reported as suppressed with `why: rpc_error` and code 0 |
| `Options.Producer.TokenBudgets` | Per tool name, the `token_budget` of that tool's item. With a shorter variant from `Hooks.Variants` the assembler takes the variant within the cap; without one it omits the item as `over_budget`. For a log or list tool, set both |

### The SDK's cache

go-sdk v1.9.1 caches `tools/list`, `resources/list` and `resources/read` results whose `ttlMs` is positive (SEP-2549) and serves repeats from the cache without sending them, so a served request never reaches the middleware. Two consequences:

- A repeated `tools/list` within `ttlMs` is the cached list. The snapshot behind `Proposals()` is the same list, so nothing is lost. `tools/list_changed` empties the SDK cache and marks the snapshot stale; the next `ListTools` is sent and refreshes it.
- A repeated `resources/read` within `ttlMs` is the cached result and the binding does not see it. The binding therefore keeps the items of every read with a positive `ttlMs`, with their original `freshness` and `expires`, and puts them in every `Batch()` until they expire, the server sends `resources/updated` for the URI, or the host reads the URI again. The first `Batch()` after such a read's `ttlMs` has elapsed lists its items in `excluded` with reason `expired` and stage `producer`, as `guides/mcp.md` asks for a cached read reused in a later snapshot; later batches omit them. A read made in the current model call is a candidate whatever its `expires`, and the assembler excludes it itself when it has expired. A host that wants each read's items once sets `Options.DropCachedReads`.

`resources/updated` is sent only for URIs the session subscribed to (`session.Subscribe`); a server without `SubscribeHandler` refuses the subscription. The SDK's `Subscribe` returns before the server has registered the listen, so an update sent at once can be missed.

### Stateless servers

`openshift-mcp-server` with `stateless = true` holds no session and sends no notifications. The binding then learns of a changed tool list only from `ttlMs`; a host lists tools at the start of each session and proposes from that list.

## The round trip

`examples/host` is a complete host for one model call: `go run ./examples/host` runs it against the in-process test server, `-url` or `-cmd` against another server, with `-allow`, `-call` and `-args` naming the tools and the call. It freezes four batches, each under the identity the host authenticated:

| Batch | Producer | Items |
| :-- | :-- | :-- |
| `policy-registry` (`policy`) | The host | One `governance.instructions` item, `trust: verified` |
| `capability-policy` (`capability_policy`) | `capability/allowlist` | One `governance.capabilities` item per admitted tool; the snapshot's `capabilities` is the stub's `Grant` |
| The MCP producer (`mcp`) | `binding.Batch()` | The call's items as the producer emitted them, `producer: { id, kind: "mcp" }` added by the host |
| `conversation` (`interaction`) | The host | One `interaction.query` item |

The route policy is the `odh-agent-loop` draft in `mapping.md`, which lists the MCP producer for `evidence.tool_results` and `evidence.knowledge` with `supersede: source`, `max_age_seconds: 3600`, `required_scope: ["user"]` and `max_per_source: 3`; the profile is the specification's `tool-agent` placement. The host's hooks give one-object tools a `k8s:<cluster>/<apiVersion>/<kind>/<namespace>/<name>` source, every long body a 200-character head variant, and the log and list tools a `token_budget`.

`assembler.Assemble` takes the snapshot bytes and returns the payload and the trace, or a refusal and the trace, or `*assembler.SnapshotRejectedError` for a snapshot it will not assemble. The host's tests show what the assembler does with this producer's batches:

| Check | How the test produces it | Trace |
| :-- | :-- | :-- |
| Producer rows precede assembler rows | A read from an earlier model call, kept past its `ttlMs`, and two identical calls | `producer:expired` then `assembler:superseded` |
| `producer_slot_not_allowed` | The route lists the producer for `evidence.knowledge` only; a tool result arrives | The item is excluded |
| `untrusted_content_unmarked` | The assembler fills an absent `injection_risk` with the slot default, so a `Context.Verified` batch is admitted as untrusted content. The test sets `injection_risk: "none"` on the item, which the producer never writes | Excluded without `verified: true` on the route's listing; admitted with it |
| `tier_upgrade_not_allowed` | The test sets `tier: "protected"` on the item, which the producer never writes | The item is excluded |
| Snapshot rejected | The MCP batch is listed twice | `SnapshotRejectedError`: the producer heads two batches |
| `superseded` | Two `resources_get` of one object share a source; two pages of `pods_table` do not | One row, `superseded_by` the later call; none for the pages |
| `token_budget` | `long_log` with a budget of 60 tokens and a head variant, then a budget of 20 | A `compressed` row with the head variant, then `over_budget` |

## A model in the loop

`examples/agent` is the host with a model in the loop, in its own module so the library's `go.mod` carries no model SDK. It runs two servers, the reference filesystem server over `npx` as producer `fs` and the git server over `uvx` as producer `git`, both confined to one checkout, and asks the model a question about that checkout's files and history (`task.go`). `examples/internal/cwa` holds the route policy, the profile, the allow-list stub and the snapshot builder the host and the agent share.

Per model call, in order:

| Step | Who | What |
| :-- | :-- | :-- |
| List | Agent | `tools/list` on each server; a binding's proposals that are not fresh are listed again once |
| Grant | `capability/allowlist` | One `governance.capabilities` item per admitted tool, the `Grant` with the allowed ids |
| Batch | Binding, then agent | `Batch()` hands out the items mapped since the last call; the agent appends them to the items of earlier calls and freezes the whole as this call's batch, since one batch holds every observation this model call should see (`guides/mcp.md`) |
| Freeze | `cwa.Route.Snapshot` | `assembly_time` read once; one `state.task` item (the call count and what the guard did last, `authority: state`); one `interaction.history` item per earlier model turn (`lineage: generated`, `authority: untrusted`); the question as `interaction.query` |
| Assemble | `assembler-go` | Payload and trace, or a refusal, which ends the run |
| Request | `buildRequest` | The payload's `system` entries in order, its one user message as rendered, and its `tools` entries parsed back into definitions and sent natively |
| Call | `model.Model` | The provider returns text, tool calls, a stop reason and usage |
| Guard | Agent | Each tool call is checked against `Grant.AllowedIDs` as `tool:<producer>/<name>`; a denied call never reaches a server and is reported in `state.task` on the next call |
| Execute | Client, through the binding | `tools/call` under the model's `tool_use` id, through `Options.ID`, so the observation carries the id of the call that made it |

The loop ends when the model answers without a tool call, when it stops for another reason, when the assembler refuses, or at `-max-calls`.

### The recording

A run writes, under its directory: `calls/NN/{snapshot,payload,trace,request,response}.json` per model call (`error.json` in place of `response.json` when the provider failed), `mcp/<producer>/tools.json` and `mcp/<producer>/calls.json` with each server's exchanges, `clock.json` with every instant the run read, `run.json` with the settings, per-call counts and usage, the stop reason, the answer and its check, and `answer.md`.

`-replay <dir>` runs the loop again from those files alone: each server is served in memory from its recorded `tools/list` and `tools/call` results, with the recorded `ttlMs` so the SDK's cache behaves as it did; the model is answered by the request's canonical hash; the clock returns the recorded instants in order. Every per-call file must match byte for byte. `TestRecordedRuns` does this for every run under `runs/`, so CI needs no model, no key, no server and no network.

### Findings

What the agent needed that the library or the specification did not give, and what it did about each. Each becomes a change to this repository, an upstream issue, or a documented limit.

| # | Finding | Where it stands |
| :-- | :-- | :-- |
| 1 | `Batch()` hands each item out once. A host with a loop must carry the observations of earlier model calls into every later batch itself; the route's `max_age_seconds`, `supersede` and `max_per_source` then bound what the assembler keeps of them. The agent does this in `server.batch` | Candidate library change: an option on the binding to keep items across batches, decided after the live run shows how long a loop's batches get |
| 2 | An observation item has no field for the tool name or arguments, and its default id is `call_<n>`. The agent passes the model's `tool_use` id through `Options.ID` and writes the tool name and arguments into the model's own history turn, so the model can pair an observation with the call it made | Documented here; the host owns the pairing |
| 3 | The `cwa-messages/v1` payload carries each admitted tool as text in `tools`. The Messages API and chat-completions APIs take definitions natively. The agent parses the text back into a definition and sends that; the text itself is not sent, so the trace's hash covers bytes the model reads in another form | Upstream issue to draft: how a renderer hands tool definitions to an API that takes them natively |
| 4 | Every model call is a new single-turn request with one user message. The model's earlier turns and every observation are text inside that message, not a native assistant and `tool_result` chain. The provider's prompt cache covers only the tools and system prefix | By the specification (R-7, R-12); the per-step cost is open question 4 of `guides/harness.md`. Measured per call by the live run: `input_tokens` counted by the assembler, `cache_read` and `cache_write` reported by the provider, in `run.json` |
| 5 | The `state.task` item takes `authority: state`. A first draft wrote `governing`, and the assembler excluded it as `authority_not_allowed`: the authority a slot takes is the slot's, and the assembler enforces it | Fixed in `cwa.Route.Snapshot` |
| 6 | A replay of a recorded run drifted after the second call: the in-memory replay server answered `tools/list` without the recorded `ttlMs`, so the SDK's cache in front of the middleware no longer served the second list, the binding saw one request more, and every later instant from the clock shifted. The replay server now serves the recorded `ttlMs` and `cacheScope` | Fixed in `replayTransport`. The same cache shapes what the binding sees in a live run |
| 7 | `tool_use` input recorded through indented JSON reads back with different whitespace. The agent compacts it before writing the history turn | Fixed in `turnBody` |

Findings from the live run are added here when it is kept under `examples/agent/runs/`.

## Result shapes: `openshift-mcp-server`

| Tools | Result | Items |
| :-- | :-- | :-- |
| `pods_list`, `pods_list_in_namespace`, `resources_list`, `events_list`, `nodes_top`, `pods_top` | `content[0]` text as table or YAML (`list_output`) plus `structuredContent`; a list is wrapped as `{ "items": [...] }`, a table as `{ "columns": [...], "items": [...] }` | One item, body the canonical `structuredContent`; the text is dropped |
| `resources_get`, `pods_get` | Text plus `structuredContent` with one object | One item, body the canonical object; `Hooks.Source` can name the object (`k8s:<cluster>/<apiVersion>/<kind>/<namespace>/<name>`) so two gets of one object share a source |
| `namespaces_list`, `projects_list`, `pods_log`, `pods_exec`, `nodes_log`, Helm and most toolset tools | Text only | One item, text blocks joined by a blank line; give logs a `head` variant through `Hooks.Variants` |
| Any tool error | `isError: true`, `content[0]` the error text; a Kubernetes `Status` error adds `structuredContent: { code, reason }` | One item, text then a blank line then the canonical structured error, `lineage: extracted` |
| `vm_console_screenshot` (kubevirt) | Text and `image` blocks | One item from the text; the image suppressed as `non_text` unless `Hooks.Describer` describes it |
| Over `max_result_bytes` | JSON-RPC error | No item; suppressed as `rpc_error` |
| Paged `pods_list` (`limit`, `continue`) | One result per page | One item per page; the `continue` argument makes the sources differ |
| `tools/list` under `read_only = true` | Only read-only tools are listed | Proposals for the listed tools only; `readOnlyHint` is on every tool and, with `KeyByCallFromAnnotations` on a verified route, keys writing calls by call |
| `confirmation_rules` | Elicitation during `tools/call` | The SDK completes it before the result returns; an `input_required` result is suppressed as `incomplete` |

Fixtures shaped like these results record from `conformance/testserver` (`pods_table`, `resources_get`) until a cluster is available; `docs/fixtures.md` names them.

## Result shapes: `server-everything` 2.4.1

| Request | Result | Items |
| :-- | :-- | :-- |
| `tools/list` | 23 tools, `ttlMs: 60000`, `cacheScope: public` | Proposals fresh for a minute |
| `get-structured-content` | Text and `structuredContent` | One item, body the canonical structured content |
| `get-resource-reference` | Text, an embedded `resource` block, text | One item for the text, one for the resource (`<call id>#1`) |
| `get-resource-links` | Text and `resource_link` blocks | One item; each link joins the body as `<uri> (<name>): <description>`, `lineage: extracted` |
| `get-annotated-message` | A text block with `audience: ["user"]` and `priority` | Suppressed as `audience_user`; with no other block the result is also `empty_result` |
| `get-tiny-image` | Text, `image`, text | One item from the two texts; the image suppressed |
| Static documents `demo://resource/static/document/*.md` | One text contents, `ttlMs: 3600000`, `cacheScope: public` | One item with `expires` an hour after receipt |
| Collection `demo://resource/collection/summer-specials` | Five contents, `ttlMs: 0`, `cacheScope: private` | Five items, no `expires`; `Context.Scope` must set `tenant` or `user` |
| Dynamic blobs `demo://resource/dynamic/blob/<n>` | One blob contents | Suppressed as `non_text` unless `Hooks.DescribeResource` describes it |
| `resource-prompt` (`resourceType`, `resourceId`) | Messages with one embedded resource | One item `<prompt id>#1.0` |
| Unknown tool, missing resource | JSON-RPC error `-32602` | No item; suppressed as `rpc_error` |
| `trigger-list-changed`, `trigger-resource-update` | Notifications to a subscribed session | Proposals turn stale; kept read items are dropped |
