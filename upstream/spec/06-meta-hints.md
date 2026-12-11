# guides/mcp.md: hints from servers in _meta

Label: `spec`. Open question 6 in `guides/mcp.md`. Filed 2026-12-11 as https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/24.

## What should change

`guides/mcp.md`, open question 6: a server could put a stable source, a version or precomputed variants in `_meta` under a vendor prefix such as `io.contextwindowarchitecture/`; no such keys are defined.

Proposal: close the question for now with one sentence in the guide: an adapter ignores `_meta` for mapping, so a server cannot influence an item's source, version or variants by naming them. Reopen it when a server exists that wants to send them, with the verified-server condition the question already states.

## Why

An undefined extension point is read differently by each adapter. Saying that nothing in `_meta` maps makes every adapter's output depend only on the result's content, which is what the producer fixtures (issue on `conformance/producer/`) need, and it costs nothing to add keys later.

## What mcp-producer-go does today

`docs/decisions.md`, section 1, row 6. `_meta` is decoded and ignored, including `io.modelcontextprotocol/serverInfo`, which the recorder keeps only to say where a fixture came from. No fixture depends on `_meta`.
