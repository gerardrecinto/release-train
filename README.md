# release-train

**Live site: [https://gerardrecinto.github.io/release-train/](https://gerardrecinto.github.io/release-train/)**

Decide whether a release candidate can be promoted, in what order late fixes go into the release branch, and what the release notes say. One Go binary, standard library only.

```
go run ./cmd/release-train gate examples/release.json --now 2026-12-08T10:00:00Z
go run ./cmd/release-train cherrypicks examples/release.json --now 2026-12-24T10:00:00Z
go run ./cmd/release-train notes examples/release.json
```

```
HOLD   Retail Apps 4.12
  - Release manager approval missing
  - 1 open release blockers
```

`gate` exits 1 on HOLD, so a pipeline can stop on it.

## What it checks

| Check | Rule |
|---|---|
| Build matches the branch | The build is of the current head of the release branch. A newer commit means rebuild |
| Tests, signing | Tests passed and the build is signed |
| Security | No critical findings open |
| Approvals | QA, Security and Release manager all signed off |
| Blockers | None open |
| Change freeze | Start inclusive, end exclusive. An emergency release passes the freeze and nothing else |

Every failing check is listed in one run. Cherry-picks are applied dependencies first, and the most severe first among those that are ready. During a freeze only P0 and P1 go in and the rest are held. A cycle, a missing dependency, or a dependency held by the freeze is an error that names the items.

## Decisions

- **List every reason, not the first.** One run gives the whole to-do list. It costs a longer output when many things are wrong.
- **Stale build is a hold, not a warning.** Approving a build that is not the branch head approves something that will not ship. The cost is a rebuild after a late commit.
- **Emergency overrides only the freeze.** Signing, tests and security still apply, because a rushed release is when they matter most.
- **Cherry-pick order is severity among ready items, not global severity.** A P1 that needs a P3 waits for it, because applying it first would not build.
- **Notes group by the first word of the subject.** It needs no commit convention, but only Add, Fix and Remove are recognised. Everything else lands under Changes.

## Verified

`go test -race ./...`: every gate reason, freeze boundaries, emergency rules, bad dates, dependency order, freeze holds, cycles, and notes grouping. CI runs them.

Not verified: it has not been wired into a real pipeline, and the example release is invented.

Contributing: see [CONTRIBUTING.md](CONTRIBUTING.md). Good first issues are labelled.

MIT licensed.
