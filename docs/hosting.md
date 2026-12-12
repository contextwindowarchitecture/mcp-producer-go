# Hosting

What a host does with this library, and the result shapes of the two servers the fixtures and tests use. The facts about `openshift-mcp-server` come from its source at commit `40f8c6c3` and, for the four recorded cases `docs/fixtures.md` names, from `kubernetes-mcp-server` v0.2.0 running on a cluster; those about `@modelcontextprotocol/server-everything` from version 2.4.1 over Streamable HTTP.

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

`examples/agent` is the host with a model in the loop, in its own module so the library's `go.mod` carries no model SDK. Its `checkout` profile runs two servers, the reference filesystem server over `npx` as producer `fs` and the git server over `uvx` as producer `git`, both confined to one checkout, and asks the model a question about that checkout's files and history (`task.go`). Its `cluster` profile runs one server, the `openshift-mcp-server` the MCP lifecycle operator deployed, over Streamable HTTP with the caller's bearer token on every request, as producer `<namespace>/<name>`, and asks about that namespace (`profiles.go`). `run.json` names the profile, so a replay rebuilds the same route. `examples/internal/cwa` holds the route policy, the profile, the allow-list stub and the snapshot builder the host and the agent share.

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
| 4 | Every model call is a new single-turn request with one user message. The model's earlier turns and every observation are text inside that message, not a native assistant and `tool_result` chain. The provider's prompt cache can cover only the tools and system prefix | By the specification (R-7, R-12); the per-step cost is open question 4 of `guides/harness.md`. Measured by the live runs below: the user message grew from 476 to 42,109 characters over four calls in the first run and to 54,582 in the second, and was sent whole each time. In the second run the cached prefix of tools and system was 2,855 tokens, read on every call after the first; the uncached input was 227, 376, 16,388 and 24,577 tokens, so the cache covered 92 percent of the second call and 10 percent of the fourth. The per-step cost is the re-sent user message |
| 5 | The `state.task` item takes `authority: state`. A first draft wrote `governing`, and the assembler excluded it as `authority_not_allowed`: the authority a slot takes is the slot's, and the assembler enforces it | Fixed in `cwa.Route.Snapshot` |
| 6 | A replay of a recorded run drifted after the second call: the in-memory replay server answered `tools/list` without the recorded `ttlMs`, so the SDK's cache in front of the middleware no longer served the second list, the binding saw one request more, and every later instant from the clock shifted. The replay server now serves the recorded `ttlMs` and `cacheScope` | Fixed in `replayTransport`. The same cache shapes what the binding sees in a live run |
| 7 | `tool_use` input recorded through indented JSON reads back with different whitespace. The agent compacts it before writing the history turn | Fixed in `turnBody` |

