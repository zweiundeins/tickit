# Changelog

tickit had no releases before v0.5.0. The versions below were tagged afterwards, on the commits where each stretch of work ended.

## Unreleased

- tickit runs without the demo: `serve -demo` (`TICKIT_DEMO=1`) turns on guests, the seed, the nightly reset, moderation, reports, the word list, the caps and the demo notice together; without it every page needs a login, `-operator` names who runs the instance on the login and privacy pages, and the moderator role grants nothing (DM-12, DM-14). `-dev` only serves the static files as written: `go tool task dev` passes `-demo`, and `go tool task dev-private` serves a private instance with `-api` from `data/private.db`.
- A database records that it is a demo's (migration 094). Only a demo's database is seeded over or reset, and `serve -demo` refuses a database with content that is not one; `tickit demo mark` and `tickit demo unmark` change the mark of a stopped server's database (DM-13).
- Deploying this release to the public demo takes a one-time runbook (docs/deploy.md, "The release that brings `-demo`, once"): stop the server, take a copy with the old binary, run the new binary's `tickit demo mark` from a staging path (it migrates and marks), add `TICKIT_DEMO=1` to `/etc/tickit/tickit.env`, then `tickit-deploy`. `tickit-deploy` alone would start `serve -demo` on the unmarked database, which refuses it. Going back after the mark needs that copy. A development database from before needs `tickit demo mark -db data/tickit.db` too.
- `deploy/tickit.env.example` leaves both modes commented out, so a copy of it no longer turns an install into the demo. When the binary it puts back refuses a database migrated before the deploy, `tickit-deploy` says to restore a copy.
- docs/deploy.md has a section on a private instance: where it runs, its settings (`-operator`, `-limits private`, `-api`), the edits to the Caddy block and the monitoring files, the first admin, API tokens, a curl example and connecting an MCP client.
- `tickit account create -role moderator` refuses a database that is not a demo's, where the role grants nothing.
- `deploy/smoke-test.sh` and `deploy/security-smoke.sh` take the mode the host should run, `demo` or `private`, and fail when the site answers in the other.
- `serve -api` (`TICKIT_API`, refused with `-demo`) serves a JSON API under `/api/v1/` and an MCP endpoint at `/mcp` for personal tokens (FR-151, FR-154): projects, people, the issue list with cursors, issues with their comments and history, and the activity since a time; creating, changing, moving, commenting on and linking issues as the token's person, with `If-Match` on fields and the description, idempotency keys and limits per token; an OpenAPI document at `/api/v1/openapi.json`; and ten MCP tools on the same functions (MCP Go SDK v1.9.1). Migration 097 keeps the answers of idempotent writes for 24 hours.
- Personal API tokens (FR-153), with `-api`: an account lists, creates and revokes them on `/account`, read or read and write, for 30, 90 or 365 days or without expiry, at most 10; the new token shows once, with a copy button. A site admin revokes an account's every token on `/admin`; deactivating an account revokes them and erasing it deletes them. The database keeps their SHA-256 only (migration 095), and an address that sends bad tokens waits 15 minutes after 5.
- The API and MCP for an LLM agent (FR-151, FR-154): `GET /api/v1/me` and `whoami`; a project's sprints and components (`list_sprints`, `list_components`); the issue list's `parent` filter; `DELETE /api/v1/issues/{key}/links` and `unlink_issues`; `due` and `estimate` when creating an issue; `assignee: me` on create and update; type and priority in any case through MCP too. An issue holds its newest 10 comments and no history unless `comments` and `history` (0 to 50) ask for others. MCP answers hold markup only, a write tool answers the issue's key, summary, status, version and URL, and the tools have no output schemas, so `tools/list` is 10.8 KB with fourteen tools, down from 28 KB with ten.
- A description's Markdown keeps its headings' levels (a page's Markdown export still puts them one level under the page's title), and a list item's nested blocks are indented to the item's text, not by six spaces, which CommonMark read as code.
- `tracker.UpdateIssue` changes several fields and the description of an issue in one command, with per-field and description version checks.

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
