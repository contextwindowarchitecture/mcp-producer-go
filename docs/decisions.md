# Decisions

The defaults this library takes where `guides/mcp.md` leaves a choice open, and the item-field defaults it carries from that guide. A host overrides a default through the option or hook the table names. A change to a row names the specification issue or revision that settled it.

## 1. Defaults for the open questions

Rows 1 to 7 are the open questions in `guides/mcp.md`; row 8 is one this library found. Each is an interim choice. Each gets an issue on `contextwindowarchitecture/contextwindowarchitecture`, and the library's behaviour follows the specification once it rules.

| # | Question | Default in this library | Visible how |
| :-- | :-- | :-- | :-- |
| 1 | Source or call key | `source` is the host's domain source when the `SourceFunc` hook returns one, for example `k8s:<cluster>/<apiVersion>/<kind>/<namespace>/<name>`; otherwise `mcp:<tool>?<sha256 of canonical arguments>`. Option `KeyByCall` appends the call id so two identical side-effecting calls never supersede each other. `KeyByCallFromAnnotations` reads the tool's `readOnlyHint`, only when `Context.Verified` is true | `Options.KeyByCall`, `Options.KeyByCallFromAnnotations`; documented in `docs/decisions.md` |
| 2 | `audience: ["user"]` content | Never a candidate. Reported in the `Report` struct returned beside the batch, not in `excluded`, because no exclusion code fits | `Report.Suppressed[]` with `why: audience_user` |
| 3 | Images, audio, blobs | Never candidates. Reported as suppressed. Optional `Describer` hook returns text emitted with `lineage: extracted` or `generated` | `Report.Suppressed[]` with `why: non_text`; `Hooks.Describer` |
| 4 | Prompts | The messages are not the producer's. `Mapper.ResourceItems(prompt)` emits the embedded resources in a `prompts/get` result as `evidence.tool_results` items with id `<prompt id>#<message index>.<block index>` and eligibility `"<producer id> prompt <name> embedded resource <uri>"`; text blocks are left to the application's interaction producer | `Mapper.ResourceItems` |
| 5 | Pinning the capability grant | The stub policy carries the reviewed SHA-256 per tool id in its file; an entry without one is pinned at first sight. A definition whose hash differs is declined with `hash_changed`, and the grant names only admitted ids. `source_version` is `<allow-list version>+sha256:<hash>`, as the guide's worked example shows | `capability/allowlist`; `Policy.Pinned()` |
| 6 | `_meta` hints | Ignored. No vendor keys are defined | `docs/decisions.md` |
| 7 | Producer fixtures | Defined by this repository under `conformance/`, in the layout `docs/fixtures.md` describes; lifted unchanged into the spec repository's `conformance/producer/` once accepted | `conformance/` |
| 8 | `isError` with `structuredContent` (not in `mcp.md`; found in `openshift-mcp-server`, which returns the error text plus `{ code, reason }` for a Kubernetes `Status` error) | Body is the text blocks, a blank line, then the canonical `structuredContent`; `lineage: extracted`. The `mcp.md` body rule would drop the text the model needs | `docs/decisions.md`; upstream issue |

## 2. Item-field defaults from `guides/mcp.md`

