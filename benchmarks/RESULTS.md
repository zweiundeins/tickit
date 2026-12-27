# Benchmark results

Numbers measured on this project. Each one carries its date, the machine, the settings and the exact command that produced it, so a later run can be compared with it. Measure again before quoting a number for another machine.

## Machine

Date, CPU and cores, memory, disk and filesystem, OS, Go version, modernc.org/sqlite version.

## Writer

Commands per second and commands per transaction with 1, 50 and 200 producers, with `synchronous` FULL and NORMAL.

## Render loop

Tick duration (p50, p95, p99, max), renders per tick, overruns.

## Streams

Bytes per frame on the wire, heap per open stream, CPU per frame.

## End to end

Time from an action to its frame in the browser, with the number of tabs open.

## Capacity: the load of NFR-38 (NFR-35 to NFR-43)

20 October 2026, commit `ff4d49a` (`rw/load`, with `rewrite` merged). Intel Core i5-13500 (14 cores, 20 threads; `lscpu`: 6 P-cores with two threads each as CPUs 0 to 11, 8 E-cores as 12 to 19, up to 4.8 GHz), 62 GB, Linux 6.18.38 (Unraid) in a container, the databases in `/tmp` on btrfs on an SSD, Go 1.27.2, modernc.org/sqlite v1.60.1, lith v0.3.0. Other agents' jobs ran on the machine; the load average was 2 to 4 during the run recorded here (it was 19 during an earlier one, whose numbers were worse and are not used).

**How it runs.** `cmd/tickit-load` is a client process of the real binary (`go tool task load`):

