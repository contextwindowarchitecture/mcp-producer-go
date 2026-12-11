# Slides

Seven SVG slides that present mcp-producer-go, for a reader who has `docs/how-it-works.md` beside them or has not opened it yet. Each file stands alone: one `viewBox`, no external font, script or image, light and dark colours in the file. Each is drawn by hand to `docs/SVG-STYLE.md` from the block of `slides.mmd` that carries its file name.

| Order | File | Shows |
| :-- | :-- | :-- |
| 1 | `01-problem.svg` | What the MCP wire carries, and the fields a CWA item carries before the assembler admits it |
| 2 | `02-where.svg` | The producers, the application's freeze, the assembler, the payload and the trace, with this library as the producer of kind `mcp` |
| 3 | `03-item.svg` | What the mapper writes into each field of an item, and which blocks yield no item |
| 4 | `04-batch.svg` | What the binding returns at the freeze: the batch, the report and the proposals |
| 5 | `05-loop.svg` | One model call of the example agent, from the proposals to the next `tools/call` |
| 6 | `06-run.svg` | The second live run of 2026-12-11: four calls, their tokens and the prompt cache |
| 7 | `07-status.svg` | What exists, what is filed upstream, and what waits |

Two slides are added when a run on OpenShift AI lands: the Open Data Hub path and that run.

Check the slides:

```bash
node svg/tools/svgcheck.cjs svg/slides/*.svg
```

The checker is the one `docs/SVG-STYLE.md` names, with `sno.svg` beside it as the template. The figures on slide 6 come from `examples/agent/runs/2026-12-11/anthropic-2`, the tables in `docs/hosting.md` and the worked example in `docs/how-it-works.md`.
