# Changelog

tickit had no releases before v0.5.0. The versions below were tagged afterwards, on the commits where each stretch of work ended.

## v0.9.7 (2027-01-02)

- lith v0.6.4 and its backup module v0.3.17.
- The unit serves Caddy on the Unix socket `/run/tickit/tickit.sock`, not on `127.0.0.1:7105`, and gets its metrics listener from the new `tickit-metrics.socket`. It may reach no address, the host's loopback included, so a stolen deploy key can no longer reach Caddy's admin API; the replica's drop-in opens the S3 network and systemd-resolved's stub. Deploy the new binary before the units: docs/deploy.md has the steps for the host, and Caddy's user joins the group `tickit`.
- `tickit-deploy` asks `/healthz` on the socket, or on the port while the old unit runs, and stops the metrics socket with the unit before it restores a copy.
- An answer gets 30 s for each 64 KiB its client has to read, and at most `-streams` + 500 requests are open at once, 640 from one address.
- The 404 page no longer repeats the request's address in its login link, a stream takes at most 8 KiB of signals, and a HEAD on `/stream` ends at once.

## v0.9.6 (2027-01-01)

- The metrics listener gives a request 5 s to arrive and 30 s to be answered, and closes idle connections after 2 minutes; a `-tags pprof` binary has no limit on answers, for long profiles.
- The server reads at most 32 KB of a request's headers (431 beyond), not Go's 1 MB.
- A logout, a password change, an ended session, and a site admin's deactivation, erasure or new role end the account's open streams at once, not within 2 s.
- API and MCP: `update_page` takes `parent` and moves a page within its space; `append_to_page` puts a new month page "<name> YYYY-MM" under the page "<name>" when no parent is given.
- A page in the trash no longer holds its title: a new page can take it, and restoring the old one is refused while another page has it.

## v0.9.5 (2026-12-29)

- lith v0.6.3 and its backup module v0.3.16: tickit's log shows session, tab and row ids in view keys and stream ids as the first 8 hex digits of their SHA-256 (docs/deploy.md says how to search for one).
- The Caddy site block keeps a `@get`'s signals and a redirect's address out of the access log; copy it to the host.
- `task build` quotes the version it takes from the git tag.

## v0.9.4 (2026-12-29)

