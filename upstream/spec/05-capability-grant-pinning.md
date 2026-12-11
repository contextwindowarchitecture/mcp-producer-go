# Pinning the capability grant to the reviewed definition

Label: `spec`. Open question 5 in `guides/mcp.md`. Filed 2026-12-11 as https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/23.

## What should change

`guides/mcp.md`, Tool definitions, and R-15: the capability policy emits one `governance.capabilities` item per admitted tool and the snapshot's `capabilities.allowed_ids` names them. Open question 5: naming the `source_version` too would let an assembler exclude a tool whose definition changed after review, instead of leaving it to the capability policy.

Proposal: leave the check with the capability policy, and state in the guide what the policy pins and how it shows: the policy stores the hash of the canonical definition it reviewed per tool id, declines a proposal whose hash differs, and writes `source_version` as `<allow-list version>+sha256:<hash>`, as the guide's worked example already does. The assembler then needs no new field; a reviewer reads the pinned hash in the trace's `included[]` row.

## Why

A tool whose `description` or `inputSchema` changed under its name is the case the allow-list exists for. Today the guide shows the `source_version` form in its example and nowhere states that the policy must compare hashes, so a policy that admits by name alone still conforms. A sentence in the guide fixes that without a schema change; adding the hash to the snapshot grant would duplicate what `source_version` already carries.

## What mcp-producer-go does today

`docs/decisions.md`, section 1, row 5, and section 3. `capability.Propose` builds the canonical definition from `name`, `description` and `inputSchema` (`outputSchema` on request) and its SHA-256. The stub policy `capability/allowlist` keeps the reviewed hash per tool id in its file, pins the first hash it sees for an entry without one, declines a changed definition with `hash_changed`, and lists only admitted ids in the grant. Fixtures: `conformance/cases/tool-proposal-canonical`, `tool-proposal-hash-changed`.
