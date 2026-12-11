# guides/mcp.md: prompts, and the embedded resources inside them

Label: `spec`. Open question 4 in `guides/mcp.md`. Filed 2026-12-11 as https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/22.

## What should change

`guides/mcp.md`, Prompts: "None of this is the adapter's to send." The section places the user-role messages with the interaction producer and assistant-role messages in `interaction.history`, and says an embedded resource in a prompt message is the server's content that the adapter emits as evidence. Open question 4 says no producer kind fits text the server wrote and the user chose.

Two things would settle it:

1. Keep the messages out of the adapter, as the section says, and state the id and eligibility an adapter gives an embedded resource it lifts out of a prompt message, so two adapters agree: for example the application's prompt id, the message index and the block index.
2. Decide whether a producer kind for text the user chose but did not write is wanted. If not, say that the interaction producer carries prompt text as pasted material under `user` authority, with the server's text delimited, and close the question.

## Why

The one piece of a prompt result the adapter does own, an embedded resource, has no stated id or eligibility, so the batch for the same `prompts/get` differs between adapters. The rest is a design choice the specification should make once rather than each application.

## What mcp-producer-go does today

`docs/decisions.md`, section 1, row 4. The mapper never emits prompt messages. `Mapper.ResourceItems(prompt)` emits each embedded resource in a `prompts/get` result as an `evidence.tool_results` item with id `<prompt id>#<message index>.<block index>` and eligibility `"<producer id> prompt <name> embedded resource <uri>"`, mapped as a resource read. Fixture: `conformance/cases/prompt-embedded-resource`.
