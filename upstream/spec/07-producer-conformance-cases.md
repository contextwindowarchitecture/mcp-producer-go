# Producer conformance cases under conformance/producer/

Label: `conformance`. Open question 7 in `guides/mcp.md`: "Nothing tests producers." Filed 2026-12-11 as https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/18.

## What should change

Add `conformance/producer/` beside `conformance/cases/`: language-neutral cases for MCP adapters, each a recorded MCP response and the producer batch a conformant adapter emits for it, and extend `conformance/import_report.py` so an adapter's report can be listed under `implementations/` the way an assembler's is.

### Layout

One directory per case under `conformance/producer/cases/`, with four files, in the shape the assembler cases already use:

| File | Holds |
| :-- | :-- |
| `case.json` | `id`, `rules` (the R-numbers the case exercises) and a one-sentence `description` |
| `input.json` | The recorded JSON-RPC results of `tools/call`, `resources/read`, `prompts/get` and `tools/list`, with the host-side facts the mapping needs: producer id, scope, `verified`, receipt time, the host's options, and for a read its purpose, query and the `lastModified` from `resources/list`. Where the mapping leaves a choice to the host (source, eligibility, redaction, variants, description, rerank), the case names a built-in deterministic rule, since hooks are code |
| `expected.batch.json` | The batch, `{ items, excluded }`, valid against `schema/producer_batch.schema.json` |
| `expected.report.json` | What the adapter reported beside the batch: suppressed content, and for a `tools/list` case the capability policy's admitted ids, declined proposals and grant |

Comparison is on canonical bytes (RFC 8785), so formatting never matters. `check.py` validates every `expected.batch.json` against the schema and keeps the digests, as it does for assembler cases.

### Report and listing

The report has the shape of `schema/conformance_report.schema.json`: `implementation`, `contract` (this repository and the commit the cases came from) and `cases[]` with `id`, `rules` and `passed`, `failed` or `skipped`. Two additions let `import_report.py` take it:

- `case_digests_now` and `case_digests_at` read `conformance/producer/cases` as a third kind, so `cases_at_run` records a producer case's digest the way it records an assembler case's.
- The listing carries what the implementation is: a `kind` of `assembler` or `producer` in `implementations/<id>.json`, or a `producers/` section in `implementations/index.json`, so the website lists adapters apart from assemblers.

### The first corpus

`contextwindowarchitecture/mcp-producer-go` holds 31 cases in this layout under `conformance/cases/`, recorded from the reference MCP `everything` server 2.4.1 and from an in-process go-sdk server for the shapes it does not produce, and a Go runner that writes the report. Its `docs/fixtures.md` defines the files and the built-in rules a case may name. The cases are written to be moved here unchanged. They are grouped by what they exercise:

| Group | Cases |
| :-- | :-- |
| Tool call bodies | `call-structured-content` (the guide's worked example), `call-structured-list-items`, `call-text-blocks`, `call-is-error`, `call-is-error-structured`, `call-jsonrpc-error` |
| Content blocks | `call-embedded-resource`, `call-resource-link-unread`, `call-audience-user`, `call-image-suppressed`, `call-image-described` |
| Source and supersession | `call-key-by-call`, `call-paged-list`, `source-cluster-prefix` |
| Host rules and budgets | `call-redacted`, `call-variants-head`, `call-token-budget` |
| Resource reads | `read-ttl-expires`, `read-ttl-zero`, `read-cache-scope-public`, `read-cache-scope-private`, `read-last-modified`, `read-blob-suppressed`, `read-knowledge-relevance`, `read-knowledge-no-rerank`, `read-multi-contents` |
| Prompts | `prompt-embedded-resource` |
| Proposals and context | `tool-proposal-canonical`, `tool-proposal-hash-changed`, `verified-unmarked`, `scope-copied` |

### What must be settled first

The guide's open questions 1 to 6 each change what a case expects, and the related issues name the default each case records today. When the cases are lifted, each whose expectation rests on an unsettled question gets the question's number in its `description`, and is regenerated when the question is settled. Two more observations from recording the corpus, for the guide rather than the schema:

- `expires` on a cached read: the guide asks that a stale read be excluded with `expired` where it shows. An MCP client SDK that caches `resources/read` by `ttlMs` serves the repeat from its cache, so the adapter never sees the second read; the adapter has to keep the first read's items itself to be able to report them. Worth a sentence in Resources.
- `injection_risk` left off under `verified: true`: an assembler fills the slot default, `untrusted_content`, for an absent field, so leaving it off changes nothing in admission; only an explicit `none` would, and the guide does not say whether a verified server's items may carry it.

## Why

Two adapters that read `guides/mcp.md` today can emit different batches for the same response and both claim to conform. The assembler cases made the four assemblers agree byte for byte; producer cases do the same for adapters, and they are the only way to check an adapter in a second language against the first.