- Security fixes from a scan of the codebase, every high and medium finding:
  - Markup parsing is linear and refuses input over 200 KB. Quotes and lists nest at most 32 deep. Only the first 3 tables of contents and 20 issue lists of a page are filled.
  - Filter values are capped at 100 a field. A person saves at most 50 filters of 4 KB, and the header reads only their starred ones. Stored list views and the API's labels are bounded.
  - Plans of several issues, key changes (3 a day for a project's Admin) and status changes that rewrite many issues count as bulk edits. Board ranks are renumbered before they grow long. A project holds at most 50 open sprints. Moving an issue to another project needs the right to delete it there.
  - What moderators hid stays out of feeds, issue views and a space's trash, and moderators can hide pages in archived spaces and pages already in the trash.
  - Moving another person's page to another space needs the right to trash it. A page's versions hold at most 5 MB (500 MB on a private instance), and a page at most 500 inline comments.
  - The rollback in `tickit-deploy` and the manual restore no longer let root follow links in tickit's directory. Session ids are stored only as hashes (migration 114 clears the tables that held them, so display preferences reset once). JPEGs too costly to decode are refused before decoding. Guests share at most part of the hub's streams, and one address at most part of the demo's caps.

## v0.9.3 (2026-12-29)

- Fixes from a review of the last two weeks: an account an admin creates can set its first password; notifications, mentions and a page's linked issues no longer show what the reader may not see; without the demo a site admin's trash is an ordinary one and the demo's Hide and guest stats are gone.
- API and MCP: bold with a space at its edge stays bold, `upsert_issue` takes `description_replace`, `version`, `parent`, `assignee` and `estimate`, a retried write never runs twice, page titles and refs stay out of the log, and one address's failed uploads no longer block valid upload URLs.
- The board and lists survive a projection rebuild (migration 107); old project keys work in the issue list and search; a card can be dragged to an off-screen lane on a phone.
- The server listens at once with `-backup-bucket` and retries a failed first sync; the installed app shows the offline page on a proxy's 502.
- Phones: the issue page's title and fields use the full width, boxes have less padding, and the assignee, priority and other details fold under a Details toggle.
- `tickit account create` refuses a `-db` that does not exist unless given `-create`.
- lith v0.6.2 and its backup module v0.3.15: a form field keeps what was typed before the page's script ran, a start whose replica cannot restore a missing database stops with a clear error, and the Caddy site block keeps tab ids, page addresses and referrers out of the access log.

## v0.9.2 (2026-12-23)

- The project in an issue's breadcrumb links to the project instead of a page that is not there.

## v0.9.1 (2026-12-23)

- Won't Do: new projects get a grey Done status for issues closed without doing them, which a sprint's points leave out; any Done status can be marked so in the workflow settings (FR-157.10). Migration 106 runs at startup.
- `POST /api/v1/projects/{key}/statuses` adds a status to an existing project, idempotent by name (FR-157.11).

## v0.9.0 (2026-12-23)

- A done issue's key is struck through wherever it shows (FR-11.4).
- `serve -backup-bucket` replicates the database offsite with Litestream, restores it at a start without the file and test-restores it daily (NFR-73). `tickit restore -as-of` reads a locked bucket as it was before a time; docs/deploy.md has the setup and the drill.
- Long lists are bounded and read through indexes: the board's done column (the last 14 days) and 200 cards a column, the backlog, an issue's and a page's comments, page history, the issue list ("1000+"), search ("500+") and the page tree. Migrations 104 and 105 run at startup.
- The home page renders projects and spaces once for all readers with the same rights.

## v0.8.1 (2026-12-22)

- The API renames pages (`PUT` with `title`) and moves them to the trash (`DELETE`); MCP adds `update_page`, `delete_page` and `update_project`, so agents fix their own mistakes (FR-158.7 to FR-158.9, FR-159.5).
- Agents add screenshots to pages and issue descriptions: `upload_image` and `POST /api/v1/images/uploads` answer a one-time upload URL to `curl -T` the file to, and the markup that embeds it (FR-151.16). Migration 102 runs at startup.
- Dashboards, saved filters and an epic's children read through indexes, and a commit in the editor no longer reads the saved filters again. Migration 103 runs at startup.
- lith v0.6.0 (minify and prom with it): a stream replaced by a newer one ends cleanly, and a view many zstd streams watch is compressed once for all of them.

## v0.8.0 (2026-12-19)

- The API and MCP create projects, with a workflow of their own or copied from another project (`like`), and read and write wiki pages: get, create, and appends that need no version, under a parent page when they create one (FR-157.1, FR-158).
- Projects have a repository and issues a ref, unique per project; `upsert_issue` creates or updates the issue with a ref (FR-157.2 to FR-157.4).
- Issues name the agent session that owns them, filled in from the project's default (FR-157.7 to FR-157.9).
- Project categories group and filter the projects page (FR-159).
- A project's key can change; old keys keep resolving, and redirects to them answer 302 (FR-07).
- `serve -base-url` sets the public URL of the API's and MCP's links, `serve -mcp-instructions` adds an instance's own MCP instructions (FR-151.15, FR-157.6).
- tickit installs as an app, with an offline page (FR-160).
- Phones: the board, tables, tab rows and the home page fit the screen, and swipes scroll everywhere (NFR-56.2 to NFR-56.5).
- A linked issue the reader may not read no longer shows its key (NFR-01.2). The footer calls tickit a demo only on the demo.
- Migrations 098 to 101 run at startup.

## v0.7.0 (2026-12-18)

- `serve -demo` (`TICKIT_DEMO=1`) turns on the demo's parts together: guests, the seed and nightly reset, moderation, caps and the notice. Without it, every page needs a login and `-operator` names who runs the instance (DM-12, DM-14).
- Only a database marked as a demo's is seeded or reset; `tickit demo mark` and `unmark` set the mark (DM-13, migration 094).
- Upgrading the public demo needs a one-time runbook, in docs/deploy.md. An existing development database needs `tickit demo mark -db data/tickit.db`.
- `serve -api` serves a JSON API under `/api/v1/` and an MCP endpoint at `/mcp`, for LLM agents and scripts with personal tokens. It reads and changes issues, comments, links and activity as the token's person, with `If-Match`, idempotency keys and per-token limits, and is refused with `-demo` (FR-151, FR-154).
- Personal API tokens on `/account`: read or read and write, with an expiry, stored as a hash, revoked with the account (FR-153).
- docs/deploy.md describes a private instance; `go tool task dev-private` runs one locally.
- The smoke tests take the mode the host should run, `demo` or `private`.
- Markdown exports keep heading levels and indent nested list items correctly.

## v0.6.3 (2026-12-18)

- lith v0.5.13 (minify and prom with it) and modernc.org/sqlite v1.64.0.

## v0.6.2 (2026-12-15)

- Go 1.27.5, which fixes four vulnerabilities in the standard library.
- Starbase v0.13.0: the activity feeds' header keeps the focused row in view when scrolling by keyboard.

## v0.6.1 (2026-12-10)

- The dev tools' dependencies (air, task, templ) at their latest, Hugo v0.171.0 among them, which air's file watcher pulls in. The binary's own modules are unchanged.
- Starbase v0.12.1: Down on the page tree's last row no longer adds an empty "undefined" row.

## v0.6.0 (2026-12-01)

- lith v0.5.12 (minify and prom with it): `edge.Recover` drops more headers before its 500, and a notice can wait for a view's frame (`Hub.NotifyAfter`).
- Starbase v0.12.0: a single picker keeps its value in its field when it opens, the date pickers show and read "27 Nov 2026" themselves (`format="medium"`), and a toast's status light has a shape per kind; tickit's picker and date shims are gone.
- klauspost/compress v1.20.5, golang.org/x/net v0.63.0, x/oauth2 v0.38.0 and x/tools v0.53.0.
- The editor's prosemirror-inputrules 1.7.0 and prosemirror-schema-list 1.6.1 (a list item split in the middle keeps the attributes it is given), and puppeteer-core 25.19.0 for its tests. The ProseMirror core stays at lith-coedit v0.2.1's pins.
- CI: actions/setup-go v7.1.0 and govulncheck v1.10.0.
- Fixed: a change that failed on the server always ends its pending state with a notice, also for project settings, a sprint's start and a password change.
- Fixed: issue chips in descriptions and comments show a renamed or moved issue, a renamed status and a page's new title without a reload.
- Screen readers hear "Reconnecting", the new version and a problem line as they appear.
- docs/user-stories.md: 159 user stories mapped to the requirements, with a UX review of each (docs/ux-review.md) and a UI review of every component and form (docs/ui-review.md). The changes below come from them.
- New ways in: move an issue to another project, with its old key still opening it (FR-29); space settings with members and archive (FR-77); page templates of a space's own, "Save as template" (FR-92); a colour of one's own (FR-121); a page as Markdown (FR-152); "Create page" in the space sidebar; "Your account" in the person menu; the header's Filters as a menu of starred filters.
- Workflows: a status can be marked "needs attention", and the seed's Blocked is (migration 093). Start sprint asks for a goal and dates.
- The create dialog picks a parent and labels by search, and adding a project member searches everyone known.
- The issue panel shows its details first. The board's filters are labelled. The issue list shows four filters plus "More filters", active filters as chips, and the bulk bar only while something is selected. Project and space settings are split into tabs.
- Dates read "27 Nov 2026" everywhere, the date pickers included.
- The editor has one toolbar with an Insert menu and one save state, and its link popover searches pages. A restored version brings its title back.
- Moderation: Hide on pages and on issue and page comments asks a reason and is logged; moderators and site admins can read a hidden comment's text; page comments have "@" mentions.
- Chips, issue tables and the issue picker show an issue of a project the reader may not read as its key alone, marked restricted, and views of pages and descriptions render once per set of rights.
- An issue's history is a projection (migration 092) instead of a replay of its events on every render.
- A page that fails renders tickit's error page with a request id.
- Fixed: an archived project locked out its admins; dialogs opened with the focus on Close; a picker showed its placeholder when opened; the "@" picker ignored the keyboard; buttons named their item in Datastar's own `data-ref`, which broke deleting an issue comment; trashing a page gave no feedback; selects kept a refused value; rows that left a list took the focus with them; live regions that screen readers could not hear.
- lith-coedit v0.2.2: the editor resumes after a lifted pause with the commit it held.

## v0.5.1 (2026-11-19)

- lith v0.5.10: its Datastar build (1.0.5+starbase.846b62d) re-scopes a Rocket component once per frame instead of once per patched element, so a frame into a page full of live components (pickers, menus, the page tree) no longer stalls it.
- Starbase v0.11.2: the vendored components and the templ wrappers, made for that Datastar build.
- A pending state shows about 200 ms after the click, so a change answered within a tick no longer flashes: busy buttons, read-only fields, pickers, menus, cards and the editor's saving pixel. `aria-busy` and the read-only and disabled states are still set at once.
- Starbase v0.11.1: the vendored components and the templ wrappers; sb-select's chips have a 24 px remove target. Its `rev` and `pending` change nothing on tickit's pages: the issue's menus still show the server's value again on a refusal from the page, since a refusal brings no frame of the shared issue view.
- The old demo's archive was deleted on 2026-11-19.

## v0.5.0 (2026-11-17)

- The issue's status, priority and type menus are Starbase's sb-dropdown with rich items: pixel icons and lozenges, a "Move to" group over the workflow's next statuses, a pick shown pending at once, and the server's value back on a refusal or conflict.
- The activity feeds use sb-virtual-scroll's own feed keys (Page Down and Up, Ctrl+End and Ctrl+Home), step-aligned windows, a row height from a design token and an unknown total until the last window; feed.js keeps only "Newer activity".
- Every Starbase element is written through Starbase's typed templ wrappers. The vendored components and the wrappers come from one release, Starbase v0.10.0, and a test checks that they match. A page that renders a component it does not load logs an error.
- The saved filter's toast links to Filters.
- Fixed: opening a menu no longer overwrites the version it was opened at, which could drop a change that arrived in that moment.
- lith v0.5.9.

## v0.4.0 (2026-11-14)

- New in pages and descriptions: headings to level 6, text colours, panels, status lozenges, tables of contents, dates, collapsible sections and tables of up to 500 rows. The seeded pages use them.
- An "On this page" outline (Starbase's sb-toc) beside a page with four headings or more.
- Heading ids carry their document, so a description and its comments never repeat one.
- Page limits per instance: the demo keeps 200 KB and 2,000 blocks, a private instance (`-limits private`) takes 1 MB and 10,000 blocks.
- Groundwork for importing Jira and Confluence: the mapping of Atlassian Document Format to tickit's schema (prosemirror-go's `adf`) and `tickit-adfcheck`, which reports what a sample would lose.
- Datastar 1.0.5 from lith instead of a vendored copy; Starbase v0.9.0 components.
- ProseMirror transform 1.12.5, prosemirror-go v0.2.1 and lith-coedit v0.2.1: undoing a mark change (a `markSet` step) is no longer refused.
- Fixed: a page trashed while someone edited it no longer stops the co-editing log from folding for every page (migrations 089 and 090).
- The fuzz targets of the notification and staff actions are back, and every fuzzer checks that a refusal changes nothing.
- lith v0.5.4 to v0.5.8, Go 1.27.4 and every dependency at its latest; the weekly race detector run has the time it needs.

## v0.3.0 (2026-10-29)

- Image uploads in pages and descriptions, bulk edit of up to 100 issues, inline comments on selected text, a workflow per project with board columns, WIP limits and swimlanes, and issues made from and listed in pages.
- Starbase components across the app: pickers, date pickers, copy buttons, toasts, tabs, the page tree, the admin menu and virtual-scroll feeds.
- The page tree loads its branches as they open, and the sidebar is one element on every screen width.
- The document model and co-editing moved into their own modules, github.com/zweiundeins/prosemirror-go and github.com/zweiundeins/lith-coedit.
- Chips and comments of an editor are shared views, so a commit renders them once for all editors.
- Every action names its tab and op in the Tab-Id and Op-Id headers; rate limits and failed writes come as notices, and a page offers a reload after a deploy.
- lith v0.4.2 to v0.5.3.

## v0.2.0 (2026-10-20)

The rewrite on lith, deployed as the public demo at tickit.zweiundeins.gmbh in place of the first codebase.

- Projects, issues, boards, backlogs, sprints, lists with filters, search, dashboards and notifications.
- Spaces and pages with a page tree, versions and comments, co-edited live with carets.
- Presence, typing indicators and conflicts in words, in every tab at once.
- The public demo: guests with pseudonyms, a seeded company, a nightly reset, caps and moderation.
- A design system of its own, with pixel icons, light and dark.

## v0.1.0 (2026-10-12)

The first codebase, started from the northstar template: Go with an embedded NATS, CQRS and event sourcing, issues and projects with generated keys, user management with sessions and roles, notifications, and TLS with HTTP/2, HTTP/3 and brotli.
