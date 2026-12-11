# guides/mcp.md: the body of an isError result that also carries structuredContent

Label: `spec`. Not among the guide's open questions; found while mapping `openshift-mcp-server`. Filed 2026-12-11 as https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/25.

## What should change

`guides/mcp.md`, Tool results, row `body`: "`structuredContent`, serialized canonically, when present; otherwise the call's `text` blocks in order, joined by a blank line." And under the rest of the result: "`isError: true` is still an observation: the tool ran and failed, and MCP asks clients to show such errors to the model so it can correct itself."

Proposal: when `isError` is true and the result carries both, the body is the `text` blocks, a blank line, then the canonical `structuredContent`, with `lineage: extracted`. The row's rule stays for results that are not errors.

## Why

`openshift-mcp-server` (downstream of `containers/kubernetes-mcp-server`) returns a Kubernetes `Status` error as `isError: true`, `content[0]` the error text and `structuredContent: { "code": 404, "reason": "NotFound" }`. Under the row as written the body is `{"code":404,"reason":"NotFound"}` and the text that says which object was not found is dropped, which is the part the model needs to correct itself. The rationale for the row, that servers repeat `structuredContent` as text so taking both sends it twice, does not hold here: the text and the structured part carry different information.

## What mcp-producer-go does today

`docs/decisions.md`, section 1, row 8, and section 2, row `body`. Fixture: `conformance/cases/call-is-error-structured`, recorded from the test server's imitation of the reference server's error until a recording from the server itself replaces it; `call-is-error` covers the text-only error.
