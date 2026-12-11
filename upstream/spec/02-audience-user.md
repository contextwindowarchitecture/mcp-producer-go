# guides/mcp.md: content marked audience ["user"] has no exclusion code

Label: `spec`. Open question 2 in `guides/mcp.md`. Filed 2026-12-11 as https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/20.

## What should change

`guides/mcp.md`, Resources: "Content marked `["user"]` alone is meant for display, not for the model: the adapter hands it to the interface and emits no item." R-9 asks a producer to report each entry it suppresses, and `contract/reasons.json` has no code for content addressed to the user; `not_eligible` is reserved for age (R-3).

One of:

1. State in the guide and in `guides/producers.md` that content a producer never considers a candidate, because it was not addressed to the model, is outside R-9's reporting duty: no `excluded` row, no code.
2. Add an exclusion code, stage `producer`, for content not addressed to the model, so the choice is visible in the trace.

## Why

A producer that follows R-9 to the letter has no code to report with, and one that reports nothing cannot show in the trace that a block the server sent never reached the model. Two adapters reading the guide differently would produce different `excluded` lists for the same response, which the producer fixtures (issue on `conformance/producer/`) would then not be able to fix.

## What mcp-producer-go does today

`docs/decisions.md`, section 1, row 2. Such content is never a candidate and never an `excluded` row. The library returns a `Report` beside the batch whose `Suppressed[]` entries name the call, the block index and `why: audience_user`, so a host can log it; the report is not part of the batch. Fixture: `conformance/cases/call-audience-user`.