- `tickit-load gen -db base.db` writes the seed and then the data of NFR-38.2 through the real commands, 1,000 to a writer transaction, with the events runner going as in the server, so every projection, the search index and the notifications' checkpoints are what a server would hold: 4 more projects with 9,861 issues (one, LOAD, has 100 cards on its board and 2,400 issues in its backlog), 30,000 comments, 10 more spaces with 1,958 pages of 200 to 600 words, up to 5 levels deep, and field changes (status, priority, assignee, points, summary, labels) up to 1,000,000 events, times spread over 30 days. It took 10 min 48 s and 13 min 43 s in two runs, with other jobs on the machine (the catch-up projectors take the last few minutes), and gave a 526 MiB database (`/tmp/tickit-load/base.db`, 10,000 issues, 2,000 pages, 1,000,000 events).
- `tickit-load run` copies it, marks the copy as a demo's with the binary's `demo mark` (a cached `base.db` from before the mark of DM-13 has none, and `serve -demo` would refuse it; a binary from before the mark has no such command and needs none), starts `tickit serve -streams 200` with `GOMEMLIMIT=448MiB` (the unit's settings; no cgroup could be set in the container, so MemoryMax is checked against the measured RSS), pinned with `taskset -c 0-5` (so GOMAXPROCS 6), and itself runs on CPUs 12 to 19. It opens 200 tabs as browsers do: each its own cookie jar and its own client address (`X-Real-IP` from loopback, as Caddy sets it, so every simulated person counts against the limits of an address of its own, the per-address cap of 40 streams included), loads the tab's document, reads `_tab` and `_views` from it and opens `/stream` with them, half with `Accept-Encoding: identity`, half with `zstd`, decoding as a browser does; 10 of the board tabs and 5 of the readers send `Save-Data: on`. The tabs: 100 on LOAD's board, 20 editors of one page (each posts `open`, then commits and presence as `sb-rich-editor` does: one commit in flight, typed keystrokes in the next, on the newest version it saw, the server rebasing), 20 readers of that page, 30 on the 10 issues whose fields change (three each), 20 on the issue list of LOAD sorted by update (25 rows), 10 on the home page. Then a 201st stream.
- The load: a card moves a second (the mover reads the card's version from its frames), each of the 10 issues has a field changed once a second (priority, points, summary in turn, with the version its page showed), and 20 editors type 5 characters a second each. A document (home, board, issue, list, page in turn) loads every 200 ms. 5 s of warm-up, 120 s measured, then the server gets SIGTERM and starts again on the same database while the tabs reconnect as Datastar's retry does (at once, then after 1, 2, 4, 8 and 10 s), then 25 minutes more of the same load for the growth of the database.
- "Commit to frame" is measured from the moment the action's request goes out to the moment each watching tab has read the frame that shows it (the card at its new version, the issue's `$_is.max`, the commit's ref in an editor's `batches`): an upper bound of NFR-35's "commit to the start of the frame write", which includes the request, the tick's wait, the render, compression, loopback and the client's parsing. The server's side is `tickit_tick_seconds` and the overrun log.

| Requirement | Measured | Result |
| --- | --- | --- |
| NFR-38.1 | 200 streams open in 0.5 s, all fed for 120 s: 120 moves, 1,200 field changes, 12,000 commits (12,481 keystrokes), 18,830 presence posts, every one answered 204; every watcher got the frame of every change (12,000 of 12,000 move frames, 3,600 of 3,600 field frames, 228,000 of 228,000 commit frames) | pass, but see NFR-35 |
| NFR-38.2 | 10,000 issues, 2,000 pages, 1,000,000 events, 526 MiB | pass |
| NFR-35.1 | commit to frame: a move to the 90 board tabs without Save-Data p50 53.3 ms, p95 77.0 ms, max 98.9 ms (11,250 samples); a field p50 55.5 ms, p95 83.1 ms (3,723); a commit to the other editors p50 53.3 ms, p95 78.7 ms, max 160.5 ms (237,139). Ticks p50 about 25 ms (`tickit_tick_seconds`: 1,991 of 2,397 under 30 ms) | fail at the median by 3 to 6 ms of an upper bound; p95 passes. The tick is about half the wait |
| NFR-35.2 | 9 overruns in 2,397 ticks (0.38 %); the overrun log: p50 23 to 26 ms, p95 31 to 45 ms, max 59 to 71 ms per 20 s | fail (asks under 0.1 %) |
| NFR-36 | 32,150 actions answered 204: p50 0.6 ms, p95 3.6 ms, p99 8.5 ms, max 91.8 ms (moves p95 9.1 ms, fields 11.3 ms, commits 5.3 ms) | pass |
| NFR-37.1 | the list's 25 rows 36,313 bytes a frame (36,483 at most); LOAD's board of 100 cards 64,604 bytes | list pass; board fail: every generated card carries points, a label and a face (the board area's mix of 58,878 bytes passes, "The board" below) |
| NFR-37.2 | Save-Data tabs: board frames at most 4.0 a second, shortest gap 244 ms; page body 4.0 a second, 244 ms; the others got up to 10 board and 19.7 page frames a second | pass |
| NFR-39 | under the load, to the last byte: home p95 37.0 ms, board 25.5 ms, issue 31.0 ms, issue list 51.9 ms, page 90.1 ms (120 each); first frames of a stream from its request p50 52.4 ms, p95 72.0 ms, max 74.1 ms | documents pass; first frames come with the next tick plus its render, p95 22 ms past one tick: partly |
| NFR-41.1 | the 201st stream answered 503; RSS: anonymous at most 488.6 MiB in the measured run and 519.0 MiB over the 27 minutes, with the readers' mmap of the database up to 860.9 MiB more (VmHWM 1,107 MiB), which the kernel reclaims; Go heap 303 MiB, from the OS 438 MiB, the stream budget 181 MiB (100 identity streams, 100 at zstd 2^19, none refused); 1.98 cores | pass under MemoryMax 640M; the anonymous peak is above MemoryHigh (512M), where systemd throttles |
| NFR-42 | SIGTERM to exit 46 ms, back on `/healthz` 83 ms later; every one of the 200 streams had its first frame again 1.00 s (p50) to 1.03 s (max) after `/healthz`; the board's `data-rev` and the 10 issues' versions as before, the 20 editors `state="ok"` | pass |
| NFR-43.1 | the fold folded 72,315 commits in the last 12 minutes, as many as came; the page's document stream held 92,000 events throughout (15 minutes of commits) | pass |
| NFR-43.2 | the database without its WAL grew 0.43 MiB a minute once the fold ran (minutes 13 to 25), 620 MiB a day; of that, co-editing adds the versions (a 160 KB document every 10 minutes, twice: about 46 MB a day) and the 15 minutes before the fold (about 30 MB, steady); the rest is the 10 field changes and the move a second, 950,000 events a day that history keeps (about 650 bytes each with their indexes, projections and search index). The WAL stays at its high-water mark, 197 MiB, while commands never pause for a second | co-editing passes; the whole load of NFR-38 for 24 hours fails (about 800 MB with the WAL) |
| NFR-43.3 | every fold command held the writer 23.6 to 24.8 ms on average (1,444 commands, all over 5 ms); `tickit-load fold` on the database after the run: 17 to 25 ms whatever the batch (200, 100, 50, 25 or 10 events) | fail: see below |
| MP-05.1 | 12,481 keystrokes taken, 12,481 in the page | pass |

**What the load found, and what changed.** The first runs (30 s each, the same load, `-cpuprofile` on a binary built with `-tags pprof`):

- The catch-up projectors of notifications started 970,000 events behind on a database written without the runner, and held the writer 85 % busy: `gen` now runs the runner as the server does.
- Ticks took 250 to 300 ms (84 % overran), a commit took 480 ms to its frame, and actions answered at p95 65 ms. 51 % of the server's CPU was `activity.Mine` ("recently edited by you"), which read the newest 20,000 events back into Go for every home tab on every commit; 25 % was the home tab's "assigned to me", a scan of every issue. The home page's own view now lets SQLite filter the log by actor, skips a person without a row in `people` (who never acted), reads a person's issues by `issues_assignee` (`INDEXED BY`, as the planner preferred the projects by its statistics) and the open counts from the new covering index `issues_project_open` (migration 072). The editor's frame parsed the whole seed for its image library at every render (4 %): now once. After: ticks p50 25 ms, actions p95 3.6 ms, the server at 2 cores instead of 5.
- The issue list's frame of 25 rows was 72 KB: its icons and faces are now masks of the stylesheet, as the board's are (36 KB, visually the same in both themes).
- The fold folded at most 4,000 events a minute, against the editors' 6,000 to 7,000 commits: it now runs every 10 seconds, up to 20 commands.
- Every commit kept an op id with its result (`writer.OnceResult`), 165 bytes each, kept a day by `writer.PruneOnce(24h)`: 1.4 GB a day at 100 commits a second. A resent commit now applies once by its ref among the commits since its base, and no op id is kept.

**What is still open.**

- NFR-43.3: the fold's time is not its batch. lith's `events.Compact` deletes a page's folded events with `DELETE FROM lith_events WHERE stream = ? AND stream_id = ? AND position < ?`, which walks the stream's whole entry of the unique index `(stream, stream_id, version)` and looks up every row (84,000 rows for 0 deleted take 9 ms in the sqlite3 shell), and finds its cut with `WHERE stream = ? AND at >= ? ORDER BY position`, which scans the kind from its start. Both grow with the events of the page since the fold, 15 minutes of commits. A fix belongs in lith: delete by `version <` the cut event's version, which the unique index serves, and an index or a position bound for the cut. In tickit the stream could be kept small with a shorter `FoldAfter` and `CutInterval` (more versions, each a full document), which this work did not change.
- NFR-35: a tick costs about 25 ms on 6 cores; the biggest renders are the issue page's view (325 KB a frame, 415 KB at most, every field change: its history of about 100 entries renders with it), the home feed (81 KB) and ten home views, one per person, on every commit. Splitting the issue's history and activity into views of their own, and the home page's shared parts out of the per-person view, would cut the tick.
- NFR-37.1: the board of 100 fully decorated cards is 7 % over 60 KB.
- NFR-41: anonymous memory reached 519 MiB, above the unit's `MemoryHigh=512M`; `GOMEMLIMIT` of about 400 MiB, or `MemoryHigh` of 576M, would leave room.
- The WAL is truncated only after a second without commands (`sqlite.CheckpointWriter`), so under constant load it stays at its high-water mark (197 and 284 MiB in two runs).

Commands:

    go tool task load LOAD_SECONDS=120 LOAD_SUSTAIN=25m SERVER_CPUS=0-5 LOAD_CPUS=12-19
    # the same by hand:
    go build -o /tmp/tickit-load/tickit-load ./cmd/tickit-load && go tool task build
    /tmp/tickit-load/tickit-load gen -db /tmp/tickit-load/base.db
    taskset -c 12-19 /tmp/tickit-load/tickit-load run -bin ./tickit -base /tmp/tickit-load/base.db -seconds 120 -sustain 25m -server-cpus 0-5 -out results.json
    CGO_ENABLED=0 go build -tags pprof -o tickit-pprof ./cmd/tickit    # then run -bin ./tickit-pprof -cpuprofile cpu.pprof
    cp /tmp/tickit-load/run.db fold.db && /tmp/tickit-load/tickit-load fold -db fold.db

## Capacity on lith v0.4.1

20 October 2026, the same machine, settings and command as "Capacity" above (`go tool task load LOAD_SECONDS=120 LOAD_SUSTAIN=25m SERVER_CPUS=0-5 LOAD_CPUS=12-19`, the cached `base.db`, each build in a load directory of its own), Go 1.27.2, modernc.org/sqlite v1.60.1. Other agents' builds and browsers ran on the machine; the load average is given for each run, and it decides much: a v0.3.0 control run today, while this work's tests ran on CPUs 6 to 11, came out well below the recorded one. Migration 073 adds two indexes, which the server builds at its start on each run's copy of `base.db` (10,000 issues: milliseconds), so `base.db` was not generated again.

The builds: **v0.3.0** recorded (`ff4d49a`, above), the **control**, v0.3.0 again today (`0409d1b`); **v0.4.1**, the upgrade alone with what lith's changelog asks of an app (`6bf4926`: the stream cap per client, pacing, static files outside the session, the 409 of a tab without a stream); **tuned**, v0.4.1 with the fixes the profiles found (`e0928aa`, below).

| Requirement | v0.3.0 recorded (load 2 to 4) | control today (2.4 to 6.2) | v0.4.1 (1.0 to 3.4) | tuned (4.9 to 3.7) |
| --- | --- | --- | --- | --- |
| NFR-35.1 move to the 90 board tabs, p50 / p95 | 53.3 / 77.0 ms | 61.8 / 129.2 ms | 56.1 / 84.5 ms | **49.2** / 81.4 ms |
| NFR-35.1 field to its 3 tabs, p50 / p95 | 55.5 / 83.1 ms | 61.9 / 115.7 ms | 57.2 / 86.0 ms | 50.7 / 83.8 ms |
| NFR-35.1 commit to the other editors, p50 / p95 | 53.3 / 78.7 ms | 58.0 / 134.2 ms | 54.7 / 80.9 ms | **43.4** / 76.4 ms |
| Ticks: summed time, renders | | 70.8 s, 83,209 | 64.5 s, 86,936 | 32.0 s, 74,315 |
| NFR-35.2 overruns | 9 of 2,397 (0.38 %) | 141 of 2,336 (6.04 %) | 17 of 2,399 (0.71 %) | 13 of 2,386 (0.54 %) |
| NFR-36 actions, p50 / p95 / p99 | 0.6 / 3.6 / 8.5 ms | 0.6 / 7.3 / 23.1 ms | 0.6 / 3.7 / 8.1 ms | 0.8 / 5.5 / 25.4 ms |
| NFR-37.1 list of 25, board of 100 | 36,313 B, 64,604 B | 36,315 B, 64,605 B | 36,314 B, 64,604 B | 36,314 B, 64,604 B |
| issue view, home feed (average frame) | 325 KB, 81 KB | 323,540 B, 83,278 B | 322,979 B, 81,321 B | 324,152 B, 81,809 B |
| NFR-37.2 Save-Data board: rate, shortest gap | 4.0/s, 244 ms | 4.0/s, 224 ms | 4.0/s, 246 ms | 4.0/s, 227 ms |
| NFR-39 documents p95: home, board, issue, list, page | 37, 26, 31, 52, 90 ms | 61, 48, 85, 187, 286 ms | 40, 20, 26, 49, 89 ms | 31, 29, 33, 99, 160 ms |
| NFR-39 first frame of a stream, p50 / p95 | 52.4 / 72.0 ms | 53.8 / 80.7 ms | 52.5 / 66.3 ms | 55.9 / 70.2 ms |
| NFR-41 anonymous memory, measured run / whole run | 488.6 / 519.0 MiB | 500.1 / 509.7 MiB | 481.5 / 517.4 MiB | 497.0 / 530.3 MiB |
| NFR-41 Go heap at the end, server cores | 303 MiB, 1.98 | 348 MiB, 2.16 | 323 MiB, 2.19 | 314 MiB, **1.32** |
| NFR-42 stop, streams back after /healthz (p50 / max) | 46 ms, 1.00 / 1.03 s | 48 ms, 1.03 / 1.05 s | 46 ms, 1.03 / 1.04 s | 139 ms, 0.91 / 0.94 s |
| NFR-43.1 folded in the last 12 minutes | 72,315 | 72,327 | 72,102 | 72,315 |
| NFR-43.2 growth without the WAL (minutes 13 to 25); WAL | 0.43 MiB/min; 197 MiB | 0.43 MiB/min; 185 MiB | 0.43 MiB/min; 268 MiB | 0.43 MiB/min; 51 MiB |
| NFR-43.3 a fold command in the writer (mean per minute) | 23.6 to 24.8 ms | 29.0 to 30.3 ms | 27.9 to 31.4 ms | 21.0 to 21.9 ms |

Every run passed NFR-38.1 (200 streams, every frame of every change to every watcher), the 201st stream's 503, MP-05.1 and NFR-42's state after the restart. NFR-35's field changes still miss the median by 0.7 ms of an upper bound, and the overruns stay above 0.1 %.

**Short runs side by side.** Since the load average moves the numbers by more than the builds differ, the builds also ran 120 s each (no sustain), one after the other: **B** is v0.4.1 with the feeds' topics, **C** adds the home page's cache, **D** the feeds' reads (the tuned build adds the issue page's indexes to D, and the final one the 503 below).

| Run (load at start) | move p50 / p95 | field p50 / p95 | commit p50 / p95 | overruns | ticks summed, renders |
| --- | --- | --- | --- | --- | --- |
| v0.4.1 (10.6) | 58.8 / 88.3 ms | 57.0 / 90.0 ms | 55.4 / 83.7 ms | 3.01 % | 65.5 s, 86,173 |
| B (5.3) | 59.9 / 93.0 ms | 59.0 / 90.7 ms | 46.4 / 88.7 ms | 2.52 % | 43.1 s, 73,522 |
| v0.4.1 (4.0) | 58.3 / 85.0 ms | 57.9 / 88.2 ms | 55.2 / 82.4 ms | 1.04 % | 64.5 s, 86,526 |
| B (5.3) | 59.4 / 83.2 ms | 61.4 / 89.8 ms | 47.8 / 85.6 ms | 1.55 % | 44.5 s, 73,169 |
| v0.4.1 (2.1) | 54.0 / 78.7 ms | 57.6 / 86.5 ms | 55.1 / 81.0 ms | 0.83 % | 65.4 s, 86,594 |
| C (4.1) | 53.2 / 78.7 ms | 57.0 / 85.5 ms | 45.6 / 79.0 ms | 0.92 % | 39.9 s, 74,126 |
| v0.4.1 (5.8) | 56.0 / 86.2 ms | 57.4 / 87.8 ms | 55.4 / 82.5 ms | 0.38 % | 64.6 s, 86,200 |
| C (2.9) | 56.3 / 77.6 ms | 58.4 / 87.3 ms | 45.9 / 80.1 ms | 1.09 % | 40.5 s, 73,967 |
| D (2.5) | 48.0 / 70.1 ms | 51.6 / 80.8 ms | 43.3 / 71.1 ms | 0.04 % | 33.5 s, 74,887 |
| v0.4.1 (2.4) | 55.9 / 82.7 ms | 56.4 / 85.8 ms | 54.3 / 80.3 ms | 0.75 % | 63.6 s, 86,928 |
| final, `679294f` (2.9) | 50.9 / 75.0 ms | 50.3 / 79.5 ms | 43.7 / 70.6 ms | 0 of 2,400 | 75,263 renders; NFR-42 stop 52 ms |

**What v0.4.1 gives by itself.** Next to v0.3.0 at a similar load it is about the same: commit to frame within a few ms either way, overruns 0.4 to 1 %, ticks summed 64 to 65 s; the hub's fewer allocations do not show at this load, whose ticks are reads in SQLite. Compared with the control under the heavier load of the same afternoon it is clearly better (p95 81 to 86 ms against 116 to 134 ms, overruns 0.7 % against 6 %), but that control ran beside this work's tests.

**What the profiles found** (`-tags pprof`, `run -cpuprofile`, 60 s), and changed in tickit:

- The home feeds and the ten home views listened to `lith:events`, which each of the editors' 100 commits a second touches, though a feed shows a page's versions and never its commits: they rendered on every tick. They listen to the topics of the events they show (`perf: feeds and the home page's view...`). Renders fell 15 % and the editors' frames came 9 ms sooner.
- The home view then still took 27 % of the server's CPU, on every change to an issue: `tracker.Projects` counted the open issues of every project for each of the ten people, and `wiki.SpaceByID` counted every space's pages, which the page never shows. The open counts are kept against the hub's version of the projects' topics (lith v0.4.0's `Hub.Version` and `Seq(ctx)`), the views that miss the cache in one tick share one read, and the spaces give their names only.
- The shared home feed took about 16 ms a render: it read the log's last windows whole, up to 20,000 events with their data, nearly all of them a co-edited page's commits. It reads each source's kind by the log's index of positions and decodes only the types it shows. With this the overruns fell to 0.04 % in their run and moves passed NFR-35.
- The issue view read the project's epics by walking its issues in rank order and its 25 issues changed last through `tracker.Search`, which counts and sorts the whole project; migration 073 indexes both and `tracker.Recent` reads the 25.

**What is still open.**

- NFR-35: field changes 0.7 ms over the median, and overruns at 0.5 %. The largest renders left are the editors' own views (20, each on every commit, 16 % of the CPU in the last profile), whose reads of a 20-row table cost what a cold page cache costs: with 100 commits a second each read transaction starts without cached pages and looks them up in the WAL (`walFindFrame`, `btreeInitPage`: 13 % of the samples), and the issue view, 324 KB a frame with its history of about 100 entries. Splitting the issue's history and comments into views of their own would spread its render over the workers.
- NFR-42: the stop took 139 ms in the tuned run (46 ms before): an action still waiting for its tab's stream when the hub stopped held the shutdown, for up to 2 s. It now answers 503 at once (`679294f`), and the stop took 52 ms in the last short run.
- NFR-41: anonymous memory reached 530 MiB over the 27 minutes of the tuned run, above the unit's `MemoryHigh=512M`, as before.
- NFR-43.3: lith v0.4.1 did not change `events.Compact`, and a fold command still holds the writer about 21 ms (16 to 20 ms with `tickit-load fold` on the run's database whatever the batch, 1 to 200 events). Its profile: `events.Compact` 82 %, of it `StateAt` loading the stream 39 %, the DELETE and the snapshot's UPDATE 34 %, the cut 10 %; applying the steps 2 %. All three walk the page's whole entry of the unique index `(stream, stream_id, version)`, about 92,000 rows, because they bound it by position: `DELETE ... WHERE stream = ? AND stream_id = ? AND position < ?` deleting nothing takes 6.1 ms in the sqlite3 shell, and the same bounded by `version <` 0.017 ms; `LoadUntil`'s `version > ? AND position <= ? ORDER BY version` walks the same way. tickit cannot avoid it without lith: a larger batch keeps the time per command, a smaller stream needs versions more often than every 10 minutes (each a full document, against NFR-43.2), and deleting from `lith_events` itself would bypass Compact's checks of projectors and upcasters. lith would need Compact to read the cut event's version once (a lookup by position) and bound the DELETE and `StateAt` by version, and to find its cut from the kind's compacted position on rather than from the kind's start.

Commands, besides the one above:

    cp -r --reflink=auto /tmp/tickit-load/base.db* /tmp/tickit-load-041/    # each build in a directory of its own
    taskset -c 12-19 /tmp/tickit-load-041/tickit-load run -bin ./tickit -base /tmp/tickit-load-041/base.db -seconds 120 -sustain 0 -server-cpus 0-5 -out results.json
    CGO_ENABLED=0 go build -tags pprof -o tickit-pprof ./cmd/tickit    # then run -bin ./tickit-pprof -seconds 60 -cpuprofile cpu.pprof
    cp --reflink=always run.db fold.db && tickit-load fold -db fold.db -n 20 -cpuprofile fold.pprof

## Control on lith v0.4.1 after the merges of 21 October

21 October 2026, the same machine and command, 120 s without sustain (`go tool task load LOAD_DIR=... LOAD_SECONDS=120 SERVER_CPUS=0-5 LOAD_CPUS=12-19`, the cached `base.db` copied into each directory), Go 1.27.3, lith v0.4.1. `76daac9` is `rewrite` after bulk edit, uploads, workflows with board columns and swimlanes, issues on pages, inline comments, presence rows on home and dashboards and stream metrics; `e0928aa` the tuned build above; `e6c1649` adds the two changes below. Other agents ran on the machine: the load average is given for each run.

| Run (load at start / end) | move p50 / p95 | field p50 / p95 | commit p50 / p95 | ticks summed, renders | overruns | page document p50 / p95 |
| --- | --- | --- | --- | --- | --- | --- |
| 76daac9 (2.6 / 5.9) | 52.5 / 92.9 ms | 49.3 / 79.7 ms | 40.9 / 72.1 ms | 27.8 s, 77,923 | 0.38 % | 90.2 / 117.9 ms |
| e0928aa (5.9 / 7.1) | 46.0 / 71.1 ms | 45.3 / 72.4 ms | 37.6 / 64.6 ms | 22.2 s, 75,192 | 0.04 % | 59.9 / 83.8 ms |
| 76daac9 (7.1 / 4.5) | 48.4 / 72.6 ms | 44.5 / 69.9 ms | 37.7 / 64.7 ms | 22.8 s, 78,924 | 0.13 % | 84.8 / 134.0 ms |
| e0928aa (4.5 / 4.5) | 45.1 / 68.3 ms | 43.1 / 69.9 ms | 37.1 / 63.9 ms | 20.6 s, 74,913 | 0 | 59.5 / 75.2 ms |
| e6c1649 (3.3 / 13.9) | 49.5 / 75.2 ms | 49.0 / 79.5 ms | 41.4 / 70.9 ms | 29.1 s, 78,495 | 0.38 % | 69.6 / 106.6 ms |
| 76daac9 (13.9 / 9.2) | 54.4 / 82.8 ms | 48.6 / 74.1 ms | 40.1 / 70.6 ms | 26.1 s, 78,091 | 0.46 % | 88.4 / 147.7 ms |
| e6c1649 (9.2 / 7.7) | 52.3 / 81.6 ms | 50.1 / 86.2 ms | 42.3 / 78.5 ms | 29.7 s, 77,662 | 0.59 % | 73.6 / 97.8 ms |

Commit to frame differs by 2 to 6 ms at the median, within what the load moves it, and a 60 s profile of each build gave the same shares to the board, home and editor views (and fewer ticks to `76daac9`). The board's frame grew to 66,797 B and the list's 25 rows to 46,057 B (bulk edit's check boxes, labels, the resolved column); `pagelists:` renders on every commit and `issue-desc:` on every field change, about 4 % more renders and 1.3 % of the CPU. What regressed is the page document: `pageIssueProps` ("Create issue", FR-105) found the person's last reported project by walking `issues_created` over every issue for someone who reported none, 25 ms a load. Migration 088 indexes `issues (reporter, created_at)`; the page then loaded at p50 70 to 74 ms against 88 for `76daac9` in the same hour. The Move menu's `moveTargets`, every space's tree, is 83 % of what is left of the page's props, as before.

The fold (NFR-43.3): `wiki.Fold` and `tracker.FoldDescriptions` found their bound, the oldest commit no version holds, by a lookup per page or description on every command. `collab_uncut` (migration 087) keeps it: a commit inserts its document's row if there is none, a cut deletes it, and the bound is one index lookup. `tickit-load fold` on copies of the v0.3.0 control's sustained database, three runs each, p50 per limit of 200, 100, 50, 25 and 10 events: before 35.5 to 39.7, 24.9 to 26.6, 23.0 to 24.3, 22.2 to 23.2, 21.3 to 22.4 ms; after 26.5 to 31.2, 22.7 to 25.5, 21.1 to 21.4, 19.9 to 20.8, 19.1 to 20.2 ms. The rest is lith's `events.Compact`.

    cp --reflink=auto /tmp/tickit-load-030/run.db x.db && tickit-load fold -db x.db -n 20

## The fold on lith v0.4.2

21 October 2026, the same machine, `767960d` (lith v0.4.2, whose `events.Compact` bounds its DELETE and `StateAt` by version and starts its cut after the kind's compacted position), with `collab_uncut`. `tickit-load fold` on three fresh copies of the v0.3.0 control's sustained database, as above, p50 of 20 commands per limit of 200, 100, 50, 25 and 10 events: 4.6 to 5.5, 2.4 to 2.6, 1.4 to 1.6, 0.9 to 1.1, 0.7 to 0.8 ms. The max per limit from 100 down is 3.2 ms; at 200 it is the first command after the open (41 to 830 ms: migrations and a cold cache). Against 19 to 31 ms before, NFR-43.3's 5 ms holds for every batch but the first.

## Control on lith v0.5.0

23 October 2026, the same machine and command, 120 s without sustain (`go tool task load LOAD_DIR=... LOAD_SECONDS=120 SERVER_CPUS=0-5 LOAD_CPUS=12-19`, the cached `base.db` copied into each directory), Go 1.27.3. `7cfebb5` is `rewrite` on lith v0.4.2, `fff80bb` the move to lith v0.5.0 with notices, the ops that end on the stream, `Stopping` and the refresh after a deploy. Two pairs back to back, the second in the other order; other agents ran on the machine, so the load average is given at the start and end of each run.

| Run (load at start / end) | move p50 / p95 | field p50 / p95 | commit p50 / p95 | overruns | NFR-36 actions p50 / p95 / p99 | NFR-42 stop, streams back p50 / max |
| --- | --- | --- | --- | --- | --- | --- |
| fff80bb (12.7 / 6.5) | 77.3 / 163.7 ms | 51.2 / 85.9 ms | 41.4 / 78.9 ms | 2 of 2,382 | 0.7 / 5.0 / 60.4 ms | 53 ms, 1.02 / 1.04 s |
| 7cfebb5 (6.5 / 5.7) | 49.1 / 72.1 ms | 44.0 / 67.9 ms | 36.5 / 63.0 ms | 0 of 2,399 | 0.6 / 2.5 / 9.9 ms | 53 ms, 1.03 / 1.05 s |
| 7cfebb5 (4.2 / 5.3) | 49.1 / 76.5 ms | 44.4 / 69.8 ms | 37.3 / 64.7 ms | 0 of 2,397 | 0.6 / 2.6 / 8.6 ms | 111 ms, 0.97 / 0.99 s |
| fff80bb (5.3 / 6.6) | 52.0 / 79.0 ms | 46.5 / 71.0 ms | 38.5 / 67.5 ms | 0 of 2,392 | 0.6 / 3.0 / 21.4 ms | 104 ms, 0.95 / 0.97 s |

The first run started at twice the others' load and is out of line in every row, the baseline's included in its renders; at the same load the builds differ by 1 to 3 ms at the median and 2 to 4 ms at p95. The load test sends no action over a limit and no failed write, so it never takes the notice path, and its streams report no build, so no refresh runs. Every run passed NFR-38.1, the 201st stream's 503, MP-05.1 and NFR-42's state after the restart.

The fold, `tickit-load fold -n 20` on a fresh copy of `/tmp/tickit-load-030/run.db` with v0.5.0's tool, p50 per limit of 200, 100, 50, 25 and 10 events: 5.5, 2.7, 1.7, 1.2, 0.7 ms (max 3.2 ms from 100 down, 715 ms for the first command at 200), as on lith v0.4.2: lith v0.5.0 did not change `events`.

## Control on lith v0.5.1

23 October 2026 (evening), the same machine and command, 120 s without sustain, each build's own `tickit-load` and a fresh copy of the cached `base.db`. `6d6e6bd` is `rewrite` on lith v0.5.0, `68d3443` the move to lith v0.5.1 (`ReadTimeout` 15 s, `Tab-Id` and `Op-Id` headers, the page's build as signals, views rendered into the frame buffer, uploads through `edge.Upload`). Four runs back to back, alternating; other agents ran on the machine.

| Run (load at start / end) | move p50 / p95 | field p50 / p95 | commit p50 / p95 | overruns | NFR-36 actions p50 / p95 / p99 | NFR-42 stop, streams back p50 / max |
| --- | --- | --- | --- | --- | --- | --- |
| 68d3443 (7.2 / 9.0) | 68.5 / 161.3 ms | 45.8 / 80.6 ms | 38.3 / 71.0 ms | 1 of 2,384 | 0.6 / 3.8 / 55.0 ms | 121 ms, 0.95 / 0.97 s |
| 6d6e6bd (9.0 / 6.3) | 57.5 / 97.7 ms | 46.5 / 75.2 ms | 38.2 / 67.4 ms | 2 of 2,387 | 0.6 / 3.7 / 34.6 ms | 164 ms, 0.91 / 0.93 s |
| 6d6e6bd (6.3 / 10.2) | 52.4 / 83.8 ms | 46.2 / 77.4 ms | 39.0 / 71.6 ms | 25 of 2,392 | 0.6 / 3.8 / 16.2 ms | 62 ms, 1.05 / 1.07 s |
| 68d3443 (10.2 / 6.0) | 53.0 / 78.2 ms | 47.4 / 73.7 ms | 38.7 / 68.6 ms | 9 of 2,392 | 0.6 / 3.8 / 20.9 ms | 75 ms, 0.97 / 1.00 s |

The machine was busier than in the morning (load 6 to 10), and the runs move with it more than with the build: commits and fields are within 1 ms at the median across all four, moves range from 52 to 69 ms on both builds, and the overruns follow the load at the end of each run. No regression shows; lith's cheaper ticks and the frame buffer do not show at this load either, whose ticks are reads in SQLite. Every run passed NFR-38.1, the 201st stream's 503, MP-05.1 and NFR-42's state after the restart, and with `ReadTimeout` set every one of the 200 streams lasted the whole run.

## Control on lith v0.5.2

27 October 2026, the same machine and command, 120 s without sustain, each build's own `tickit-load` on a copy of a `base.db` generated again that day (12 min 15 s; the cached one was gone). `22269ca` is `rewrite` on lith v0.5.1, `c4713c0` lith v0.5.2 with the tab and op from the `Tab-Id` and `Op-Id` headers alone (the load tool sends them). Four runs back to back, alternating; other agents ran on the machine.

| Run (load at start / end) | move p50 / p95 | field p50 / p95 | commit p50 / p95 | overruns | NFR-36 actions p50 / p95 / p99 | NFR-42 stop, streams back p50 / max |
| --- | --- | --- | --- | --- | --- | --- |
| c4713c0 (11.1 / 6.6) | 51.2 / 82.3 ms | 46.7 / 74.1 ms | 38.0 / 67.2 ms | 2 of 2,397 | 0.7 / 4.0 / 16.4 ms | 67 ms, 1.00 / 1.03 s |
| 22269ca (6.6 / 9.8) | 52.4 / 87.1 ms | 46.0 / 76.0 ms | 38.0 / 68.1 ms | 3 of 2,395 | 0.6 / 3.9 / 18.6 ms | 146 ms, 0.94 / 0.97 s |
| 22269ca (9.8 / 13.4) | 58.7 / 92.5 ms | 54.7 / 90.8 ms | 42.7 / 78.7 ms | 20 of 2,379 | 1.0 / 5.6 / 23.0 ms | 68 ms, 0.99 / 1.02 s |
| c4713c0 (13.4 / 11.2) | 55.8 / 88.0 ms | 48.0 / 75.8 ms | 38.0 / 67.4 ms | 0 of 2,397 | 0.7 / 4.2 / 19.1 ms | 96 ms, 0.94 / 0.97 s |

Every action of both builds answered 204 (no 400 for a missing header), and the two builds are within 1 ms at the median where the load was alike; the third run stalled once for about 1.1 s (every kind's max), as the machine did. Every run passed NFR-38.1, the 201st stream's 503, MP-05.1 and NFR-42's state after the restart.

## Issue history as a projection (FR-68)

30 November 2026, the development machine (13th Gen Intel i5-13500, 20 threads), Go 1.27, shared with other agents' builds and browsers: the load average was 12 to 39 throughout, so each number is a median of interleaved runs and moves by a third between runs. Before is master at `57fc443`, which replayed the issue's stream for the history and again for the Activity tab on every render of `issue:<id>`; after is `rw/decisions`, which reads `issue_history` (migration 092, projector `tracker_history`) once and interleaves the comments it read already.

`BenchmarkIssueView` renders the view's regions as its Render does (`loadIssue` and the patch, in one read transaction); `BenchmarkIssueHistory` reads the history alone (`tracker.History`). In process, an issue with 150 events (50 summary and 100 priority changes); on the load test's base (`tickit-load gen`, 10,000 issues, 1,000,000 events) the issue with the most events (136), read only (`TICKIT_BENCH_DB`):

    go test ./internal/web/ -run XXX -bench 'BenchmarkIssue(View|History)' -benchtime 300x -count 1
    TICKIT_BENCH_DB=/tmp/tickit-decisions-load/base.db go test ./internal/web/ -run XXX -bench 'BenchmarkIssue(View|History)' -benchtime 300x

| | view, before | view, after | history, before | history, after |
| --- | --- | --- | --- | --- |
| 150 events, in process (13 and 7 runs) | 4.6 ms | 3.9 ms | 0.84 ms | 0.85 ms |
| 136 events, the load test's base (13 and 7 runs) | 17.4 ms | 13.1 ms | 1.04 ms | 0.50 ms |

The history read halves on the large database, where the replay reads the stream's rows from a log of a million events; in a small database it costs the same, the names of the entries as much as the replay. The view gains more than the history alone, since it no longer reads the history twice. Most of the load base's 13 ms are the view's other reads (the project's assignables, epics and recent issues, the pages that mention the issue), not the history.

**At NFR-38's load**, `go tool task load`'s run (`tickit-load run -seconds 120`, no sustain, each build on its own copy, alternating; the after base built once by the new binary, whose runner filled the projection in 2 min 33 s for 943,760 issue events):

| Run (load at start) | move p50 / p95 | field p50 / p95 | commit p50 / p95 | overruns | ticks summed | `#issue-main` frame avg / max |
| --- | --- | --- | --- | --- | --- | --- |
| before (12.3) | 48.0 / 86.3 ms | 45.9 / 73.1 ms | 37.5 / 65.9 ms | 4 of 2,394 | 22.1 s | 312,092 / 405,566 B |
| after (12.4) | 50.7 / 89.0 ms | 46.3 / 73.3 ms | 38.3 / 67.5 ms | 4 of 2,391 | 23.5 s | 314,462 / 403,005 B |
| before (13.4) | 57.9 / 122.2 ms | 53.8 / 153.0 ms | 43.1 / 121.2 ms | 94 of 2,298 | 35.4 s | 312,651 / 402,882 B |
| after (20.4) | 60.4 / 126.8 ms | 52.8 / 105.7 ms | 42.5 / 100.2 ms | 65 of 2,374 | 32.0 s | 315,541 / 403,033 B |

No difference shows at this load: the load's hot issues have about 100 entries, and a field change renders `issue:<id>` for three tabs, a few renders a second among 680; the second pair ran while this work built and tested beside it. The projection costs 136 MB on the load base (943,760 rows, 144 bytes each with the key), a quarter of the database. Before it is in place, a deploy's first start builds it in the background and the view reads the history from the stream meanwhile.

## Gone pages and the cut job

25 October 2026, the same machine, `rw/foldfix` on `55d3628`. A page trashed, or an issue deleted or hidden, while someone edited it kept its `collab_uncut` row, and the fold's bound, the oldest row of the kind, then stopped the fold of every document; migrations 089 and 090 and the commands release those rows. `tickit-load fold -n 20` on fresh reflink copies of `/tmp/tickit-load-030/run.db` (no gone pages in it), three runs each, alternating, p50 per limit of 200, 100, 50, 25 and 10 events: before 4.7 to 5.0, 2.5 to 3.3, 1.6 to 1.7, 1.0 to 1.1, 0.7 to 0.8 ms; after 4.6 to 5.2, 2.7 to 2.8, 1.5 to 1.7, 1.1, 0.7 to 0.8 ms (one run of each during a load spike of about 4 left out: 9.1 and 2.2 ms at 100 and 10). Unchanged.

`wiki.CutDue`, which the job sends every 3 s, found the pages to cut by joining `page_doc`, `pages` and a GROUP BY over all of `page_versions` (2,014 rows with their documents, 7 MB): 10.4 to 10.9 ms warm in the sqlite3 shell on that database. It now reads the pages from `collab_uncut`, which a rename marks too: 0.01 to 0.05 ms.

## The race detector

20 October 2026, same machine: `go test -race -count=1 -timeout 40m ./...` found no data race. The first run, before the merge of `rewrite`, timed out in `internal/web` after 10 minutes, in `TestSearchSpeed` (10,000 issues), and `internal/search`'s `TestRebuild` missed its 20 s wait for the rebuild; the run after the merge passed every package in 4 min 3 s but `internal/people`'s `TestHashesAtOnce`, a heap measurement that read 171 MiB under `-race` with the suite running (it passes alone, with and without `-race`). Timing and heap measurements now skip under `-race` (each package's `raceDetector`, true in a test file built with the `race` tag), and the rebuild test waits 2 minutes there; `internal/web` takes 3 min 46 s and `internal/search` 1 min 17 s under the detector.

On lith v0.4.1 (20 October 2026, `go test -race -count=1 -timeout 40m ./...` at `e0928aa`, and `./internal/web` again at `679294f`): no data race, 4 min 14 s in all, `internal/web` 3 min 56 s.

## Search and the issue list (NFR-40)

20 October 2026, Intel i5-13500 (14 cores, 20 threads), 62 GB, Linux 6.18 (Unraid), the test database in the test's temporary directory, Go 1.27.2, modernc.org/sqlite v1.60.1, other jobs running. `go test ./internal/web -run TestSearchSpeed -v` (skipped with `-short`): 10,000 issues in two projects made through `tracker.CreateIssue`, 500 to a transaction (4.7 s with the tracker's projections and the search index), and 2,000 pages of 200 to 600 words put in the index through its hook, as the wiki's projector would. Texts of 3 to 7 words for summaries and 20 to 80 for descriptions, from a list of 100 words, so common words match thousands of documents.

| What | n | p50 | p95 | max |
| --- | --- | --- | --- | --- |
| `search.Search`, 20 hits of eight texts (a common word, two words, a key, a prefix, three words, none, another key, two words) | 200 | 28.4 ms | 50.7 ms | 64.3 ms |
| `GET /search?q=`, the whole page behind the edge | 100 | 61.7 ms | 80.0 ms | 89.1 ms |
| `GET /search/suggest?q=`, the typeahead (two searches, 5 issues and 5 pages) | 100 | 55.5 ms | 87.9 ms | 97.3 ms |
| `GET /issues?<filters>`, six filtered and sorted lists, the whole page | 100 | 40.3 ms | 59.5 ms | 64.1 ms |
| `tracker.Search`, a filtered page of 25 | 200 | 17.7 ms | 37.8 ms | 51.0 ms |

Every one is under the 200 ms of NFR-40 at the 95th percentile; the test fails above it. A common word costs most: the index ranks every match with bm25 before it cuts the page.

## Co-editing a page (MP-05.3, MP-05.4, NFR-43.3)

20 October 2026, Intel i5-13500 (14 cores, 20 threads), 62 GB, Linux 6.18 (Unraid), Go 1.27.2, headless Chromium 154, other jobs running. The real server (`e2e/wiki_server_test.go`: the database file, writer, hub with its 50 ms tick, events runner, the wiki's jobs) on loopback, so with no network delay: MP-05.3 asks for a 50 ms round trip, which these runs do not add. Every editor types its own letter into the first paragraph of one page, 5 characters a second, from a client address of its own (`X-Real-IP` from loopback, as Caddy reports it: on one address, 20 editors exceed the address's limit of 40 commits a second and wait for 429s). Keystroke to the other editors: from the keystroke to the moment each other editor's document holds it (browsers: a `MutationObserver` counting the letter in `editor.text()`; Go clients: the first frame whose `batches` carries the commit). Writer per commit: `wiki.Commit`'s time inside the writer (the rebase, the rules, the append and the projections).

| Run | Keystrokes | p50 | p95 | max | Settled after the last | Writer per commit p50 / p95 / max |
| --- | --- | --- | --- | --- | --- | --- |
| 5 browser editors, 60 s | 1,500 | 34 ms | 59 ms | 82 ms | 48 ms | 0.20 / 0.63 / 2.5 ms (1,500 commits) |
| 20 browser editors, 30 s | 3,000 | 77 ms | 152 ms | 282 ms | 110 ms | 0.25 / 0.40 / 14.5 ms (3,000 commits) |
| 5 Go clients, 30 s | 745 | 5 ms | 19 ms | 55 ms | | 0.13 / 0.72 / 2.6 ms (745 commits) |
| 20 Go clients, 60 s | 5,980 | 60 ms | 75 ms | 111 ms | | 0.23 / 1.3 / 20 ms (5,980 commits) |

Every run ended with identical documents in every editor and on the server, holding every typed character, and the page loaded again showed the same text. Commands:

    CHROME=/usr/bin/chromium LITH_CHROME_NO_SANDBOX=1 go test ./e2e -run 'TestCoEditing$' -v                                   # 5 editors, 60 s
    CHROME=/usr/bin/chromium LITH_CHROME_NO_SANDBOX=1 COEDIT_EDITORS=20 COEDIT_SECONDS=30 go test ./e2e -run 'TestCoEditing$' -v
    LOAD_EDITORS=20 LOAD_SECONDS=60 go test ./e2e -run TestCoEditingLoad -v                                                     # Go clients

### With MP-05.3's 50 ms round trip

20 October 2026, the same machine (Intel i5-13500, 14 cores, 20 threads, 62 GB, Linux 6.18 Unraid, Go 1.27.2, headless Chromium 154), the real server as above with a delaying proxy in front of it (`e2e/delay_test.go`, `COEDIT_DELAY=25ms`): every request reaches the server 25 ms after the browser sent it and every write of an answer, each frame of a stream too, reaches the browser 25 ms after the server wrote it, so a round trip of 50 ms. 20 browser editors type 5 characters a second each for 30 s into one paragraph. The breakdown splits a keystroke's way: to its commit going out (the editor sends one commit at a time, so a keystroke waits for the one in flight), from there to the frame that brings it to each other editor's Datastar (the proxy both ways, the writer, the tick, the render, the stream), and from there to the text in that editor.

| Run (load average) | Keystrokes | p50 | p95 | max | Settled after the last | Keystroke to commit p50 / p95 | Commit to frame p50 / p95 | Frame to text p50 / p95 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 50 ms round trip (6) | 3,000 | 102 ms | 140 ms | 248 ms | 157 ms | 3 / 16 ms | 82 / 122 ms | 11 / 22 ms |
| 50 ms round trip (10) | 3,000 | 104 ms | 148 ms | 302 ms | 179 ms | 3 / 18 ms | 82 / 130 ms | 11 / 23 ms |
| loopback, for comparison (15) | 3,000 | 46 ms | 74 ms | 214 ms | 127 ms | 3 / 18 ms | 27 / 56 ms | 11 / 22 ms |
| 50 ms round trip, 20 Go clients (18) | 2,980 | 113 ms | 117 ms | 174 ms | | | | |

MP-05.3 holds on a quiet machine: p95 140 to 148 ms against 250 ms, and every editor held the same document with every character within 157 to 179 ms of the last keystroke (MP-05.4 asks 1 s). The round trip adds about 55 ms to the median: the 50 ms of the link and a little more waiting for the commit in flight. No page fell behind its stream (no `/pace`), no tick overran.

The same run while other jobs on the machine ran fuzzers on all 20 threads (load average 15 to 77) gave p95 336 ms (load 15), 527 ms (20), 784 ms (21) and seconds at 46 and 77, and the breakdown says where: at load 15 the wait for the commit in flight rose to p95 103 ms, the commit to the others' frame to p95 198 ms and the frame to the text to p95 43 ms, while the Go clients through the same proxy, at the same time, stayed at p95 110 ms. The server and the protocol fit the budget; 20 browser tabs that share their CPUs with the server and a fuzzer do not. Each keystroke that waits for a commit in flight pays one more round trip and a tick, so a slower link or a busier browser adds up twice; the hub's 50 ms tick is the other half of the commit-to-frame time beside the link.

    CHROME=/usr/bin/chromium LITH_CHROME_NO_SANDBOX=1 COEDIT_EDITORS=20 COEDIT_SECONDS=30 COEDIT_DELAY=25ms go test ./e2e -run 'TestCoEditing$' -v
    LOAD_EDITORS=20 LOAD_SECONDS=30 LOAD_DELAY=25ms go test ./e2e -run TestCoEditingLoad -v                                     # Go clients

The fold (NFR-43.3): `go test ./internal/wiki -run TestFoldTime -v`, a page of 116 KB with 500 commits since its creation, then a version: one `wiki.Fold` command folds 200 events (`FoldBatch`) in 3.6 ms through the writer, 8.1 ms the first time (cold statements), and the last 102 in 2.1 ms. With 500 events a command it took 9.2 ms, so `FoldBatch` is 200. A commit on that page takes 0.07 to 0.18 ms in the writer. That page's stream held 500 events; at NFR-38's load it holds 15 minutes of commits, about 92,000, and a fold command takes 24 ms whatever its batch ("Capacity" above).

## Measuring

`cmd/tickit-load` (`go tool task load`) drives the built binary as a separate process with 200 streams, as recorded in "Capacity" above. `lith/loadtest` runs the writer and the render loop in process, without HTTP: N streams watch the views while M producers send commands, and it reports tick percentiles, renders per tick, bytes per frame and heap per stream. Run it before and after a change and record both runs here; `go doc github.com/zweiundeins/lith/loadtest` has its API. In production the writer's `Stats()` and the hub's overrun log (n, p50, p95, p99 and max of the ticks over 20 seconds) show the same quantities. For the whole path, drive the binary from `go tool task build` with a browser or a load tool on other cores (`taskset`) or another machine. The lith skill's `references/performance.md` has the numbers measured on the other projects and the settings they led to.

## The board (NFR-37, NFR-38)

2026-10-20, Intel i5-13500 (20 threads), 62 GB, Linux 6.18.38 (Unraid), Go 1.27.2, modernc.org/sqlite v1.60.1, the server in process (`webtest`: hub tick 10 ms, 2 render workers), streams read without compression.

- **Frame of 100 cards** (`go test ./internal/web -run TestBoardFrameSize -v`): 58,878 bytes of HTML in one patch, 588 bytes a card (`trackertest.Board`: every card with type, key, summary, priority and face or "Unassigned"; a quarter with an epic, a third with labels, a fifth with points, a sixth with a due date). Read and rendered in 1.8 ms on average over 50 runs. Before the cards referred to the page's glyphs (`ui.BoardCard`, `ui.Glyphs`), the same board was 316 KB with `ui.Card`, then 108 KB with SVG `<use>` references.
- **100 streams on one board, one move a second** (`TICKIT_LOAD_SECONDS=30 go test ./internal/web -run TestBoardLoad -v`): 30 moves, 30 renders of the board's one view (`RendersByKey`), 3,000 frames of 58,877 bytes, 30 to each stream. From a move's request to its frame on the slowest of the 100 streams: p50 3.6 ms, p95 7.3 ms, max 7.6 ms. The test process (server, 100 stream readers, a page load and a move a second) used 2.4 s of CPU in 29.2 s, 8.3% of one core. The 10-second run: p50 3.6 ms, p95 5.9 ms, 19% of a core while the 100 streams opened.
- **In browsers** (`CHROME=/usr/bin/chromium LITH_CHROME_NO_SANDBOX=1 go test ./e2e -run 'TestBoardMoveLive|TestBoardPresence' -v`, Chromium 154 headless, three browser contexts on loopback): a card dropped in one shows in the two others 22 to 74 ms after the drop over five runs (section 12 item 4 asks for 250 ms); a closed tab's face leaves the others' presence row after 50 to 55 ms (MP-02.3 asks for 1 s).

## The seed and the reset

2026-10-20, Intel Core i5-13500 (20 threads), Linux 6.18 (Unraid), Go 1.27.2, a test database in the test's temporary directory, `synchronous` NORMAL, without the wiki's pages (no PageSeeder yet).

| What | Took | Command |
| --- | --- | --- |
| Seed: 3 projects, 139 issues, 199 changes, 16 links, 99 comments, 83 board moves (593 steps, 1,475 events) | 91 to 110 ms | `go test ./internal/demo -run TestSeed -v` (the `seeded` log line) |
| Wipe after 1,000 guest issues and 1,000 comments (4,778 events): the one command that holds the writer | 9 ms | a throwaway test that ran `demo.Wipe` in `writer.Func` after `tracker.CreateIssue` and `AddComment` by 1,000 guests |
| Reset end to end: flush, wipe, seed, log | 138 ms | the same test, `Demo.Reset` |

DM-02.4 wants the seed under 30 s; the reset holds the writer at most for the wipe and then for one batch of 64 seed steps at a time.

## Table rows (DM-05.1)

14 November 2026, `rw/adf`. Intel Core i5-13500, Linux 6.18.38 (Unraid) in a container, Go 1.27.4, Node 24; other agents' jobs ran on the machine (load 2 to 5). The question: may a table hold 500 rows instead of 50, as the private-instance plan proposes? A page of a heading, a paragraph and one table of short cells ("Item 12 value 3"), the block and size limits left out so that the rows alone count. One render of the reader view, the block cache's render after a keystroke in the last row (the table is one top-level block, so it renders whole), and the writer's part of a commit into it (the step, `docnodes.Rules` on the changed block, the stored size). The editor's part is `limits.js` on every keystroke: the table's JSON and its `TableMap`.

| Table | Blocks | Stored | Reader HTML (gzip) | Render | Cache after a keystroke | Commit (writer) | Editor, a keystroke |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 50 by 4 | 453 | 33 KB | 6.7 KB (0.6 KB) | 0.04 ms | 0.06 ms | 0.03 ms | 0.16 ms |
| 200 by 4 | 1,803 | 134 KB | 27 KB (1.9 KB) | 0.15 ms | 0.23 ms | 0.10 ms | 0.71 ms |
| 500 by 1 | 1,503 | 96 KB | 20 KB (1.4 KB) | 0.14 ms | 0.19 ms | 0.09 ms | 0.55 ms |
| 500 by 4 | 4,503 | 334 KB | 68 KB (4.4 KB) | 0.45 ms | 0.64 ms | 0.28 ms | 1.46 ms |

Against the budgets: a tick at NFR-38's load takes about 25 ms (NFR-35), so even 500 by 4 renders in under 3 % of one, once a tick for all readers of the page; the writer's 0.28 ms sits inside NFR-36's commit p95 of 5.3 ms; the editor's 1.5 ms a keystroke leaves MP-05.3's 250 ms untouched. The page body's frame of 68 KB is over NFR-37's 60 KB for a board, which no page budget asks, and well under the issue view's 325 KB frames; compressed it is a few KB (these cells repeat, real text compresses less). The rows cost nothing that matters. What does limit a table is the rest of DM-05.1, which stays: 2,000 blocks and 200 KB a page. A table of c columns holds at most about (2,000 / (1 + 2c)) rows: 500 with one column, about 400 with two, 220 with four. 500 by 4 needs both page limits raised, which the numbers above would allow too.

The limit is now 500 rows (schema.json `tableRows`, the markup, the editor's input stop).

    go test ./internal/docnodes -run '^$' -bench BenchmarkTable -count 3

## Page limits (DM-05.1, PI-18)

14 November 2026, `rw/adf`, the same machine and load as "Table rows". The private-instance plan proposes 1 MB and 10,000 blocks a page instead of the demo's 200 KB and 2,000. A page of sections (a heading, 24 paragraphs of about 200 characters, a bullet list of 18 short items) at each size. The writer's commit and fold are `TestFoldTime` (`FOLD_PARAS=3600` for about 1 MB of paragraphs; 500 commits, then one fold command of up to 200 events); the editor's is `limits.js`'s measure after a keystroke, in Node.

| Page | Blocks | Stored | Reader HTML (gzip) | Render | Cache after a keystroke | Rules on a commit | Commit in the writer, p50 | Fold command | JSON out / in | Editor, a keystroke |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| demo limits | 1,984 | 216 KB | 130 KB (1.1 KB) | 0.30 ms | 0.21 ms | 0.01 ms | 0.08 ms (116 KB page) | 1.8 to 3.9 ms (116 KB) | 0.28 / 0.83 ms | 0.03 ms |
| private limits | 9,982 | 1,088 KB | 655 KB (4.9 KB) | 1.4 ms | 1.0 ms | 0.06 ms | 0.31 ms | 15 to 17 ms | 1.6 / 4.8 ms | 0.08 ms |

The editor and the commit stay cheap. What grows with the page: every reader's frame carries the whole body, 655 KB of HTML at 1 MB on every tick with a change (these synthetic paragraphs compress to 5 KB; real text to a quarter or a third); a cold read of the page parses 4.8 ms; a snapshot, a checkpoint of `page_doc` (every 50 commits) and every version write 1 MB; and one fold command holds the writer 15 to 17 ms, over NFR-43.3's 5 ms, so the other actions wait that long once a fold of such a page runs.

The public demo keeps 200 KB and 2,000 blocks. A guest may send ten batches of up to 256 KB a second (DM-04.1), so a page reaches 1 MB in a second; 300 pages a day (DM-04.3) at 1 MB with their versions is 300 MB and more before the nightly reset, every reader of such a page gets 655 KB frames, and the fold of each holds the writer 16 ms for everyone. A private instance, with accounts and few editors per page, takes the larger sizes: `tickit serve -limits private`. A smaller fold batch for large pages would bring the fold back under 5 ms; not done here.

    go test ./internal/docnodes -run '^$' -bench BenchmarkPageLimits -count 3
    FOLD_PARAS=3600 go test ./internal/wiki -run TestFoldTime -v
