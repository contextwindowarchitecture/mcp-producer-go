# guides/mcp.md: images, audio and blobs

Label: `spec`. Open question 3 in `guides/mcp.md`. Filed 2026-12-11 as https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/21.

## What should change

`guides/mcp.md`, Tool results: "Images and audio have no text, and an item's body is text." Open question 3 names two ways out, a description or extraction made before the freeze with `lineage: "extracted"` or `"generated"`, or sending the binary outside CWA, and says neither is a mapping.

The guide should adopt the first as the mapping until the item schema has a typed body or an attachment reference: a block without text becomes text only through a description the application produced before the freeze, carried with the lineage that says how it was produced, and a block the application did not describe is not a candidate. The same rule covers a `resources/read` entry with `blob` and no `text`.

## Why

Adapters exist now and need one answer. Without it, one adapter drops the block and another sends a caption of unknown provenance under `lineage: verbatim`, and the trace cannot tell them apart. Naming the lineage makes the description's origin part of the record, which is what R-18 asks of anything added before the freeze.

## What mcp-producer-go does today

`docs/decisions.md`, section 1, row 3. An image, audio or blob block is reported as suppressed with `why: non_text` and emits nothing, unless the host's `Hooks.Describer` (or `Hooks.DescribeResource` for a read) returns text, which is emitted in the block's place with the lineage the hook returns, `extracted` or `generated`. Fixtures: `conformance/cases/call-image-suppressed`, `call-image-described`, `read-blob-suppressed`. The test server's `audio` tool is covered by the go-sdk binding's tests.
