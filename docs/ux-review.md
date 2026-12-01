# Intuitiveness review of the user stories

Every story of docs/user-stories.md walked in the running app: v0.5.1 on a freshly seeded local server, headless Chromium, one browser context per person (guests, and staff logged in as moderator or site admin), two or three contexts for presence, conflicts, co-editing and notifications, at 1280 and 390 pixels. The question for each: does a first-time user find and finish it without help? Looked at: discoverability, labels, steps, feedback, error and conflict wording, keyboard path, phone width and empty states. Done on 30 November 2026; nothing in the code was changed. Fixes made since are marked in their rows with the commit.

**ok**: found and finished without help. **minor**: finished, with a stumble worth a small change. **problem**: not found, not finished, or misleading.

## Counts

159 stories: 87 ok, 60 minor, 12 problem.

| Area | Stories | ok | minor | problem |
| --- | --- | --- | --- | --- |
| Projects | 7 | 3 | 3 | 1 |
| Issues | 23 | 15 | 7 | 1 |
| Workflow settings | 4 | 1 | 3 | 0 |
| Board | 9 | 6 | 3 | 0 |
| Backlog and sprints | 5 | 3 | 2 | 0 |
| List and bulk | 8 | 5 | 2 | 1 |
| Filters | 3 | 2 | 1 | 0 |
| Search | 3 | 2 | 1 | 0 |
| Dashboards | 4 | 3 | 1 | 0 |
| Home and activity | 6 | 3 | 3 | 0 |
| Wiki spaces | 5 | 2 | 2 | 1 |
| Pages and the editor | 27 | 10 | 13 | 4 |
| Comments | 7 | 2 | 3 | 2 |
| Notifications | 6 | 5 | 1 | 0 |
| Presence, conflicts and live updates | 6 | 4 | 2 | 0 |
| Account and session | 10 | 7 | 2 | 1 |
| Moderation and admin | 15 | 7 | 8 | 0 |
| Demo | 7 | 6 | 1 | 0 |
| Across the app | 4 | 1 | 2 | 1 |

## Stories

