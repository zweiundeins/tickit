# Accessibility checks

This page records how tickit is checked against NFR-45 to NFR-51 and section 12 item 8 of the requirements, what the checks found on 20 October 2026, and what is still open. Run the checks again after a change to `internal/ui`, the stylesheets or the editor.

## axe on the pages of NFR-45

`TestAxe` in `e2e/a11y_test.go` seeds the demo, opens the home page, the WEB board, WEB-2, the issue list, the page "Deploy to production" in view and in edit, search for "checkout" and the home page with the notification panel open, and runs axe-core on each, in the dark and the light theme. A serious or critical violation fails the test; moderate and minor ones are logged.

```sh
mkdir -p /tmp/axe && npm install --prefix /tmp/axe axe-core@4
TICKIT_AXE=/tmp/axe/node_modules/axe-core/axe.min.js CHROME=/usr/bin/chromium LITH_CHROME_NO_SANDBOX=1 go test ./e2e -run TestAxe -v
```

Without `TICKIT_AXE` the test skips. axe is injected through DevTools, so the page's CSP stays as it is.

With axe-core 4.14.0 the eight pages have no serious or critical violation in either theme. The fixes that got them there:

- Task list checkboxes in pages and descriptions had no name; they are named "Done", as in the editor.
- The menus and values of an issue's side column were named "Assignee" or "Edit the due date" while they show "Yuki Tanaka" or "Oct 27". Their names now hold what they show, "Assignee: Yuki Tanaka" (WCAG 2.5.3).
- The editor's heading buttons show H1 to H3 and were named "Heading 1" to "Heading 3"; they are "Heading H1" to "Heading H3".
- The bell was named "Notifications" beside a visible count; its name is now "Notifications 3".
- The first-visit hint is a labelled landmark, the notification panel's head no second banner, and the editor's page has an h1.

