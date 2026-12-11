# Listing under implementations/

Blocked on `spec/07-producer-conformance-cases.md`: the specification repository lists implementations whose report ran its own cases, and `import_report.py` reads `conformance/cases` and `conformance/rejections` only.

When `conformance/producer/` exists and the importer takes a producer report:

1. Lift `conformance/cases/*` from this repository into `conformance/producer/cases/` unchanged, in one pull request with `docs/fixtures.md` as `conformance/producer/README.md`, and let `check.py` validate every `expected.batch.json` against `schema/producer_batch.schema.json`.
2. Point this repository's runner at the lifted cases, so `conformance-report.json` names the specification repository's commit as its `contract` and its case ids match.
3. In a clean checkout of the specification repository: `python3 conformance/import_report.py <this checkout> mcp-producer-go --label Go`, with whatever marks the entry as a producer, and open a pull request with the files it writes under `implementations/`. The README's status line here changes from "candidate reference implementation" to the listing once it is merged.

Until then `conformance-report.json` in this repository is the report, and `README.md` says "candidate reference implementation".