| Story | Verdict | Why |
| --- | --- | --- |
| US-01 | ok | /projects lists key, name, lead and open count; an archived project shows last with an Archived lozenge. |
| US-02 | ok | A project opens on its board; Board, Backlog, Issues, Activity (and Settings for admins) are tabs under the name. |
| US-03 | minor | Fixed in `58bb38f`: the key is proposed from the name until the person types one. Before: Dialog explains key rules and refuses "The key WEB is taken." in place; no key is suggested from the name, so a first-timer stops at an empty Key field. |
| US-04 | ok | Details form under Settings, Save answers "Saved." beside it. |
| US-05 | problem | Fixed in `b4ab270`: the settings of an archived project stay open to its admins and site admins and hold Unarchive; its board hides the "+" buttons. Since `3d5e078` they show the whole page read-only, the members still manageable, as an archived space's. Before: Archiving takes effect without a confirm, then Settings says "Not for you" to the lead and to a site admin, so nobody can unarchive; the archived board still shows the "+" create buttons. |
| US-06 | minor | Fixed in `6d0112d`: the add picker searches every account and the day's guests on the server, the members left out. The tabs put the members' list, the role outcome and the add form together (`4ddd828`); who the picker offers is unchanged (a decision). Before: The person picker offers only people who acted in the project in the last day (in a new project: yourself); "Add a member" sits below Components, and the last-admin refusal appears there, far from the Remove button that caused it. |
| US-07 | minor | Fixed in `4ddd828`: the Components tab holds the list and its form. Before: Works with Enter and says "Saved.", but the list (Components) and its form (Add a component) are split by "Add a member". |
| US-08 | minor | Fixed in `9c4e300`: the parent is a picker of the project's valid parents and labels a picker of its labels that takes a new one, both searched on the server; a refusal goes once its field changes (FR-10.4). Enter in a one-line field creates, hinted under the summary; the parent's example uses the project's key (`58bb38f`). A refusal stays until the next try by FR-10.4; parent stays a typed key. Before: Create opens with the project chosen and focus in Summary, the new issue opens in the panel; plain Enter does nothing (only Ctrl+Enter, not hinted), a refusal stays while you type, and Parent is a free-text key with the placeholder "WEB-3" in any project. |
| US-09 | ok | The column "+" opens the same dialog saying "Goes into the column In Review."; the "+" is icon-only with a tooltip. |
| US-10 | ok | /web-12 opens WEB-12; /WEB-999 says "No issue WEB-999" with a search box filled with the key. |
| US-11 | minor | Fixed: the details come before the comments (`117ccbd`), the link field no longer suggests WEB-12, the due date reads "20 Nov 2026" (`3c70f62`). Before: Everything is there with names and faces; at 390 px the details column falls below all comments, the link field suggests "WEB-12" even on WEB-12, and the due date field reads mm/dd/yyyy while the page says "Nov 20". |
| US-12 | ok | A row or card opens the panel at the issue's URL; Escape returns to the list with its filter and focus on the row's link. |
| US-13 | ok | Pencil opens the field, Enter saves, an empty summary is refused in words with the text kept. |
| US-14 | minor | "Saved" shows once on a page since `d9aa676`; Edit puts the focus in the description's text since `58bb38f`. Before: Edit opens the rich editor but leaves focus on the page, "Saved" shows twice (above and below the editor), and the create dialog and comment box use Markdown-like markup instead. |
| US-15 | ok | Status menu named "Status: To Do", typed letters jump, pick shows at once. |
| US-16 | ok | Picker searches names, "Assign to me" one click, × clears. |
| US-17 | ok | Menu with icon and name; typed letter and Enter work. |
| US-18 | ok | Epic to Story refused beside the menu: "Move the 7 child issues first.", menu shows Epic again. |
| US-19 | ok | Epic page lists children with status and "1 of 7 done". |
| US-20 | minor | The open field showing "No epic" is fixed in `a8c9944` (a single picker keeps its value, selected, when it opens). Before: Epic picker lists the project's epics with keys; while open its field shows "No epic" even when one is set, and a subtask's parent is a chip with no way to change it. |
| US-21 | ok | "Add subtask" field on the parent, Enter creates WLK-3 with "0 of 1 done". |
| US-22 | ok | Type, key or summary with suggestions, Link; "An issue cannot link to itself."; the other issue shows "is blocked by" live; × removes. |
| US-23 | ok | Add a label with Enter; the label links to /issues?label=walk. |
| US-24 | minor | Fixed in `58bb38f`: the menu stays open after a pick. Before: "Components: None" menu works by mouse and keyboard but closes after each pick, so two components need two trips. |
| US-25 | minor | Fixed in `3c70f62`: the field reads "20 Nov 2026" and takes a date typed so. Before: Date picker works and overdue shows icon and word; the field's mm/dd/yyyy order is American while every date on the page is "Nov 20" or "30 Nov 2026". |
| US-26 | ok | "None, edit" turns into a number field; the estimate placeholder "2h 30m" shows the format. |
| US-27 | ok | "Watch" becomes "Watching 2" and the Watchers row lists faces and names. |
| US-28 | minor | Fixed: the open page turns its controls read-only when the issue is deleted (`58bb38f`), the 410 page offers search (`8bbfd7c`). Before: "More actions, Delete issue" with a clear confirm; the open page then shows "This issue was deleted" but keeps every edit control live, and the 410 page offers only the home page, not the search box the 404 has. |
| US-29 | problem | Fixed in `15e5138`: "Move to project…" in "More actions" opens a dialog that asks for a status only when the target's workflow lacks the issue's. Before: No way in: "More actions" holds Link issue, Link page, Report issue and Delete issue; nothing moves an issue to another project (FR-29). |
| US-30 | ok | Copy icon beside the key, named "Copy link", says it copied. |
| US-31 | minor | Fixed in `4ddd828`: settings in tabs, a named "Rules" button, buttons that say status or column. Before: Rename dialog is clear; the rest is one dense table of selects and icon buttons where a funnel means "may follow", and status and column buttons share names ("Remove Blocked" twice). |
| US-32 | minor | Fixed in `4ddd828`: the removal offers the statuses of the same column first, marks those not on the board. Before: Remove asks where the issues go, but preselects Backlog, which is not on the board, so the issue silently leaves the board. |
| US-33 | minor | Focus on Close fixed in `3a04cf6`; unticking "Any status" unticks every status since `4ddd828`. Before: Unticking "Any status" leaves every status ticked: restricting Done to one status takes five more unticks; focus starts on Close. |
| US-34 | ok | "Edit column" takes a name and a WIP limit ("Empty or 0: no limit"); the board shows "Limit 1". |
| US-35 | ok | Columns with counts; cards show type, key, summary, priority, assignee, labels, due, epic and points. |
| US-36 | ok | Real mouse drag in a second browser moved the card, and the first browser's board showed it within a second. |
| US-37 | ok | "…" opens "Move or open", lists columns with the current one disabled and forbidden ones hidden; arrows and Enter move, focus stays on the card's button. |
| US-38 | minor | Fixed in `7638568`: the filter faces sit under "Assignee", the presence row at the head's end. Before: Not walked with a finger (TestBoardTouchDrag covers it); at 390 px the assignee filter faces and the presence faces sit in two rows that look alike. |
| US-39 | ok | Drag to a forbidden column: card shakes back and "Done can only follow Code review." appears under it. |
| US-40 | minor | Fixed in `7638568`: labelled groups, the presence row apart, "Saved filters". Before: Faces, "Only my issues", types, Labels and Filters work and go into the URL; filter faces look like presence faces, and the board's "Filters" button has the same name as the header's Filters link. |
| US-41 | minor | Fixed in `7638568`: the button reads "Swimlanes: By epic". Before: Swimlanes menu (None, By epic, By assignee) works; the button never shows which grouping is on. |
| US-42 | ok | Moves from another browser arrive within a second, with a glide. |
| US-43 | ok | Not timed by hand; the refusal text "<name> moved WEB-12 to In Review first." is proved by internal/web/board_test.go and e2e. |
| US-44 | ok | Dragging a backlog row to the top reorders it for everyone at once. |
| US-45 | ok | Checkboxes, "2 selected", Move to sprint, "2 issues moved."; focus stays on the first box. |
| US-46 | ok | Dialog with name, goal and optional dates; the empty sprint says "Drag issues here, or check them and choose Move to sprint." |
| US-47 | minor | Fixed in `2996bbb` and `8ddf43c`: "Start sprint" opens a dialog with the goal and the dates, today and 14 days on, written "1 Dec 2026", and refuses an end before the start beside it. Before: "Start sprint" starts at once with no dialog (14 days by default); the board header then shows days left and points. |
| US-48 | minor | Fixed in `58bb38f`: the board says "Sprint 8 is complete. Its open issues went to the backlog." Before: Complete dialog asks where open issues go; afterwards the header just vanishes with no word of what happened. |
| US-49 | minor | Fixed in `1582edd`: the reopened search shows as a chip with the other active filters. Before: 25 per page with "Page 1 of 6 · 145 issues"; /issues silently reopens with the tab's last search ("checkout"), which reads as a broken list. |
| US-50 | ok | Each filter is a popover of model values; the button shows a count ("Status 1"); Clear resets. |
| US-51 | ok | Typing "web-12" leaves only WEB-12; updates as you type. |
| US-52 | minor | Fixed in `1582edd`: the first click on Priority puts Critical first. Before: Header buttons with aria-sort; the first click on Priority puts Low first, where people expect Critical. |
| US-53 | ok | The URL holds filter and sort; Back restored the earlier sort; a pasted link shows the same list. |
| US-54 | ok | Bulk Set status lists per issue: "WLK-4: Done can only follow Code review." |
| US-55 | problem | Not a missing way in: Delete shows in the bulk bar to those who may delete issues somewhere, which the walk's guest was not; a browser test covers it since `23abfbe`. Before: No way in: the bulk bar has Set status, Assign, Set priority, Labels, Set sprint, Clear selection, no Delete (FR-58.1). |
| US-56 | ok | "Export CSV" downloads the current filter and sort as issues.csv. |
| US-57 | ok | "Save filter" dialog, toast "Saved. It is in Filters now." with Open Filters. |
| US-58 | minor | Fixed in `aa62c6d`: the header's Filters is a menu of the person's starred filters and All filters. Before: Star works on /filters, but the header "Filters" is a plain link, not the menu of starred filters; the board's Filters menu lists them. |
| US-59 | ok | Rename and Delete show only on your own rows; delete confirms and says lists keep working. |
| US-60 | ok | Suggestions show issues and pages while typing, with "Every result for ..." at the end; Ctrl K is hinted in the box. |
| US-61 | minor | Fixed in `93e9de1`: the filters offer only the projects, spaces, labels and people the results have, and keep a chosen one. Checked again on the seed: "checkout" offers 8 of the 28 labels; with six people, all of whom are on its results, the person filter lists them all, which read as "everything". Since `032c5ac` each value shows how many results have it. Before: Tabs All, Issues 3, Pages 7, highlighted snippets; the facet column lists every project, space, all 29 labels and every person, not only those with matches. |
| US-62 | ok | "web-12" and a page title rank first; Enter in the header goes to results, not straight to the issue. |
| US-63 | ok | Name field and Create on /dashboards, lands on the new dashboard. |
| US-64 | minor | Fixed in `cc99d27`: "Pick a project." shows under the project picker, and the owner is told to add the first gadget above. The picker still appears once a kind needs it. Before: The project picker appears only after a kind is chosen, "Pick a project." shows under the kind select instead of the picker, and the empty state tells the owner "Its owner adds gadgets". |
| US-65 | ok | Rename and Delete sit on the dashboard (inside the Add a gadget box). |
| US-66 | ok | Moving a card in another browser changed the "by status" gadget at once. |
| US-67 | ok | Home has projects, spaces, the notice, the two-window hint and an activity feed. |
| US-68 | ok | Assigned, due this week, overdue counts and lists of recently edited and viewed. |
| US-69 | ok | Project Activity tab lists creates and moves with who and when, newest first. |
| US-70 | minor | Fixed in `58bb38f`: Activity is newest first, as History. Before: Both tabs work, but History is newest first and Activity oldest first. |
| US-71 | minor | Fixed in `97d6c06`: the slider sits at the top of the History tab, and above an old version while one shows, with the focus kept on it. Before: The version slider exists only after picking History, and then appears at the top of the page far from the tab; the old version is clearly marked with "Now" to return. |
| US-72 | minor | Fixed in `e486742` for activity feeds, a page's byline and its comments, and in `58bb38f` on an issue (reporter, comments, history, activity): names link to the person's page. Before: Person pages exist (/people/s-yuki), but names on issues, comments, feeds and lists are not links; only mentions, a dashboard byline and search facets lead there. |
| US-73 | ok | Spaces are cards with key, description and page count; a space opens on its home page with the tree beside it. |
| US-74 | minor | Focus on Close fixed in `3a04cf6`. Before: Dialog says "You become its admin"; a taken key is refused in place ("The key ENG is taken."). But the focus starts on Close, not Name, and the key is not suggested from the name. The key is proposed from the name in `0c2a364` (initials, or a one-word name's first four letters) until the person types one. |
| US-75 | problem | Fixed in `415fce7`: Settings in the space's sidebar for its Admins, with name, description, members and archive; an archived space's Admins keep it. Before: No way in: no settings, archive or members page for a space; `wiki.EditSpace` and `wiki.ArchiveSpace` have no route. |
| US-76 | minor | Fixed in `45662b0`: the button says "Hide sidebar", and "Show sidebar" once collapsed. Before: The tree highlights the page and opens its branch; Tab reaches it after the presence faces. The sidebar's "Collapse" button sits right under the tree, so it reads as "collapse the tree", but it hides the sidebar. |
| US-77 | ok | "Overview" is the space's home page with "Recent activity in Walk Notes" at its foot; on a new space it shows the creation. |
| US-78 | ok | Breadcrumbs, byline with version link, labels, live chips, linked issues and comments, all in reading order; at 390 px the tree moves into the menu. |
| US-79 | minor | Focus on Close fixed in `3a04cf6`. Before: "Create child page" leads to a dialog with a template select, and Enter lands in the editor with the template filled. The dialog title does not say under which page, the focus starts on Close, and there is no "Create page" in the sidebar or header. FR-92's "create a template from a page" has no control. Fixed in `446c51f`: "Save as template" among a page's actions for the space's Admin; the dialog offers the space's own templates. The dialog says "It goes under <page>." since `66247f0`. Fixed in `f0d6638`: Create page in the space's sidebar opens the same dialog, under the page in view or at the top level on the space's home, for members, never in an archived space. |
| US-80 | ok | Since `d9aa676` the toolbar is one row with a named Insert menu; inserts have names. Before: Toolbar buttons are named with shortcuts (aria-keyshortcuts); "## " and "- " work as typed; "Saved" shows top and bottom. Icon buttons have no visible text, only tooltips. |
| US-81 | ok | The table button inserts a 3 by 3 table; Row above, Row below, Delete row, Column left and right and Header row appear as worded buttons while the caret is in it. |
| US-82 | problem | Fixed in `2a54c71`: the thumbnails sit in rows of their own height and each image is named by its title. Before: The image library dialog draws its thumbnails on top of each other (rows shorter than the images), and its "Upload an image" and Cancel buttons are unstyled browser buttons; the thumbnails have empty alt text. |
| US-83 | minor | Fixed in `d9aa676`: "Upload an image" comes first in the library. Before: "Upload an image" sits at the foot of the broken library dialog, so it is hard to find; the upload itself was not walked (needs a file chooser). |
| US-84 | minor | Fixed in `5853776`: Down moves from the search into the results, Enter inserts. Before: INSERT Issue, Mention and Page link are visible above the toolbar; the issue search works, but Enter or Down in its search box does nothing; the result must be reached with Tab. |
| US-85 | minor | Fixed in `d9aa676`: the Insert menu says that a pasted issue key becomes a chip. Before: Not walked by hand (needs a clipboard); editor/test covers HTML paste and key to chip. Nothing in the UI tells the person that pasting a key makes a chip. |
| US-86 | ok | A second guest's typing shows within a second with a named caret; both faces carry a pencil in the presence row; "Saving" and "Saved" are clear. |
| US-87 | minor | Fixed in `d106b83`: the refusal names the existing page's title. Before: A taken title is refused under the title and the typed text stays; the message echoes the person's casing ("A page titled "walk MEETING" exists") instead of the existing title. |
| US-88 | ok | "Save version" opens a small dialog with an optional message and says "Versions are also saved a minute after the last edit."; afterwards "Saved as a new version." |
| US-89 | ok | History lists versions with editors, time and message; an old version says "This is an old version" with "Go to the current version" and a labelled slider. |
| US-90 | minor | Fixed in `0f984c7`: the columns are headed "Compare from" and "to", and a line beside Compare says which two versions it compares. Before: Compare works and explains "Added text is underlined, removed text struck out", but picking versions is a grid of unlabelled From and To radio columns; the defaults (previous against current) help. |
| US-91 | minor | Fixed in `4e006f9`: the restore brings the version's title back in the same command, and the version page and its question say so. Before: "Restore this version" asks first and the open editor shows the old body at once; the restored page keeps its newer title, which the version page showed differently. |
| US-92 | minor | Fixed in `2f28d9a`: a space's top is "Top level of <space>". Before: The Move dialog's tree lists every space as "Name (top)" with the space's home page as a child of the same name, which is confusing; drag in the tree not tried. |
| US-93 | problem | Fixed in `67b9209`: the tab goes to the parent page (or the space's home), which says the page is in the trash, with the focus on the notice and "Open trash". Before: After "Move to the trash" the tab that did it keeps showing the page with "Move to trash" and no message until a reload (the editing tab of another person is told at once). The trash list and Restore work for the space's admin. |
| US-94 | minor | Fixed in `0b65022`: the field suggests the labels the space uses. Before: Typing a label and Enter adds it; the label page lists pages and issues. No suggestions of existing labels while typing. |
| US-95 | minor | Fixed in `7e54af4`: the button says Watching while the viewer watches, with the count of watchers. Before: Watch toggles (aria-pressed) but the button text stays "Watch" and the page shows no watcher count, unlike an issue's "Watching 1". |
| US-96 | problem | Fixed in `c115a76`: the block has Saved filter, Rows, Project, Status, Assignee and Words fields, the query string or a list's address under one fold, and a table whose head lines up and scrolls on a phone. Before: "Issue list" inserts a block whose free filter is a URL query ("status=todo&project=WEB"), which nobody guesses; its table head does not line up with its columns. The saved filter select works. |
| US-97 | ok | Selecting text offers "Comment" and "Create issue"; the dialog fills the summary, and afterwards the chip replaces the text with "Created APP-46, linked to this page." |
| US-98 | ok | "Link a page" on an issue searches by title; the page shows the issue under "Linked issues" at once. |
| US-99 | ok | The issue's Pages section says "mentions it" or "linked" per page, with its space. |
| US-100 | ok | "Linked from" lists the pages with their space. |
| US-101 | problem | Fixed in `966dd98`: "Download Markdown" among a page's actions. Before: No way in: no Markdown export on a page and no route; only `docnodes.Markdown` exists. |
| US-102 | minor | Not walked (the server is shared); e2e/editor_reconnect_test.go covers it. |
| US-103 | minor | Fixed in `0d99399`: with nothing unsaved the notice says the changes are saved and offers no copy. Before: The other editor got "This page was moved to the trash or deleted. Your last changes were not saved." with "Copy my text"; it says so even when every change was saved. The issue description's notice does the same since `6b5f572`. |
| US-104 | minor | Fixed in `0d99399`: after the unblock the editor resumes without a reload (the editor view now checks the block and renders again on Unblock). Before: Paused while typing: "Changes from this browser are paused. Your text stays in this tab only. Copy my text" at the editor. After the unblock the editor stays "Not saved" until a reload. Rate limit at the editor not tried. The issue description's editor resumes too (`d066d59`), tested since `afa6631`. |
| US-105 | ok | Issue comment appears for the other viewer within a second; the hint under the box lists the markup and "Ctrl Enter sends". |
| US-106 | ok | "Quiet Lynx is typing" shows under the other viewer's comments; draft across a reconnect not walked. |
| US-107 | minor | Focus on Close fixed in `3a04cf6`. Before: Edit opens a dialog with the text (focus on Close again), "edited" shows; Delete asks and leaves "Comment deleted.". |
| US-108 | problem | Fixed in `04f199c`: a moderator's Hide asks for a reason and goes into the moderation log, as on the moderation page (issue comments too, `dadd945`); moderators and site admins open the hidden text in their own tab (`44ba302`). Before: A moderator's "Hide" on a page comment acts at once, asks for no reason, and goes neither into the moderation log nor the security log; the moderator then sees only "A moderator hid this comment." and cannot read what was hidden. |
| US-109 | problem | The keyboard is fixed in `5853776` (Down, Up, Enter, Escape); page comments have the same list since `c0f3fbc`. Before: Page comments have no mention picker at all; on issues the picker opens on "@", but only a mouse click picks (Enter adds a new line, Down does nothing), and a guest appears only after acting in that project. |
| US-110 | minor | Fixed in `3b1db4e`: Ctrl Enter sends a page comment and the box says so (page comments take plain text and @ mentions, no markup). Before: Reply shows "Replying to Quiet Lynx" with Cancel; the page's comment box has no markup hint and no "Ctrl Enter sends" like the issue's. |
| US-111 | minor | Fixed in `4890a01`: from a 58rem column, 1280 px included, the comments sit beside the text. Before: Select text, "Comment", type, done; the highlight and Resolve work live, "Resolved (1)" keeps it. The thread sits under the page, not beside the text. |
| US-112 | ok | Bell badge, "(2)" in the title, panel with actor, quote and time, click opens the issue and marks its notifications read. |
| US-113 | ok | "Quiet Lynx assigned OPS-46 to you" arrives live. |
| US-114 | ok | "Quiet Lynx mentioned you in OPS-46" with the sentence. |
| US-115 | ok | A comment on an issue the guest commented on notifies "commented on OPS-46" with the quote. |
| US-116 | ok | A page comment notifies the page's creator ("commented on Walk retro two"). |
| US-117 | minor | Fixed in `3861087`: Dismiss all asks first, and the row buttons name their notification. Before: Mark read and Dismiss per row and for all; "Dismiss all" acts without a confirm or undo; row buttons say "Mark read" and "Dismiss" without naming the row. |
| US-118 | minor | Fixed: presence rows carry a "Here now" caption (`58bb38f`). Before: Faces show on issues, pages and the tree; names only on hover or focus, and the row has no visible caption. Away not walked (5 minutes idle). |
| US-119 | ok | "Quiet Lynx is editing the description" shows at the field while they type and goes after 5 s. |
| US-120 | ok | "Quiet Lynx changed the priority to High 1 second ago. Your Critical was not saved." with "Use Critical anyway", beside the menu. |
| US-121 | ok | Rate-limited and refused actions keep the input and say why near the control; a network failure not walked. |
| US-122 | ok | Comments, descriptions, notifications and the tree updated in other tabs without reload while a box kept its typed text. |
| US-123 | minor | Not walked (restarting the shared server would cut the other walk); e2e covers it. |
| US-124 | ok | Every new context is a new guest with a pseudonym and face; the hint "Open this page in a private window" says how to try it. |
| US-125 | minor | The login's "Email or password is wrong." names both fields, so it is the form's message since `599d4ff`, not the password field's. The colour is fixed in `fed1c13` and `e2ccfe9`: seven named colours in the person menu, shown at once in the person's own header and other people's pages. Before: The name is in the person menu and saves with "Saved. Pages show it from their next load.", so open tabs keep the old name; no colour choice (FR-121 asks for one); a too short name gets only the browser's native bubble. The name field holds the name as its value and refuses a short one in tickit's words since `823e240`. |
| US-126 | ok | Fixed in `f89d19b`: the corners are "Square" and "Rounded". Before: The sun icon opens Theme, Corners and Density; each applies at once. "Corners: 8-bit, Smooth" is jargon for style. |
| US-127 | ok | The login page says who logs in; a wrong password says "Email or password is wrong." and clears the password; then it lands on `next`. |
| US-128 | ok | "Log out" in the person menu; the browser continues as a new guest. |
| US-129 | ok | By design (24 h); not walkable; nothing to find. |
| US-130 | problem | The link is fixed in `fed1c13`: "Your account" in the person menu of an account. Before: Nothing links to /account: the person menu has only the name and Log out. On the page, refusals sit under the form, not at the field, and a successful change clears the fields with no message. Since `26c34f4` refusals sit at their field and a change says "Your password is changed. Your other sessions ended." |
| US-131 | minor | Fixed in `26c34f4`: the list is live, this browser is marked, End asks first and names the browser. Before: Same missing link; the list does not update live (a new login shows only after reload); "End" ends the other session at once, no confirm, both rows read "Chrome on Linux". |
| US-132 | ok | Not built by decision (Q14, Q16); /register and /forgot-password are 404 and the login page says only staff log in. |
| US-133 | ok | The privacy page is plain and complete, linked from the notice and the footer. |
| US-134 | minor | Fixed in `0d1a9a2`: page and inline comments are in the queue, and each action asks its own reason. Before: Newest content with one-click Hide, live reports on top; but page comments and inline comments are missing from the list, and the reason field keeps its text after the action it was for. |
| US-135 | minor | Fixed in `265871b`: a page has Hide for moderators, which asks the reason, moves the page to the trash through moderation (in the log with the reason) and sends the tab to its parent as Move to trash does; the log and the trash restore it. Before: Hide, Restore and Delete (icon) work from the list with labels; in place, a page has only "Move to trash" for a moderator, no Hide. |
| US-136 | minor | Fixed in `0d1a9a2`: a block asks first, with its reason. Before: The lock icon blocks at once without confirm, though it pauses a whole address for 24 h; "Paused guests" lists it with Unblock. |
| US-137 | minor | Fixed in `0d1a9a2`: new entries name the thing ("hide comment: WEB-3: …"). Before: The reason goes into the log from the moderation page; the security log shows moderation as "hide comment 01a22e09-..." with a raw id. |
| US-138 | minor | Fixed in `f2382cd` and `1262f52`: the title says what is reported, Cancel, and once sent the thanks with one Close. Before: "Report" on content opens "Report this" (not saying what); after "Thank you. A moderator will look at it." the dialog stays open with Report still active, and it has two "Close" buttons. |
| US-139 | ok | The report appears live under "Open reports" with Hide and Dismiss. |
| US-140 | ok | At 390 px the actions show since `fe247d6` (Email and Last login hide below 40rem); the filters apply on change. Before: Search, role and status filters with a Filter button; page count shown. At 390 px the actions column is off screen. |
| US-141 | ok | Guests tab lists name, id, first and last seen and changes. |
| US-142 | minor | Fixed in `fe247d6`: No role by default, refusals at the field in tickit's words. Before: The form works and says "Done."; the role select defaults to Moderator, so a quick create makes staff a moderator; too short a password gets only the native bubble. |
| US-143 | ok | One row menu with the role as a checked radio item; it applies at once. |
| US-144 | minor | Fixed in `fe247d6`: Deactivate asks first. Before: Deactivate and Reactivate in the row menu act without a confirm; the status column updates. |
| US-145 | ok | "Erase…" asks with a clear sentence; the security log then shows "Deleted person". |
| US-146 | minor | Fixed in `fe247d6`: a paragraph under each block says what its terms mean. Before: Numbers are there, but writer batches, commit p99 and renders per view key are engineering terms with no explanation. |
| US-147 | ok | Filter by account and kind; entries say what, who, by whom, outcome. |
| US-148 | ok | Not clicked (shared server): "Reset now" is a danger button that asks "Are you sure?" first (tk-confirm); the caps show "0 of 1,000 a day". |
| US-149 | ok | The notice states the time to reset and has a labelled close button. |
| US-150 | ok | Not walkable without a reset; demo.MsgWarning and e2e/demo_test.go show the warning and the reload-free recovery. |
| US-151 | ok | Coherent seed (Alpenglow), pages with tables, images, chips. |
| US-152 | ok | Comment burst: "Too many changes at once. Wait a moment." and the text stays in the box. |
| US-153 | ok | A paused guest's comment says "Changes from this browser are paused." beside the box. |
| US-154 | ok | "A comment has at most 10,000 characters." beside the box; the box also stops at 10,000. |
| US-155 | minor | Fixed in `3487403`: the host shows on keyboard focus and while a finger presses the link, as on hover. Before: Links carry the domain in a title tooltip only; nothing shows it on focus or touch. |
| US-156 | ok | Header is the same on every page; staff get Moderation and Admin. |
| US-157 | problem | Dialogs fixed in `3a04cf6`, the mention and insert pickers in `5853776`. Before: Most paths work, but the mention pickers (comments) and the editor's insert pickers need Tab or a mouse, and every dialog walked (space, page, move, version, edit comment, report) opens with the focus on Close instead of its first field. |
| US-158 | minor | The first-visit hint steps aside after the first page since `f324abb`. Admin's actions show at 390 px since `fe247d6`. Before: No sideways scroll on pages, editor, admin or moderation at 390 px; the first-visit hint covers the bottom of every page until dismissed, and admin's account table hides its actions off screen. |
| US-159 | minor | The notification rows name their item since `3861087`. Moderation's row buttons name their item since `0d1a9a2`. Before: Refusals sit in polite regions and controls are named for their value; the version slider is labelled. Icon-only rows (notification Mark read, moderation icons) do not name their item. |

## What most often trips people

- **Dialogs open with the focus on Close.** Create space, create page, move, save version, edit comment, report and the confirmations all do; only the create-issue dialog focuses its first field. A keyboard user's first Enter closes the dialog (US-74, US-79, US-107, US-157).
- **Ways in that do not exist.** Unarchiving a project (the archived project's settings answer "Not for you" even to a site admin), space settings, moving an issue to another project, bulk delete, page export as Markdown, and any link to `/account` (US-05, US-29, US-55, US-75, US-101, US-130). All built since: `b4ab270`, `15e5138`, `23abfbe`, `415fce7`, `966dd98`, `fed1c13`.
- **Pickers that only a mouse completes.** The "@" mention picker on issues ignores Down and Enter, page comments have none, and the editor's insert searches need Tab (US-84, US-109, US-157).
- **Moderation that leaves no trace.** A moderator's in-place Hide of a page comment asks no reason and is not logged; page and inline comments are missing from the moderation queue; blocking a whole address for 24 hours has no confirmation (US-108, US-134, US-136).
- **Silent outcomes.** Trashing a page leaves the tab on the page with no word; a password change clears the fields without a message; completing a sprint just removes the header; renaming yourself shows elsewhere only after a reload (US-48, US-93, US-125, US-130).
- **Dates in US order.** Pickers read mm/dd/yyyy while every other date reads "Nov 20" or "30 Nov 2026" (US-11, US-25). Fixed in `3c70f62`: "20 Nov 2026" everywhere.
- **Look-alike faces.** The board's assignee filter faces sit beside the presence row and look the same (US-38, US-40, US-118). Fixed in `7638568`.

## Not walked

- **US-38**, touch drag: the walker has no finger; `e2e` `TestBoardTouchDrag` covers it, and the layout was checked at 390 px.
- **US-43**, two moves of one card in the same tick: not timeable by hand; judged from `internal/web/board_test.go` and `e2e/board_test.go`.
- **US-83**, image upload: needs a file chooser; the button was found, no file was sent.
- **US-85**, paste: needs clipboard events; judged from the interface and `editor/test`.
- **US-102**, **US-123** and the draft of **US-106** across a reconnect: restarting the shared server would have broken the other walk; `e2e` covers them.
- **US-118**, the away state: needs 5 minutes without input.
- **US-129**, session expiry: 24 hours.
- **US-148** and **US-150**, the reset and its warning: "Reset now" was not clicked, so as not to wipe the walk in progress; judged from the admin page, its confirmation, `demo.MsgWarning` and `e2e/demo_test.go`.
- Shortcuts with Ctrl or Alt (Ctrl K, Ctrl B, Ctrl Enter, Ctrl Alt M): the driver sent no modifier keys; their presence was read from `aria-keyshortcuts` and the hints.
- **US-31**, adding and reordering statuses: the buttons are there and named; the walk's project was locked by the archive bug of US-05 before they were tried.

## Top 10 changes

By user impact against effort (S hours, M a day or two, L more).

1. **Let admins open an archived project's settings and unarchive it**, and hide create controls on an archived board (US-05). The only way out of an archive today is the database. S to M. Fixed in `b4ab270`.
2. **Autofocus the first field in every dialog** (US-157 and seven others). S. Fixed in `3a04cf6`.
3. **Add "Your account" to the person menu for staff**, and say "Password changed. Your other sessions ended." after a change (US-130, US-131). S. The link is fixed in `fed1c13`. The message is fixed in `26c34f4`.
4. **Make mention and insert pickers work by keyboard** (Down, Up, Enter from the text box) and give page comments the same mention picker (US-84, US-109). M. Fixed in `5853776` and `c0f3fbc`.
5. **Fix the editor's image library**: overlapping thumbnails, browser-styled buttons, images without names (US-82, US-83). S. The grid and the names are fixed in `2a54c71`. "Upload an image" comes first and the buttons are tickit's since `d9aa676`.
6. **Log every moderator action, with a reason**, including the in-place Hide of a page comment, and put page and inline comments in the moderation queue; confirm a block (US-108, US-134, US-136). M. The in-place Hide is fixed in `04f199c` and `dadd945`. The moderation page's actions, the queue's page and inline comments and the confirmed block are fixed in `0d1a9a2`.
7. **Give silent actions an outcome**: trashing a page leads to the space with a notice, completing a sprint says where the issues went, a rename reaches open tabs (US-48, US-93, US-125). S.
8. **Label the board's filter faces and move or caption the presence row** (US-38, US-40, US-118). S. Fixed in `7638568` and `58bb38f`.
9. **Build or drop the missing ways in**: bulk delete (FR-58.1), space settings (FR-77), page Markdown export (FR-152), moving an issue (FR-29). Decide per requirement; each is M if built. All built: `23abfbe`, `415fce7`, `966dd98`, `15e5138`.
10. **Show dates as "27 Nov 2026" in pickers**, and sort Priority Critical first on the first click (US-11, US-25, US-52). S. Fixed in `3c70f62` and `1582edd`.