The same run by hand over the other pages (backlog, projects, spaces, a space, history, trash, saved filters, login, privacy, 404, a project's activity, the create dialog, the issue panel, the card menu, the display menu, the person menu, the search suggestions and `/design`) found no serious or critical violation after two styleguide fixes.

## What axe still reports

- `heading-order` (moderate) on wiki pages: a document's first heading is an h3 under the page's h1 when the page starts with a level 2 heading. The heading levels are the author's.

## Keyboard walk

A keyboard-only walk with DevTools key events, at 1280 by 900:

- **Creating an issue.** Tab from the top of the board reaches the skip link, the header, the board's tabs, its filters and the cards in reading order. Enter on Create opens the dialog with the focus in Summary; Tab moves through every field to Cancel and Create, and the modal dialog keeps the page behind it inert. Enter on Create opens the new issue in the panel; Escape closes it and the focus returns to Create.
- **Moving a card.** Enter on a card's "…" opens its menu with the focus on the first column; the arrow keys move through the columns and Enter moves the card. The focus stays on the card's button. Escape closes the menu and returns the focus to the button.
- **Bulk edit in the issue list** (21 October 2026, `TestBulkStatusLive`). Space on a row's box selects the issue and the bar's count, a polite live region, says "1 issue selected"; the head's box selects the page. Enter on "Set priority" opens its menu with the focus on the first value, Down moves to the next, Enter sends it for the selection. What became of it is a status line under the bar, one line per refused issue; the refused ones stay selected. axe finds nothing new on the list with the boxes and the bar. A change that leaves nothing selected (all changed, or Clear selection) turns the bar's buttons disabled, and the focus goes to the page's box instead of the document; a change that keeps a selection leaves the focus on the button it came from, which is `aria-disabled` while the change is on its way. The outcome is in the bar's status line (22 October 2026, `TestBulkAssignByTyping`, `TestBulkStatusLive`; the backlog's bar likewise, `TestBacklogRank`).
- **Picking with Starbase's components** (21 October 2026, `e2e/pickers_test.go`). Tab into an issue's assignee and type "tom": the search is "tom" alone, not the name the picker showed, and the list opens on Tomasz Nowak; Down and Up move through it, Enter picks it and Escape closes the list without a change. The picker is a combobox named "Assignee" (its label is visually hidden beside the row's "Assignee"); "Assign to me" follows it in the tab order. The due date's field takes a typed date; Tab reaches its "Choose date" button, Enter opens the calendar on the date, the arrow keys, Page Up and Page Down move, Enter picks and Escape closes it. The list's Assignee and Reporter filters are the same picker, for several people, inside their popovers: the first Escape closes the list, the second the popover. "Copy link" is a button that says "Link copied" in a polite status beside itself.
- **The page tree and the row menus** (21 October 2026, `e2e/sbnav_test.go`). Tab into a space's page tree lands on the page shown, which is `aria-current="page"` with its branch open; Up, Down, Home and End move, Left and Right close and open a branch, and Enter follows the link. A frame keeps the branches the reader closed and the focus. The Move dialog's tree opens on where the page is, and Enter picks the place without closing the dialog. In admin, Enter on an account's "…" opens the one row menu on its first item, the role a radio item checked; Escape closes it and gives the focus back to the button. axe finds nothing serious with the menu or the Move dialog open.
- **An issue's priority and type** (16 November 2026, `e2e/issue_test.go`: `TestPriorityMenuConflict`). Each is a menu button named for what it shows ("Priority: High"), its rows `menuitemradio` with the current one `aria-checked`, each named by its text alone while its pixel icon is hidden. Enter, Space or Down opens the menu on its first row, Up on its last; Up, Down, Home, End and typed letters move, Enter picks, Escape closes it and gives the focus back to the button. A pick shows checked and pending at once; a refusal or a conflict puts the server's value back, and the conflict's notice beside the menu says what was not saved. axe finds nothing serious with the menu open (`TestAxe`, "issue, Priority open"). Before, these were tickit's own menus of `aria-pressed` buttons.
- **An issue's status** (16 November 2026, `e2e/issue_test.go`: `TestStatusMenuRefused`). A menu button named "Status: In Progress" that shows the status's lozenge. Enter opens it on its first row: the rows sit in a group named by its heading, "Move to", and the heading itself never takes the focus. Up from the first row wraps to the last, Down back, Home and End land on rows, and a typed "d" moves to Done. Each row is a `menuitemradio` named by the status's name, its lozenge hidden, the current one `aria-checked`. A pick shows checked and pending at once; a transition the workflow refuses ("Done can only follow In Review.") shows the refusal in a polite status beside the menu, which shows the server's status again. axe finds nothing serious with the menu open (`TestAxe`, "issue, Status open"). Before, it was tickit's own menu of `aria-pressed` buttons under a "Move to" paragraph.
- **Scrolling a feed** (16 November 2026, `e2e/feed_test.go`: `TestHomeFeedScrolls`). The home page's feed is `role="feed"` with its entries as articles that carry their place (`aria-setsize="-1"` while the length is unknown). Page Down and Page Up move the focus entry by entry, also into windows still on their way; Ctrl+End moves it to the first Tab stop after the feed and Ctrl+Home to the last one before it. Entries that arrive above keep the focused entry where it is drawn, and "Newer activity" leads back to the newest.
- **Editing a page.** E on a page opens the editor (the key the Edit button shows did nothing before this check). The title field takes the focus, Tab reaches the insert buttons, the toolbar as one tab stop and the document.

- **Removing a row** (30 November 2026, `e2e/rows_test.go`: `TestRowsLeaveWithFocus`, `TestFilterRowsLeaveWithFocus`). A row the person removes from a list on a page that stays (a project's members and components, its statuses and board columns, saved filters, open reports, the trash, a page's and an issue's labels) leaves with the focus on the same control of the next row, else the previous, else the list's add field or heading, also after a confirm or a dialog, which gets to close first; "Alpha removed." goes into `#rows-live`, a polite live region on every page, empty from the start (`tkRows` in `static/ops.js`, `views.RowAttrs`). Rows carry ids, so a frame removes the right one. Removing a component keeps what the add form holds.
- **Selects that save themselves** (30 November 2026, `TestRowsLeaveWithFocus`). A member's role and a status's category and column show the stored value again after a refused, failed or dropped change (`views.Revert`); a role's outcome ("Saved." or its refusal) has a slot of its own under the members, not the add form's.

- **Names of icon-only row buttons and the sidebar** (30 November 2026, `TestBellLive`, `TestSidebarAndCreatePage`, `e2e/axname_test.go`'s `axName`, which reads the name from Chromium's accessibility tree). A notification's Mark read and Dismiss are named for it ("Dismiss: Quick Seal moved WEB-4 to In Review", `ui.ButtonProps.Name`), their tooltips still "Mark read" and "Dismiss"; Dismiss all asks first in the confirm dialog, which opens on Cancel. The bell is "Notifications", or "Notifications 1" with one unread. The sidebar's button is "Hide sidebar", and "Show sidebar" once the sidebar is collapsed to its icons (before, its only text was hidden then, which left it without a name).
- **The editor's toolbar menus** (1 December 2026, `TestEditorToolbar`). H4+, Text colour and Insert follow the ARIA menu pattern: Down or Enter on the button opens the menu on the current or first item, Up, Down, Home and End move, Enter or Space picks, Escape returns to the button and Tab closes it. Each menu button is one stop of the toolbar's arrow keys; colours and headings are `menuitemradio` with `aria-checked`, the panel group a `role=group` of `aria-pressed` buttons. axe is clean on the editor page in both themes.
- **Refusals at their field** (1 December 2026, `e2e/account_test.go`, `e2e/admin_test.go`, `TestLogin`). Login, the account page, the name field, the new account form and the report dialog are `novalidate`: a refusal arrives in the field's polite region in tickit's words and the focus moves to the field at fault. Moderation's and the account page's row buttons name their item ("Delete the comment on WEB-3", the visible label first).
- **Links in pages** (30 November 2026, `TestLinkHostOnFocus`). A link's host shows beside it on keyboard focus and while a finger presses it, as on hover.
- **Tracker pages after the UI review** (1 December 2026). The issue panel opens on its title, the key, and reads the status, then the details, then the description (`TestIssueDetailsFirst`); a phone's issue page has the same order. The board's filter faces and type icons are groups named by their visible labels "Assignee" and "Type" (`TestBoardFilterLabels`). The issue list's filter buttons open one popover on their own section, with `aria-expanded` on the button that opened it; a chip's button is named "Remove the filter Status: To Do" and hands the focus to the next chip, else the search (`TestListFilterChips`). The bulk bar and the backlog's bar are hidden until a row is selected, and say the count through a polite region that is on the page from the start; when they hide with the focus in them, the focus goes to the page's box or the first moved row's box (`TestBulkStatusLive`, `TestBacklogRank`). A project's and a space's settings are sb-tabs with the arrow keys of the tab pattern; the tab is in the address's fragment (`TestSettingsTabs`). The date pickers show and take "27 Nov 2026" (`TestDueDateFormat`). axe finds nothing serious on these pages in either theme (`TestAxe`).

Every focused control shows the 2px ring, except the editor's title, which shows a 2px line under it, and the document, which shows a bar beside it.

## Live regions

A live region is on the page from the start, empty, and its text changes (lith v0.5.12): one shown with its text, by `hidden`, `data-show` or `display: none` on it or around it, or inserted by a frame with its text inside, is often silent. Since 30 November 2026 every region follows it: the outcome lines of the board, the backlog, the bulk edit, the workflow, the create dialogs and the sprint dialogs are on the page and only their text changes (an empty `.tk-outcome` takes no room, an empty `.tk-bd__reason` and `.wk-problem` are out of sight, never `display: none`); an issue field's refusal, conflict and failure, the create dialog's, the board's problem, the editors' stopped notices and the demo's reset alert show as before, without a role, and say their text through a visually hidden region beside them (`aria-hidden` on the shown text, so a screen reader reads it once). A card's note (`ui.Outcome` with `Static`) has no role, and the editors' save status ("Saving", "Saved") none either: it would speak at every keystroke, and a stop says itself. `TestLiveRegionsOnThePage` (`internal/web`) loads every page of the seeded demo as a site admin and reads the first frames of their views: it fails on a region hidden by something whose `data-show` or `data-attr:hidden` reads the signals its text comes from (or that a script shows, or that holds its text from the start), and on a region a frame brings with text and an id the document lacked.

## Narrow screens and zoom

`TestNarrowPages` opens the same eight pages at 320 CSS pixels, 400 % of 1280, and fails when the page scrolls sideways. It needs no axe. A wider walk at 375 and 320 pixels also looked for content cut off by a clipping parent, which a page that does not scroll sideways can still have; the backlog, a page's linked issues, an issue's code blocks and comments, lane heads and tables were fixed. Tables and the board's lanes scroll inside their own region, as NFR-50 and NFR-56 allow.

## Reduced motion and forced colours

With `prefers-reduced-motion: reduce` no element on the board has a running transition or animation, and cards that others move jump to their place: the view transition's groups are covered too.

A pending state shows about 200 ms after the click (lith v0.5.10, 19 November 2026; docs/design-system.md, Principles), so an op answered within a tick never flashes. Only the look waits: `aria-busy`, `readonly`, `disabled`, `aria-disabled` and Starbase's `:state(pending)` are set at once, so assistive technology hears the control busy at once, and a busy button ignores clicks at once. Reduced motion keeps the wait (it shortens durations, not delays), and the walking pixel then stands still. In forced colours the dashed edges and outlines stay, since they are styles, not colours.

With `forced-colors: active` the board, an issue, a page and the issue list were checked by screenshot. Glyphs drawn as masks (types, priorities, status markers, faces, the card's "…", due dates) and page link icons vanished, since the system paints their fill in the canvas colour, and the task list's checkboxes lost their edges with their box shadows. They now keep their own colours or the text colour.

## Firefox and touch

On 20 October 2026 the whole e2e suite ran in Firefox 158.0.1 (Mozilla's linux-x86_64 tarball, headless, over WebDriver BiDi, without the content sandbox, which this machine's lack of user namespaces rules out):

```sh
LITH_BROWSER=firefox FIREFOX=/path/to/firefox/firefox LITH_FIREFOX_NO_SANDBOX=1 go test ./e2e
```

Every test that runs without a setting passed, `TestCoEditing` included (5 editors, keystroke to the others p50 63 ms, p95 100 ms), and so did `TestAxe` with `TICKIT_AXE` (no serious or critical finding; the same moderate heading-order note on a page as in Chromium). Firefox's driver had to learn five DevTools commands the tests send: `Input.insertText` (typed as key actions), `Network.getCookies` and `Network.setCookie` (BiDi's storage commands on the page's user context), `Network.setExtraHTTPHeaders` (`network.setExtraHeaders`), and `Emulation.setFocusEmulationEnabled`, which Firefox does not need. Two things are not covered in Firefox:

- `Emulation.setEmulatedMedia` has no BiDi counterpart, so `TestAxe` checks only the light theme in Firefox.
- `TestBoardTouchDrag` and `TestEditorTouch` skip: touch emulation (a coarse pointer, touch events) is a DevTools command that BiDi lacks.

Touch (NFR-56) is checked in Chromium with DevTools touch emulation, a 2x device and a coarse pointer:

- `TestBoardTouchDrag` (600 by 900 pixels): columns are at least 260 pixels wide in a board that scrolls sideways; a finger on a card's grip lifts it at once and drags it into the next column; the move is stored, so a second browser's board shows it; a finger on the card's title pans and moves nothing. A touch that lands while a view transition of the lanes runs (another viewer's card gliding in) is hit-tested on the board around them and pans instead of dragging, so the test waits for the card to be under the finger first.
- `TestEditorTouch` (390 by 844 pixels): a tap puts the caret in the page editor, typing and Enter work, the toolbar's "Bulleted list" makes a list, and the Link button's dialog takes an address by taps alone; the server's document has the list and the link.

## Not checked

- A screen reader. NFR-45.1 asks for a check with one; none ran here.
- WebKit (Safari, iOS) and real phones. The checks above ran in Chromium, the e2e suite also in Firefox (above); touch is emulated in Chromium only.
- Contrast is covered by `TestContrast` in `internal/web` and by axe's colour rules, not by eye.