| 8 | A server lists its tools in an order of its own, and the grant's items followed it into the snapshot, so the bytes of a frozen snapshot depended on the server. The replay server, a go-sdk server, lists by name, and the live filesystem server does not; every payload and trace still matched, since the renderer orders by id. The agent now sorts proposals by id before the policy sees them | Fixed in `agent.propose`. The kept run's snapshots were regenerated from its replay under the fix; its payloads, traces, requests, responses, exchanges and clock are the live bytes |
| 9 | `estimate-utf8/v1` with `margin_percent: 10` undercounts this model's tokens: the assembler counted 1,956, 2,028, 8,176 and 12,365 tokens for the four calls, the provider 3,082, 3,237, 13,859 and 22,030, so the estimate is 37 to 44 percent under. R-16 asks for a margin that covers the error, and 10 percent does not; the provider's count also includes the tool definitions in their native form, which the renderer counts as text | Documented limit for now. The host should declare a tokenizer that counts this model's tokens, or a margin near 80 percent; which one is decided with the write-up |
| 10 | The first live run wrote no cache entry: `cache_creation_input_tokens` was 0 on every call. The client set the breakpoint as a zero-value `BetaCacheControlEphemeralParam`, which the SDK's `omitzero` drops from the body. The prefix of tools and system, about 7,000 characters, is above the model's 512-token minimum, so the entry would have been written | Fixed in `model.Anthropic`, with a test on the wire body. The second run wrote 2,855 tokens on the first call and read them on each of the next three (finding 4) |
| 11 | The `xml:` wraps escape `<` and `>` in every body. The model read `tool:&lt;producer&gt;/&lt;name&gt;` in a case description, said so in its answer, and reasoned that the file holds the angle brackets. The renderer is correct by the conformance cases; the model has to know the text is escaped | Documented here; the instructions could say that bodies are XML-escaped |
| 12 | The model asked for 31 `read_text_file` calls in one turn, one per `case.json`, in both runs. All 31 ran, each observation carried its `tool_use` id, and the fourth snapshot held 47 items with nothing excluded or compressed under a budget of 60,000. The route's `max_per_source: 3` did not bite because every file is its own source | No change. A smaller budget would exercise fitting; the head variant at 4,000 runes was never needed, since the longest body was under that |
| 13 | Two runs of the same task differ in the model's second step: `search_files` for `**/case.json` in the first, `directory_tree` in the second, whose result is larger. Everything a run records is replayable; nothing makes two live runs alike. The assembler's estimate stayed 37 to 44 percent under the provider's count in both | Documented here. A comparison across runs reads `run.json`, not the snapshots |
| 14 | The snapshot schema requires `scope.tenant` (`minLength: 1`). The first cluster run was refused by the assembler before its first model call, with the route's tenant empty as `docs/odh.md` had suggested for ODH, which has no tenant. The schema leaves no way to send none; the choice is the host's and the route policy's | Fixed in `profiles.go`: the cluster profile takes the `MCPServer`'s namespace as the tenant unless `-tenant` names another; `docs/odh.md` corrected |
| 15 | Against the same server, the same five tools and the same question, `claude-opus-5-5` and `qwen3-8b` made the same three tool calls with near-identical arguments and received the same items: the producer and the loop did not differ between providers. The 8B model's answer omitted the pod status, the first part of a three-part question | Reported by the check in `run.json`; the recording holds the payload it answered from. No change |
| 16 | A Role grants nothing at the cluster scope, and `List` with `Namespaces` set listed the cluster and filtered afterwards, so the first pod run was refused before discovery. `List` now lists each named namespace on its own; `TestListNamespaced` refuses cluster-scope lists the way the API server does. A `Reconciler` under a manager needs the same restriction in the manager's cache options, which is the host's to set | Fixed in `discovery/mcpserver` |
| 17 | From the pod, `qwen3-8b` passed the check that it failed through the port-forward, with the same settings and the same question: three calls, the status in the answer. Whether a small model keeps an observed fact in its answer varies between runs; the check records it and the recording keeps it, and nothing in the producer or the assembler differed | Documented; the check stays a finding, not a pass criterion |

### The live runs

Both under `runs/2026-12-11/`: `claude-opus-5-5`, effort `medium`, 16,000 max output tokens, budget 60,000, four model calls each in about 32 seconds, stop `end_turn`, the check passed. Each answer named the three cases that list R-15 with their descriptions word for word and the commit `6463f79` by its full hash and subject. The first run, before the cache fix of finding 10:

| Call | Items in | Excluded | Counted by the assembler | Provider input | Provider output | Tool calls |
| --: | --: | --: | --: | --: | --: | :-- |
| 1 | 10 | 0 | 1,956 | 3,082 | 54 | `list_allowed_directories` |
| 2 | 12 | 0 | 2,028 | 3,237 | 219 | `search_files` for `**/case.json`, `git_log` with 100 commits |
| 3 | 15 | 0 | 8,176 | 13,859 | 3,249 | 31 `read_text_file`, one per case |
| 4 | 47 | 0 | 12,365 | 22,030 | 705 | none: the answer |

Cache reads and writes were zero on every call (finding 10). Total: 42,208 input and 4,227 output tokens.

The second run, with the breakpoint sent:

| Call | Items in | Counted by the assembler | Provider input, uncached | Cache write | Cache read | Provider output | Tool calls |
| --: | --: | --: | --: | --: | --: | --: | :-- |
| 1 | 10 | 1,956 | 227 | 2,855 | 0 | 54 | `list_allowed_directories` |
| 2 | 12 | 2,028 | 376 | 0 | 2,855 | 215 | `directory_tree`, `git_log` with 50 commits |
| 3 | 15 | 11,280 | 16,388 | 0 | 2,855 | 3,272 | 31 `read_text_file`, one per case |
| 4 | 47 | 15,483 | 24,577 | 0 | 2,855 | 605 | none: the answer |