| Field | Default | Hook |
| :-- | :-- | :-- |
| `id` | The host's tool-call id | `Call.ID`, required |
| `body` | `structuredContent` canonical when present; else `text` blocks joined by a blank line; both when `isError` is true (default 8) | none |
| `source_version` | `sha256:` of the body unless the result names a version | `Hooks.Version` |
| `freshness` | `Call.ReceivedAt`, supplied by the host | required; makes fixtures deterministic |
| `expires` | Omitted for tool results; `ReceivedAt + ttlMs` for resources when `ttlMs > 0` | none |
| `scope` | Copied from `Context.Scope`; keys the host did not set are not set | none |
| `trust` | `unverified` | none |
| `injection_risk` | `untrusted_content`; omitted when `Context.Verified` is true. An assembler fills the slot default, `untrusted_content`, for an absent field, so the item is treated the same either way; the library never writes `none`, the one value that claims otherwise | none |
| `token_budget` | Omitted. `Options.TokenBudgets[tool]` sets it on the call's own item, for tools whose results are unbounded; pair it with a `head` variant so the assembler shortens before it omits | `Options.TokenBudgets` |
| `lineage` | `verbatim`; `extracted` after any conversion; `redacted` after `Hooks.Redactor` changed the body | `Hooks.Redactor` |
| `eligibility` | `"<producer id> <tool> result"`; never blank | `Hooks.Eligibility` |
| `isError: true` | Emitted like any result | none |
| JSON-RPC error | No item, no row; reported as suppressed with `why: rpc_error` | none |
| `resultType: "input_required"` | No item; reported as suppressed with `why: incomplete`. The application finishes the exchange before the freeze | none |
| Empty body | A result whose blocks leave no text, such as an image alone, yields no item and is reported as suppressed with `why: empty_result`; an item's body is non-blank text | `Hooks.Describer` |
| Embedded resource | Its own item with id `<call id>#<block index>`, `source` the resource `uri`, `source_version` the `lastModified` annotation else `sha256:` of the text, eligibility `"<producer id> <tool> embedded resource <uri>"` | `Hooks.ResourceSource` |
| `resource_link` text | `<uri> (<name>): <description>`, each part only when present, joined to the body as a text block; `lineage: extracted` | none |
| `Describer` text | Emitted in place of the block with the lineage the hook returns, `extracted` or `generated`; any other value becomes `extracted` | `Hooks.Describer` |
| `resource_link` | Stays as text in the call's body unless the host read it before the freeze | host calls `MapResource` |
| Resource read, id and slot | One item per `contents` entry with id `<read id>#<index>`; `Read.Purpose` `tool_results` gives `evidence.tool_results` and `observation`, `knowledge` gives `evidence.knowledge` and `reference_only` with `relevance` from `Hooks.Rerank` | `Read.Purpose`, `Hooks.Rerank` |
| Resource bound for `evidence.knowledge` without a score | `Hooks.Rerank` absent or returning `ok: false` sends the item to `evidence.tool_results` and reports it as suppressed with `why: no_rerank`; the item is still emitted | `Hooks.Rerank` |
| Resource `source` | The entry's `uri`; `Hooks.ReadSource` replaces it with a domain source | `Hooks.ReadSource` |
| Resource `source_version` | `Read.LastModified`, the `lastModified` annotation of the resource's `resources/list` entry, which the host passes since read contents carry no annotations in the MCP schema; else `sha256:` of the text | none |
| Resource eligibility | `"<producer id> resource <uri>"` | none |
| `cacheScope: "private"` | Items carry `Context.Scope`, which must set `tenant` or `user`; a read without either is an error, since the content depends on the caller's authorization | none |
| `cacheScope: "public"` | Items carry `Options.PublicScope` when the host set it, else `Context.Scope`; an empty `PublicScope` carries no scope | `Options.PublicScope` |
| Resource `blob` | No item; reported as suppressed with `why: non_text` unless `Hooks.DescribeResource` returns text | `Hooks.DescribeResource` |
| Variants | None by default. `Hooks.Variants` returns bodies cached by content hash. Per-tool `NoVariants` for tools whose output must stay whole, such as a result that carries a token the next call must present | `Hooks.Variants`, `Options.NoVariants` |

The library validates every batch it returns against the embedded `producer_batch.schema.json` in its tests, and offers `producer.Validate(batch)` to hosts. `Validate` also refuses any item outside `evidence.tool_results` and `evidence.knowledge`, the slots an mcp producer may send (R-15); `producer.ValidateJSON` checks the schema alone.

## 3. Tool definitions

| Field | Default | Hook |
| :-- | :-- | :-- |
| Proposal id | `tool:<producer id>/<tool name>` | none |
| Proposal body | Canonical JSON of `name`, `description` and `inputSchema`; `outputSchema` only with `Options.IncludeOutputSchema`; `title`, `icons`, `annotations` and `_meta` dropped | `capability.Options.IncludeOutputSchema` |
| Annotations | Passed beside the body in `Proposal.Annotations` for a policy that trusts the server; never in the body or the hash | none |
| Policy result | `Admitted` items under the policy's identity, `Declined` with `not_listed`, `hash_changed` or `unknown_route`, and the snapshot `Grant` | `capability.Policy` |

## 4. The Go SDK binding

