# yarilo-patches branch

This file lives **only on the `yarilo-patches` branch** of the
[0kaba0hub/go-imap](https://github.com/0kaba0hub/go-imap) fork. The `v2`
branch mirrors [emersion/go-imap](https://github.com/emersion/go-imap)
verbatim and must never carry downstream changes.

## Why this fork exists

[yarilo](https://github.com/0kaba0hub/yarilo) needs upstream features
that are not yet merged. Each unmerged feature is tracked as a
cherry-pick on top of `v2`. When upstream merges a PR, the
corresponding cherry-pick is dropped.

| Tracked PR | Feature | RFCs | Status |
|:---|:---|:---|:---|
| [emersion/go-imap#756](https://github.com/emersion/go-imap/pull/756) — parisxmas | Server-side CONDSTORE + QRESYNC | [RFC 7162](https://www.rfc-editor.org/rfc/rfc7162.html) | open, mergeable, production-tested in [OxiMail](https://github.com/parisxmas/OxiMail) |
| [emersion/go-imap#717](https://github.com/emersion/go-imap/pull/717) — migadu | Server-side METADATA | [RFC 5464](https://www.rfc-editor.org/rfc/rfc5464.html) | **closed unmerged 2026-08-15 — adopted, see below** |
| [emersion/go-imap#730](https://github.com/emersion/go-imap/pull/730) — migadu | Server-side ACL | [RFC 4314](https://www.rfc-editor.org/rfc/rfc4314.html) | **closed unmerged 2026-08-15 — adopted, see below** |
| [emersion/go-imap#765](https://github.com/emersion/go-imap/pull/765) — 0kaba0hub | BAD, not NO [SERVERBUG], for a parse failure | [RFC 9051 §7.1.3](https://www.rfc-editor.org/rfc/rfc9051.html#section-7.1.3) | **merged 2026-09-18 as `4441c8bb`; the three downstream commits were dropped at that rebase** |

### Adopted patches

Both migadu PRs were closed by their own author on 2026-08-15, two seconds
apart, with no closing comment and no maintainer review attached. Upstream did
not reject the approach; the contributor withdrew the work.

They are therefore **permanent yarilo patches** rather than cherry-picks
waiting to be dropped, on the same footing as the XCLIENT patch in the go-smtp
fork. Nothing else changes: they keep being rebased onto `v2` nightly, and they
have been applying cleanly.

Two consequences worth stating, because they are the price of adopting:

- an upstream refactor of the command-dispatch area is ours to re-land, and a
  rebase conflict blocks the nightly sync until someone resolves it;
- if the author withdrew for lack of time rather than a design objection, our
  version is a candidate to re-propose upstream, which would end the
  maintenance instead of accepting it. That is a conversation, not a task.

Decided in [yarilomail/yarilo#1329](https://github.com/yarilomail/yarilo/issues/1329).

Considered but not picked:
[emersion/go-imap#690](https://github.com/emersion/go-imap/pull/690) —
dejanstrbac CONDSTORE — older, conflicting, superseded by #756.

## Branch layout

| Branch | Purpose | Contains |
|:---|:---|:---|
| `v2` | Upstream mirror | Exactly `emersion/go-imap` `v2`. No downstream commits. |
| `yarilo-patches` | Library yarilo pins | `v2` + cherry-picks listed above. This file. |

`yarilo-patches` is the default branch on GitHub so visitors land on
this README. yarilo's `go.mod` uses a `replace` directive pointing at
the `yarilo-patches` branch.

## Tracking upstream

Automated by [`.github/workflows/sync-upstream.yml`](.github/workflows/sync-upstream.yml):

- Runs daily at 06:00 UTC (and on `workflow_dispatch`).
- Fast-forwards `v2` to `emersion/go-imap@v2`.
- Rebases `yarilo-patches` onto the new `v2` and force-pushes with lease.
- On rebase conflict: opens an issue labelled `upstream-conflict` so we
  notice instead of silently drifting.
- Polls every tracked upstream PR each run — when one lands (or is
  closed without merge), opens an issue labelled `upstream-pr-<number>`
  with the next-step checklist.

When the nightly rebase stops on a conflict, `yarilo-patches` stays where it
was: only the sync deploy key can force-push it. Resolve the rebase on a branch
and let [`.github/workflows/accept-rebase.yml`](.github/workflows/accept-rebase.yml)
push it:

```sh
git fetch origin
git checkout -b rebase/yarilo-patches origin/yarilo-patches
git rebase origin/v2   # resolve conflicts, keep every commit subject
git push origin rebase/yarilo-patches
gh workflow run accept-rebase.yml --ref yarilo-patches -f branch=rebase/yarilo-patches
```

The workflow pushes the branch only if it sits on the `v2` tip, carries no
merge commits, its commit subjects in order equal the non-merge subjects of
the current `yarilo-patches`, and `go build` and `go test` pass. The job
summary shows `git range-diff` of the old and new patch set.

A resolution that changes the set itself (a patch dropped because upstream
merged it, split or renamed) is declared first, by a PR to `yarilo-patches`
that adds `.github/rebase-patch-set`: the first line is `v2 <full v2 sha>`,
then one commit subject per line, in order, including the subject of that
declaring commit. The workflow uses the list only while `v2` is at that sha.

When a tracked PR lands upstream:

1. Drop its cherry-pick(s) from `yarilo-patches`. If no other patches
   remain on the branch, retire the branch entirely.
2. Update yarilo's `go.mod` to bump `github.com/emersion/go-imap/v2` to
   the version containing the merged PR. If no other patches remain,
   also drop the `replace` directive.
3. Keep the fork itself; the next time we need a patch the workflow
   repeats.

## Pinned commits (current)

| Source | Cherry-picked commits | Topic |
|:---|:---|:---|
| `parisxmas/go-imap` PR #756 | `4b395c2` | CONDSTORE + QRESYNC server support |
| `migadu/go-imap` PR #717 | `3dbbdb9`, `bfa51c1`, `881dd3c`, `6fe3521` | METADATA RFC 5464 server support + fixes |
| `migadu/go-imap` PR #730 | `5eb99da`, `284f43f`, `76f65c7` | ACL RFC 4314 server support + tests + obsolete-right back-compat |
| yarilo original | (this branch HEAD) | Suppress expunge only during SELECT/EXAMINE (client has no seq→UID map yet); deliver expunges before tagged OK for all other commands (fix #314) |
| yarilo original | (this branch HEAD) | `FetchResponseWriter.WriteEnvelopeRaw`: answer FETCH ENVELOPE with text the backend already holds. Permanent, with no upstream PR to track — the need is a backend that stores the reference's own envelope text, which upstream has no reason to carry, so it is absent from the tracking matrix above on purpose ([yarilomail/yarilo#1714](https://github.com/yarilomail/yarilo/issues/1714)) |
| yarilo original | (this branch HEAD) | `BINARY[<part>]<origin>`: the server writer prints the origin of a partial BINARY fetch and the client reads it back (RFC 3516 §4.3). Candidate for upstream ([yarilomail/yarilo#2043](https://github.com/yarilomail/yarilo/issues/2043)) |
| yarilo original | (this branch HEAD) | `UpdateWriter.WriteMessageFlagsModSeq`: an unsolicited flag change carries the message's MODSEQ, required once CONDSTORE is enabled (RFC 7162 §3.2.4). `WriteMessageFlags` keeps its signature. Candidate for upstream ([yarilomail/yarilo#2046](https://github.com/yarilomail/yarilo/issues/2046)) |
| yarilo original | (this branch HEAD) | CONDSTORE enabled implicitly by a CONDSTORE enabling command — `SELECT`/`EXAMINE (CONDSTORE)`, `STATUS (HIGHESTMODSEQ)`, `FETCH` with `MODSEQ` or `CHANGEDSINCE`, `STORE (UNCHANGEDSINCE)`, `SEARCH MODSEQ` — not only by `ENABLE` (RFC 7162 §3.1). Candidate for upstream ([yarilomail/yarilo#2046](https://github.com/yarilomail/yarilo/issues/2046)) |
| yarilo original | (this branch HEAD) | `UpdateWriter.WriteStatusResp`: an untagged status response while polling, so a failed mailbox sync is reported and the command it follows still completes, instead of the Poll error closing the connection. Candidate for upstream ([yarilomail/yarilo#2058](https://github.com/yarilomail/yarilo/pull/2058)) |
| yarilo original | (this branch HEAD) | `Conn.AfterResponse`: a command handler sets a function that runs once the command's tagged response is written, so a server can answer a command before acting on it, such as closing the connection after DELETE of the selected mailbox. Candidate for upstream ([yarilomail/yarilo#2084](https://github.com/yarilomail/yarilo/issues/2084)) |
| yarilo original | (this branch HEAD) | `ParamOrder` on `BodyStructureSinglePart`, `BodyStructureMultiPartExt` and `BodyStructureDisposition`: `ExtractBodyStructure` records the parameter names in message order and spelling, RFC 2231 continuations after the plain ones, and the server writer follows it instead of sorting. Parameters are a map, so the order was gone before any writer saw them. Candidate for upstream ([yarilomail/yarilo#2146](https://github.com/yarilomail/yarilo/issues/2146)) |
| yarilo original | `3a4a367`, `58f840c`, (this branch HEAD) | Server-side `THREAD` and `SORT` (RFC 5256): `SessionThread` and `SessionSort`, the backend computing the tree and the order. `CAPABILITY` names `SORT` and `THREAD=<algorithm>` after login when the session implements them and the server's caps carry them; until this branch HEAD it answered both commands without offering them, so clients never sent them |
| yarilo original | (this branch HEAD) | METADATA scope roots: `/private` and `/shared` are valid GETMETADATA entries, so a client can read a whole scope with DEPTH (RFC 5464 §4.2); SETMETADATA on a scope root, with or without the trailing slash, is BAD, since a scope holds no value of its own. Fixes the adopted #717 code ([yarilomail/yarilo#2489](https://github.com/yarilomail/yarilo/issues/2489)) |
| yarilo original | (this branch HEAD) | `COMPRESS` (RFC 4978) for a proxy that compresses the client's connection: `SessionCompress` takes the command once the server has checked it (authenticated, DEFLATE only, `BAD` when the client sent data before the reply) and answers the tag itself; the server keeps no compression state, so a second COMPRESS is handed over too and the proxy refuses it with `NO [COMPRESSIONACTIVE]`. `Conn.OnTaggedResponse` runs after every tagged response, called from the one place in `readCommand` every tagged response passes, where the proxy resets the compression dictionary. `COMPRESS=DEFLATE` is offered after login when the server caps carry it and the session can compress. Permanent: the server itself never compresses ([yarilomail/yarilo#2883](https://github.com/yarilomail/yarilo/issues/2883)) |
| yarilo original | (this branch HEAD) | `PREVIEW` (RFC 8970): the `PREVIEW` and `PREVIEW (LAZY)` FETCH items parsed into `FetchOptions.Preview`, answered with `FetchResponseWriter.WritePreview` (NIL for a lazy miss, a literal when the text is not ASCII), and `PREVIEW` offered after login when the server caps carry it. A lone `PREVIEW` followed by RFC 7162 modifiers keeps them as FETCH modifiers: the list is PREVIEW's only when it starts with `LAZY`. Candidate for upstream ([yarilomail/yarilo#2898](https://github.com/yarilomail/yarilo/pull/2898), the first PR of the PREVIEW series) |
| yarilo original | (this branch HEAD) | METADATA per client: `SessionMetadataAvailable` lets a session say METADATA is off for its client, and `CAPABILITY` then leaves `METADATA` out though the server caps carry it. GETMETADATA and SETMETADATA still reach the session, which decides what they may read and write. A session without the method keeps METADATA listed, as before |
| yarilo original | (this branch HEAD) | Session resume across servers: `Conn.OnTaggedResponse` passes the tag of the response, so a proxy that resumes a session on another server takes that command off its list of commands in flight; `GreetingData.Resume` starts a PREAUTH connection with the extensions the client enabled and, when the session has a mailbox open, in the selected state, so the client sees no SELECT or ENABLE. Permanent, as the COMPRESS patch ([yarilomail/docs-internal#635](https://github.com/yarilomail/docs-internal/issues/635)) |
| yarilo original | (this branch HEAD) | IDLE ends before the next command: `handleIdle` waits for the session's `Idle` on every way out, the client going away and a line other than `DONE` included. Before, only `DONE` waited, and the command loop polled the session while its `Idle` still ran, so the two wrote the same session state at once. Candidate for upstream ([yarilomail/yarilo#3046](https://github.com/yarilomail/yarilo/issues/3046)) |

## yarilo's go.mod replace

```
replace github.com/emersion/go-imap/v2 => github.com/0kaba0hub/go-imap/v2 <yarilo-patches-commit>
```

The commit hash is updated by `go mod tidy` whenever this branch is
re-pushed (typical workflow: rebase `yarilo-patches` onto a fresher
`v2`, push, then in yarilo run `go get -u github.com/emersion/go-imap/v2@<new-hash>`).
