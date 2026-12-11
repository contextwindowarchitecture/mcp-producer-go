# guides/mcp.md: a call key for tool calls with side effects

Label: `spec`. Open question 1 in `guides/mcp.md`. Filed 2026-12-11 as https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/19.

## What should change

`guides/mcp.md`, Tool results, row `source`: "The thing observed, so repeated reads of it share a source and `supersede: source` keeps the newest (R-25). Use a domain name where the adapter knows one; otherwise the tool name and its arguments serialized canonically." R-25 then supersedes an earlier observation by a later one with the same source.

The guide should say what the source of a call with side effects is. Two choices fit the current schema:

1. The adapter appends the application's call id to the source of a call that is not read-only, so each call is its own source and nothing supersedes it.
2. The guide keeps `source` for the thing observed and the specification adds the producer call key that its Future work section already describes, so supersession can tell a repeated read from a repeated action without changing `source`.

Either way the guide should state which signal decides "has side effects": the tool's `readOnlyHint`, and only from a server the route lists with `verified: true`, since annotations are the server's claim; otherwise the application's own knowledge of the tool.

## Why

`add_to_basket` called twice with the same arguments is two events. Under the row as written, both calls have the same source, and `supersede: source` drops the first, so the trace shows one addition where two happened. A reader of the trace cannot recover the second event.

## What mcp-producer-go does today

`docs/decisions.md`, section 1, row 1. The source is the host's domain source when its `Hooks.Source` returns one (`k8s:<cluster>/<apiVersion>/<kind>/<namespace>/<name>` for a Kubernetes object), else `mcp:<tool>?<sha256 of the canonical arguments>`. `Options.KeyByCall` appends `#<call id>` to every default source; `Options.KeyByCallFromAnnotations` appends it when `readOnlyHint` is absent or false, and applies only when the route lists the server as verified. Fixtures: `conformance/cases/call-key-by-call`, `source-cluster-prefix`, `call-paged-list` (two pages of one list are two sources because their arguments differ).