| Behaviour | Default | Option |
| :-- | :-- | :-- |
| Where the binding sits | Sending middleware on `mcp.Client` for `tools/list`, `tools/call`, `resources/list`, `resources/read` and `prompts/get`; receiving middleware for `tools/list_changed`, `resources/list_changed` and `resources/updated`. One binding per client, one client per server | none |
| Ids | `call_<n>`, `read_<n>`, `prompt_<n>`, numbered per method from 1 | `Options.ID` |
| Receipt time | `time.Now` when the result arrives | `Options.Now` |
| Read purpose | `tool_results`; `gosdk.ForKnowledge(ctx, query)` on the read's context chooses `knowledge` | context |
| `Read.LastModified` | The `lastModified` annotation of the URI's entry in the last `resources/list` the client made | none |
| `ReadOnlyHint` | From the tool's annotations in the last `tools/list`; nil for a tool not listed | none |
| Proposal freshness | False after `tools/list_changed`, and once `ttlMs` has elapsed when the server gave one; a `tools/list` without `ttlMs` stays fresh until `list_changed` | none |
| Reads the SDK caches | The SDK serves a `resources/read` with positive `ttlMs` from its cache without reaching the middleware, so the binding keeps the read's items and emits them in every `Batch()` until `expires`, `resources/updated` for the URI or a prefix of it, or a new read of the URI. The first `Batch()` after `expires` lists them in `excluded` as `expired`, stage `producer` | `Options.DropCachedReads` |
| `list_changed` subscription | The SDK subscribes only when `ClientOptions` carries a handler; `gosdk.ClientOptions(base)` adds no-op handlers for tools and resources | host passes it to `mcp.NewClient` |
| Errors without a JSON-RPC code | Reported as suppressed with `why: rpc_error` and code 0 | none |
| Conversion | SDK results are converted to the wire types through their JSON form, so the mapping equals the fixtures' | none |

## 5. On the cluster

Choices the run on OpenShift AI 3.5.6 settled (2026-12-12). Each is where a deployer or a host would choose otherwise.

| Decision | Choice | Where |
| :-- | :-- | :-- |
| Server image | The upstream `quay.io/containers/kubernetes_mcp_server` v0.2.0 by digest: public, the same toolsets and config keys. The downstream `openshift-mcp-server` image needs a pull secret and a digest taken after `skopeo login` | `deploy/odh/openshift-mcp-server.yaml` |
| API version of the manifest | `mcp.x-k8s.io/v1`, the operator's stored version. A cluster that serves only `v1alpha1` gets a copy with that `apiVersion`; the fields used exist in both | `docs/odh.md`, The manifest |
| Reading `v1alpha1` | Through the operator module's own `ConvertTo`, which maps `Ready` to `Available` and `Verified`, then `status.address.url` as the endpoint, since `v1alpha1` has no `verifiedEndpointURL` and no gateway binding | `discovery/mcpserver/v1alpha1.go` |
| Listing scope | Each named namespace on its own, the cluster only when none is named, so a Role is enough for a pod | `discovery/mcpserver.List` |
| `network.ingressFrom` | Not set. The operator restricts to the listed peers under either posture when it is set, and the operator's namespace differs between OpenShift AI and ODH | `deploy/odh/openshift-mcp-server.yaml` |
| `scope.tenant` | The `MCPServer`'s namespace unless `-tenant` names another; the schema requires one and the platform has none | `examples/agent/profiles.go` |
| `scope.user` | The `-user` string on a laptop (`caller` in the recordings); in a pod, `system:serviceaccount:<namespace>:<account>`, the identity whose token is forwarded | `deploy/odh/cwa-run` |
| The pod | A Deployment whose pod runs once and then idles, so `oc cp` and reruns work on the same pod; the image built on the cluster from the checkout; the model the on-cluster vLLM server, the Messages API through a Secret the deployer creates | `deploy/odh/agent.yaml` |
| Cleanup | By kind and name, since `oc delete -f` on the `v1` manifest fails where only `v1alpha1` is served | `deploy/odh/cleanup.sh` |
| What the operator's condition proves | Reachability and HTTP speech only, for a `require_oauth` server: the unauthenticated handshake gets `401` and the operator counts it as reachable. A host that wants a verified handshake runs its own `initialize` with a token | `docs/odh.md`, Open points |
