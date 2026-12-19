# Changelog

tickit had no releases before v0.5.0. The versions below were tagged afterwards, on the commits where each stretch of work ended.

## Unreleased

- The API and MCP create projects: `POST /api/v1/projects` and `create_project` (FR-151.5, FR-154.3).
- A project made through the API takes its workflow, with statuses that need attention, or copies another project's with `like` (FR-157.1).
- Projects have a repository, set in the settings and found by `?repo=` (FR-157.2, migration 098).
- Issues have a ref, unique per project, filtered by `?ref=`; a ref with an empty, `.` or `..` part between slashes is refused (FR-157.3, migration 098).
- `PUT /api/v1/projects/{key}/issues/by-ref/{ref}` and `upsert_issue` create or update the issue with a ref (FR-157.4).
- `serve -base-url` (`TICKIT_BASE_URL`) sets the site's public URL for the links in MCP answers and the OpenAPI document, in place of the request's host (FR-151.15).
- `serve -mcp-instructions` appends an instance's own instructions to the MCP server's (FR-157.6).
- Project categories: site admins manage them, the projects page groups and filters by them, and the API and MCP read and set them (FR-159, migration 099).
- The API and MCP read and write wiki pages: spaces, pages by id or title, new pages, and appends that need no version, for a work log per project; an append that creates its page puts it under `parent`, a page by title or id, for a page per project and month (`list_spaces`, `get_page`, `create_page`, `append_to_page`; FR-158).
- A project's key changes in its settings or through `PATCH /api/v1/projects/{key}`; its issues take the new key and old keys keep resolving. Redirects to an issue or a project under its key now answer 302, not 301, so a key taken back cannot loop in a browser (FR-07, migration 100). A linked issue the reader may not read shows without its key on the issue, in its history and through the API and MCP, so a key change does not reveal where it went (NFR-01.2). An open editor shows a chip under its key now too.
- tickit installs as an app: a manifest with icons, a service worker that keeps the static files and shows an offline page, and safe-area insets for standalone mode (FR-160).
- Issues name the agent session that owns them, a project's default session fills it in, and the API, MCP and the issue list filter by it (FR-157.7 to FR-157.9, migration 101).
- Phones: board columns nearly the screen's width that snap, narrow empty columns, long columns that scroll under their head, cards that never outgrow their column; tables and tab rows that fit; the Issues tab keeps the project's head and tabs right under it, and its table fits the screen; activity entries wrap instead of cutting their issue chips; the home page's lists line up in columns; no more places on a phone where a swipe scrolls nothing, as at the end of a space's activity feed (NFR-56.2 to 56.5, FR-01.4).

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