Total: 41,568 uncached input, 8,565 cached, 4,146 output tokens.

### The cluster runs

Three under `runs/2026-12-12/`, profile `cluster`: `kubernetes-mcp-server` v0.2.0 deployed by `deploy/odh/openshift-mcp-server.yaml` on an OpenShift AI 3.5.6 cluster; producer `cwa-poc/openshift-mcp-server`, five allowed tools, `scope.tenant` `cwa-poc`. The first two were reached through `oc port-forward` with the caller's token and `scope.user` `caller`; the third ran as a pod in the namespace (`deploy/odh/agent.yaml`) with the pod's service account as the caller. The task asks about the namespace the server runs in: the pods and their status, the server pod's image, service account and port, and the Services (`profiles.go`).

`cluster-anthropic`: `claude-opus-5-5`, effort `medium`, 16,000 max output tokens, budget 60,000; three model calls in 7 seconds, stop `end_turn`, the check passed. The answer gave the pod as Running, the image by digest, the service account, the port and the one Service with its selector.

| Call | Items in | Counted by the assembler | Provider input, uncached | Cache write | Cache read | Provider output | Tool calls |
| --: | --: | --: | --: | --: | --: | --: | :-- |
| 1 | 8 | 1,899 | 202 | 3,075 | 0 | 176 | `pods_list_in_namespace` cwa-poc, `resources_list` Service in cwa-poc |
| 2 | 11 | 2,194 | 840 | 0 | 3,075 | 113 | `pods_get` the server's pod |
| 3 | 13 | 3,751 | 4,288 | 0 | 3,075 | 297 | none: the answer |

Total: 5,330 uncached input, 6,150 cached, 586 output tokens.

`cluster-openai`: `qwen3-8b`, served by vLLM on the same cluster as a KServe `InferenceService` (`--enable-auto-tool-choice --tool-call-parser=hermes`, thinking off, `max_model_len` 16,384), reached through `oc port-forward` to the predictor pod with `-provider openai -base-url http://localhost:18000/v1 -effort "" -max-tokens 4000 -budget 10000`; four model calls in 20 seconds, stop `stop`, the check failed on `Running` (finding 15).

| Call | Items in | Counted by the assembler | Provider input | Provider output | Tool calls |
| --: | --: | --: | --: | --: | :-- |
| 1 | 8 | 1,899 | 2,019 | 33 | `pods_list_in_namespace` cwa-poc, limit 50 |
| 2 | 10 | 2,063 | 2,252 | 48 | `pods_get` the server's pod |
| 3 | 12 | 3,610 | 4,576 | 37 | `resources_list` Service in cwa-poc |
| 4 | 14 | 3,746 | 4,767 | 157 | none: the answer |

Total: 13,614 input and 275 output tokens; the endpoint reports no cache fields.

`pod-openai`: the same `qwen3-8b` and the same settings, from the pod `deploy/odh/agent.yaml` runs in `cwa-poc`. The entrypoint found the server through `discovery/mcpserver` as the service account, listed its tools through the producer, and ran the agent with the service account's token; `scope.user` is `system:serviceaccount:cwa-poc:cwa-agent`. Three model calls in 23 seconds, stop `stop`, the check passed: this time the answer carried the pod status (finding 17).

| Call | Items in | Counted by the assembler | Provider input | Provider output | Tool calls |
| --: | --: | --: | --: | --: | :-- |
| 1 | 8 | 1,899 | 2,019 | 34 | `pods_list_in_namespace` cwa-poc |
| 2 | 10 | 2,366 | 2,692 | 85 | `pods_get` the server's pod, `resources_list` Service in cwa-poc |
| 3 | 13 | 4,036 | 5,186 | 274 | none: the answer |

Total: 9,897 input and 393 output tokens.

`runs/2026-12-12/cluster/` holds the probe's `tools/list` from the same server, one batch built from a `pods_list_in_namespace` result through the producer middleware, and the `discovery/mcpserver` listing of the `MCPServer`; `runs/2026-12-12/pod/` holds the listing and the `tools/list` the pod made as the service account.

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
