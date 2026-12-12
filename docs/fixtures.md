# Producer fixtures

A fixture records what an MCP server returned and the batch a conformant producer emits for it. The cases under `conformance/cases/` are language-neutral JSON: an implementation in any language loads `input.json`, runs its mapper, and compares its batch and report with the expected files as canonical JSON (RFC 8785). `go test ./conformance` runs every case for this implementation and writes `conformance-report.json`.

## Layout

A case is one directory under `conformance/cases/`:

| File | Holds |
| :-- | :-- |
| `case.json` | `id`, `rules` (the R-numbers the case exercises) and a one-sentence `description` |
| `input.json` | The recorded responses and the host-side facts the mapper needs; see below |
| `expected.batch.json` | The batch, `{ items, excluded }`, as the mapper returns it |
| `expected.report.json` | The report: `suppressed` entries and, for a case with `tools`, the policy's `proposals` |

Expected files are stored indented with sorted keys for review; comparison is on canonical bytes, so formatting never matters.

## input.json

```json
{
  "recorded_from": { "server": "openshift-mcp-server", "commit": "40f8c6c3", "tool": "pods_list" },
  "context": { "producer_id": "crm-mcp", "scope": { "tenant": "northwind", "user": "u_91" }, "verified": false, "received_at": "2026-09-22T11:59:30Z" },
  "options": { "source_template": "crm:orders/{order_id}" },
  "calls": [ { "id": "obs:call_01", "tool": "lookup_order", "arguments": { "order_id": "8821" }, "result": { "content": [], "structuredContent": {} } } ],
  "reads": [ { "id": "r1", "uri": "file:///a.md", "purpose": "knowledge", "query": "refunds", "result": { "contents": [] } } ],
  "prompts": [ { "id": "p1", "name": "summarise", "result": { "messages": [] } } ],
  "tools": { "list": [], "allowlist": { }, "request": { "route": "support-chat", "user": "u_91", "at": "2026-09-22T12:00:00Z" } }
}
```

| Key | Meaning |
| :-- | :-- |
| `recorded_from` | Where the responses came from: `server` and its `commit` or `version`; a list when the entries come from more than one server. `probe -record` writes it from the server's `initialize` result. Free-form; the runner does not read it |
| `context` | `producer.Context`: `producer_id`, `scope`, `verified`. `received_at` is the default for entries that omit theirs |
| `options` | `producer.Options` (`key_by_call`, `key_by_call_from_annotations`, `no_variants`, `public_scope`, `token_budgets`), `capability.Options` (`include_output_schema`) and the built-in hooks below |
| `calls[]` | One `tools/call` each: `id`, `tool`, `arguments`, optional `read_only_hint` and `received_at`, and `result`, the JSON-RPC result, or `error`, the JSON-RPC error |
| `reads[]` | One `resources/read` each: `id`, `uri`, `purpose` (`tool_results`, the default, or `knowledge`), `query`, optional `last_modified` (the resource's `lastModified` from `resources/list`) and `received_at`, and `result` or `error` |
| `prompts[]` | One `prompts/get` each: `id`, `name`, optional `received_at`, `result` |
| `tools` | A `tools/list` result's `tools` as `list`, the allow-list `File` the stub policy loads, and the `request` it decides for |

The batch holds the items of every call, read and prompt, in that order. Every batch must pass `producer.Validate`.

## Built-in hooks

Hooks are code, so a fixture names a deterministic built-in instead. Each is simple enough to port.

| Option | Hook | Behaviour |
| :-- | :-- | :-- |
| `source_template` | `Hooks.Source` | A string with `{tool}`, `{producer}`, `{call_id}` and `{<argument>}` placeholders; an argument placeholder takes the argument's string or number value. A template with a placeholder the call cannot fill yields no source, so the default applies |
| `read_source_template` | `Hooks.ReadSource` | The same, with `{uri}`, `{read_id}` and `{producer}` |
| `eligibility_template` | `Hooks.Eligibility` | The same placeholders as `source_template` |
| `redact` | `Hooks.Redactor` | A list of `{ "find": "...", "with": "..." }`; each literal occurrence is replaced, in order. The body changed when any was found |
| `head` | `Hooks.Variants` | One variant `{ id: "<item id>.head", method: "head", lineage: "extracted" }` holding the body's first `head` characters, only when the body is longer |
| `describe` | `Hooks.Describer`, `Hooks.DescribeResource` | `"mime_label"`: the text `<type> <mimeType>` (for a blob, `blob <mimeType>`) with lineage `extracted` |
| `rerank` | `Hooks.Rerank` | A number: every knowledge read scores it. Absent: no reranker, so knowledge reads fall back to tool results |

## expected.report.json

```json
{
  "suppressed": [ { "call_id": "c1", "block": 2, "type": "image", "why": "non_text" } ],
  "proposals": { "admitted": [], "declined": [ { "id": "tool:crm-mcp/refund_order", "reason": "not_listed" } ], "grant": { "policy_producer": "capability-policy", "allow_list_version": "v3", "allowed_ids": [] } }
}
```

`proposals` is present only when the input has `tools`. `suppressed` is always present, `[]` when nothing was suppressed.

## conformance-report.json

The runner writes one report for the whole corpus, in the shape of the specification repository's `implementations/<language>.json`: `source`, the module path; `report.implementation` with `name`, `version` and `language`; `report.contract` with the `repository`, `commit` and `dirty` flag of the embedded contract; and `report.cases[]` with each case's `id`, `rules`, `outcome` (`passed` or `failed`) and `detail`. A test fails when the committed report differs from a fresh run.

## Recording

```sh
go run ./cmd/mcp-producer probe -testserver -record conformance/cases/<id>/input.json -id c1 call <tool> '{"arg":1}'
go run ./cmd/mcp-producer probe -url http://localhost:3001/mcp -record conformance/cases/<id>/input.json -id r1 read <uri>
```

`probe -record` appends the request and its JSON-RPC result or error to the named list of `input.json`, creating the file with an empty `context` when it does not exist, and fills `recorded_from` from the server's `initialize` result. For a read it also looks the URI up in `resources/list` and records its `lastModified` as `last_modified`. The case author then sets `context`, `options` and `case.json` by hand. Responses are recorded once and committed; the runner never calls a server.

The cases in this repository record from `conformance/testserver`, from `@modelcontextprotocol/server-everything` 2.4.1 (`npx -y @modelcontextprotocol/server-everything@2.4.1 streamableHttp`, port 3001) and, for the four cases shaped like the reference server's `pods_list` and `resources_get` results (`call-structured-list-items`, `call-is-error-structured`, `call-paged-list`, `source-cluster-prefix`), from `kubernetes-mcp-server` v0.2.0 deployed on an OpenShift AI 3.5.6 cluster by `deploy/odh/openshift-mcp-server.yaml` (2026-12-12, through `oc port-forward` with the caller's token). That image reports its name as `kubernetes-mcp-server` and no version in `recorded_from`. Until then those four cases used the test server's imitations of the tools.

## Regenerating

```sh
go run ./cmd/mcp-producer map -case conformance/cases/<id>
```

rewrites the case's expected files from its `input.json` with this implementation. Review the diff against `guides/mcp.md` before committing: the expectation is the guide's, and the implementation is checked against it, never the other way round.
