# Discussions post: an MCP producer, and eight questions from building it

Category: Ideas. Filed 2026-12-11 as https://github.com/contextwindowarchitecture/contextwindowarchitecture/discussions/17, before the issues, as `CONTRIBUTING.md` asks.

---

**Title:** An MCP producer in Go, and the open questions in guides/mcp.md

[contextwindowarchitecture/mcp-producer-go](https://github.com/contextwindowarchitecture/mcp-producer-go) is a Go library that maps what an MCP client receives, tool results, resource reads, prompt resources and tool definitions, to producer batches as `guides/mcp.md` describes, with a binding for the official Go SDK, a stub capability policy, and 31 recorded fixtures under `conformance/cases/` in a layout meant to be lifted into this repository. Its `docs/decisions.md` records the choice it made for each of the guide's seven open questions and for one more it found: an `isError` result that carries both text and `structuredContent`.

Each choice is interim, and I would like the guide to rule on them. I intend to open one issue per question with the `spec-change` template, each stating what the guide says, what goes wrong, what the library does meanwhile and which fixture shows it, plus one issue proposing `conformance/producer/` with the fixtures and a producer entry in `implementations/`. The drafts are readable now under [`upstream/`](https://github.com/contextwindowarchitecture/mcp-producer-go/tree/main/upstream) in that repository.

Two questions before filing:

1. Is one issue per question the right grain, or would you rather have one issue for the guide and one for the fixtures?
2. Does the project want producer cases at all under `conformance/`, given that the assembler scope in `contract/assembler-scope.json` leaves producer behaviour to producers? If not, the fixtures stay in the producer repositories and the listing proposal is withdrawn.
