# Slides

Ten SVG slides that present mcp-producer-go, for a reader who has `docs/how-it-works.md` beside them or has not opened it yet. Each file stands alone: one `viewBox`, no external font, script or image, light and dark colours in the file. Each is drawn by hand to `docs/SVG-STYLE.md` from the block of `slides.mmd` that carries its file name.

| Order | File | Shows |
| :-- | :-- | :-- |
| 1 | `01-problem.svg` | What the MCP wire carries, and the fields a CWA item carries before the assembler admits it |
| 2 | `02-where.svg` | The producers, the application's freeze, the assembler, the payload and the trace, with this library as the producer of kind `mcp` |
| 3 | `03-item.svg` | What the mapper writes into each field of an item, and which blocks yield no item |
| 4 | `04-batch.svg` | What the binding returns at the freeze: the batch, the report and the proposals |
| 5 | `05-loop.svg` | One model call of the example agent, from the proposals to the next `tools/call` |
| 6 | `06-run.svg` | The second live run of 2026-12-11: four calls, their tokens and the prompt cache |
| 7 | `07-status.svg` | What exists, what is filed upstream, and what waits |
| 8 | `08-odh-path.svg` | The Open Data Hub path: the `MCPServer` object, the operator, discovery, the host and the server, with the caller's token on every call |
| 9 | `09-cluster-run.svg` | The three runs of 2026-12-12 against an OpenShift AI 3.5.6 cluster: the Messages API model and `qwen3-8b` served on the cluster through a port-forward, and `qwen3-8b` again from a pod |
| 10 | `10-pod-path.svg` | The agent as a pod in the server's namespace: the build, the service account and its Role, the entrypoint's three steps, the operator's policy, and how the recording comes out |

Check the slides:

```bash
node svg/tools/svgcheck.cjs svg/slides/*.svg
```

The checker is `svg/tools/svgcheck.cjs`, which `docs/SVG-STYLE.md` describes, with `svg/sno.svg` as the template; `npm install --prefix svg/tools` once before the first run. The figures on slide 6 come from `examples/agent/runs/2026-12-11/anthropic-2`, those on slide 9 from the three runs under `examples/agent/runs/2026-12-12/`, as tabled in `docs/hosting.md`; slide 8 follows `docs/odh.md` and slide 10 `deploy/odh/agent.yaml` and `deploy/odh/cwa-run`.
