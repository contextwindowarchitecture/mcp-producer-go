# Upstream

Drafts of what this repository proposes to the projects it depends on. Each file is the text of one issue, discussion or design note, written to be filed as it stands. Nothing here has been filed; the table records when that changes.

| File | Target | Status |
| :-- | :-- | :-- |
| `spec/01-source-or-call-key.md` | `contextwindowarchitecture/contextwindowarchitecture`, issue, label `spec` | filed 2026-12-11 as [issue 19](https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/19) |
| `spec/02-audience-user.md` | same | filed 2026-12-11 as [issue 20](https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/20) |
| `spec/03-images-audio-blobs.md` | same | filed 2026-12-11 as [issue 21](https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/21) |
| `spec/04-prompts.md` | same | filed 2026-12-11 as [issue 22](https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/22) |
| `spec/05-capability-grant-pinning.md` | same | filed 2026-12-11 as [issue 23](https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/23) |
| `spec/06-meta-hints.md` | same | filed 2026-12-11 as [issue 24](https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/24) |
| `spec/07-producer-conformance-cases.md` | same, label `conformance`; proposes `conformance/producer/` and the report import path | filed 2026-12-11 as [issue 18](https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/18) |
| `spec/08-is-error-structured-content.md` | same | filed 2026-12-11 as [issue 25](https://github.com/contextwindowarchitecture/contextwindowarchitecture/issues/25) |
| `operator/opt-in-label.md` | `kubernetes-sigs/mcp-lifecycle-operator`, discussion or issue | drafted |
| `discussion.md` | `contextwindowarchitecture/contextwindowarchitecture`, Discussions, category Ideas | filed 2026-12-11 as [discussion 17](https://github.com/contextwindowarchitecture/contextwindowarchitecture/discussions/17); awaiting a reply |
| `listing.md` | `contextwindowarchitecture/contextwindowarchitecture`, pull request under `implementations/` | blocked on issue 18 |

Files `spec/01` to `spec/08` are one per row of `docs/decisions.md`, section 1: the guide's seven open questions and the one this repository found. Each states what the guide or the specification says, what goes wrong, what this repository does in the meantime and which fixture shows it, in the shape of the repository's `spec-change` issue template.

## Filing order

1. Done 2026-12-11: the organization repository `contextwindowarchitecture/mcp-producer-go` holds this history and its CI passed on the first push, so the links in the drafts resolve.
2. Done 2026-12-11: `discussion.md` is discussion 17 in the specification repository, naming the issues to come, as its `CONTRIBUTING.md` asks before a change to what a requirement means.
3. Done 2026-12-11: the eight issues are 18 to 25, `spec/07` first as issue 18. The labels `spec` and `conformance`, which the issue templates name, did not exist and were created.
4. The operator note, which depends on nothing here.
5. The listing pull request, once `spec/07` is accepted and `import_report.py` takes a producer report.

Each draft is updated here when it is filed, with the issue number, and when the project answers.
