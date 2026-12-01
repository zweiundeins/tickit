# UI component review

Each component of `internal/ui` and each page-level form, judged on its own for usability and simplicity. Looked at on 30 November 2026 on v0.5.1, in `/design` and on the real pages of a freshly seeded local server, at 1280 and 390 pixels, in the light and the dark theme, as a guest and as a site admin. Ratings: **ok** (keep), **minor** (worth a small change), **problem** (people will stumble). Findings as they were; fixes made since are marked in their sections with the commit.

## Components

### Buttons
- **Does:** four variants (primary, secondary, ghost, danger), three sizes, icon-only with a tooltip, pending with the walking pixel.
- **Confusing:** dialog footers use a ghost "Cancel" in the create-issue dialog, a secondary "Cancel" in the create-page and move dialogs, and "Close" in the report dialog. "Archive project" is a full-width red bar while every other button sizes to its label.
- **Suggestion:** one footer rule: secondary "Cancel" on the left of the primary action, everywhere. Let danger buttons size to their label like the rest.
- **Fixed:** pages, dashboards and the confirm dialog give Cancel the secondary look, left of the primary action, in `d35b3b4`.
- **Rating:** minor
- **Fixed:** for the tracker's dialogs in `58bb38f`: secondary "Cancel" before the primary action (create issue, create project, delete, move, complete sprint, save filter, workflow dialogs); the archive buttons size to their label in the settings' danger zone (`4ddd828`).

### Fields, inputs and text areas (`ui.Field`, `ui.Input`, `ui.Textarea`)
- **Does:** label over the control, hint under it, a polite region for the refusal; required marked with `*`, optional with a muted "(optional)".
- **Confusing:** placeholders that read as values: "WEB-3" in the create dialog's Parent field, "Spam, abuse, personal data" in the report and moderation reasons, "Keen Swan" in the name field looks greyed like a placeholder although it is the value. Hints that are markup syntax ("`**bold**, _italic_, [[WEB-12]]`") under the description and comment boxes.
- **Inconsistent:** "(optional)" is muted after most labels and bold inside the label of pickers ("Assignee (optional)", "Lead (optional)").
- **Suggestion:** placeholders only as "e.g. WEB-3" or not at all; render the picker's optional mark like the field's; replace markup hints with the rich editor (see Comment box) or a one-line "Markdown works".
- **Rating:** minor
- **Fixed:** on the tracker's side in `58bb38f`: the create dialog's Parent shows "e.g. WEB-3" with the chosen project's key, the moderation reason on an issue comment has a hint instead of a value-like placeholder, `ui.Picker` takes `Optional` and marks it muted as a field does (Assignee, Lead), and the description and comment hints are words ("Markdown works ...").

### Fieldsets, checkboxes, toggles, radios, segmented choice
- **Does:** type and priority as a segmented row with icons; checkbox, switch and radio groups.
- **Confusing:** at 390 px the type row wraps and leaves "Subtask" alone on a second line.
- **Inconsistent:** `/design` shows the board's "Only my issues" as a checkbox; the board renders a toggle button.
- **Suggestion:** let the segmented row scroll or shrink its labels below 30rem; make `/design` show what the board uses.
- **Rating:** ok
- **Fixed:** in `58bb38f`: below 30rem a segmented row stays one row, tighter, and scrolls; `/design`'s board shows the toggle button the board uses.

### Native selects (`ui.Select`)
- **Does:** short fixed lists: project role, status category, board column, link type, gadget kind.
- **Confusing:** in project settings a select applies the moment it changes (member role, status category, board column), while the Details form above needs Save. Nothing says which is which.
- **Inconsistent:** a chevron on native selects, a filled triangle on pickers and choice menus.
- **Suggestion:** either show a short "Saved" outcome beside a select that applies at once, or group them under one Save. Use one caret glyph.
- **Rating:** minor
- **Fixed:** Fixed: the settings' selects that apply at once say "Saved." under their list (`4ddd828`); native selects, menus and filter buttons share one caret, `caret-down`, drawn as Starbase's (`58bb38f`).

### Pickers (`ui.Picker`, sb-select)
- **Does:** searchable single or multiple choice: assignee, epic, lead, member to add, list filters, bulk Assign.
- **Confusing:** opening the assignee picker of an assigned issue clears the field to the placeholder "Unassigned" while the list highlights the real assignee (WEB-44, assigned to Mateo Silva). It reads as if the issue were unassigned. The epic picker cuts its value ("Accessibility pass to") in the issue's side column.
- **Inconsistent:** the same kinds of value are typed in some places and picked in others: the create dialog takes the parent as a typed key and labels as a comma list, the issue page takes labels in a text box with autocomplete, `/design` shows labels as a multiple picker.
- **Suggestion:** keep the current value as the input's text and select it on open, so typing replaces it; use the picker for parent and labels in the create dialog too; let the value wrap or show a tooltip with the full name.
- **Rating:** problem
- **Fixed:** The epic's full name shows as a tooltip on its cut field (`117ccbd`). The create dialog's parent and labels are pickers searched on the server, and the issue's label field is the same picker (`9c4e300`); the member to add is searched on the server too (`6d0112d`).

### Date pickers (`ui.DatePicker`, sb-date-picker)
- **Does:** an issue's due date, the list's Due, Created and Resolved ranges, a sprint's dates.
- **Confusing:** the field shows "11/27/2026" and the list filter's empty fields "mm/dd/yyyy", a US order, next to "OVERDUE Nov 27" on the same row. A Swiss team reads 11/12 as 11 December.
- **Inconsistent:** three date styles on screen: "Nov 27" (cards, lists), "11/27/2026" (pickers), "31 Oct 2026" (project members).
- **Suggestion:** show the picker's value as "27 Nov 2026" (or ISO) and use that one format for absolute dates everywhere.
- **Rating:** minor
- **Fixed:** in `3c70f62`: every absolute date reads "27 Nov 2026", and the pickers show and take it (static/date.js; en-GB, weeks from Monday).

### Choice menus (`ui.ChoiceMenu`)
- **Does:** one value from a short list, shown with its icon or lozenge, pending until the server confirms.
- **Confusing:** In Progress, In Review and Blocked share one blue lozenge (their category), so Blocked does not stand out on cards, lists or in this menu.
- **Suggestion:** keep the category hue, but give Blocked (or any status a project marks as "attention") the warning marker.
- **Rating:** ok
- **Fixed:** in `2996bbb`: a status the workflow marks as needing attention (the seed's Blocked) has the warning lozenge and a "!" marker on the board's lanes, in lists, on the issue, in this menu and in chips.

### Menus (`ui.Menu`, popovers)
- **Does:** native popover menus: sort, sprint, components, saved filters, bulk actions, "More actions".
- **Confusing:** the issue's "More actions" offers Add subtask, Link issue and Link page, which already sit as always-open inputs on the same page. Report is the only action found only there.
- **Suggestion:** keep one way in: either the menu (and fold the empty Subtasks, Links and Pages inputs away) or the inputs (and drop the duplicates from the menu).
- **Rating:** minor
- **Fixed:** in `58bb38f`: the issue's "More actions" drops Add subtask, Link issue and Link page, which the always-open inputs do.

### Context menus (`ui.ContextMenuButton`, sb-context-menu)
- **Does:** one row menu for every account in admin: site role as radio items, Deactivate, Erase.
- **Confusing:** nothing found; the checked role, the danger items in red and "Erase…" with its ellipsis all read well.
- **Rating:** ok

### Dialogs (`ui.Dialog`)
- **Does:** modal `<dialog>`s: create issue, create page, move page, report, delete confirmations, save filter, gadget settings.
- **Confusing:** only the create-issue dialog puts the focus in its first field. The create-page, move, report and delete-dashboard dialogs open with the focus on the close button, which also shows its "Close" tooltip over the title, so a keyboard user's first Enter closes the dialog. design-system.md asks for `autofocus` on the first field.
- **Suggestion:** autofocus the first field, or the safe action (Cancel) in a confirmation; suppress the tooltip on programmatic focus.
- **Fixed:** the first field (or the footer's first button, Cancel in a confirmation) takes the focus since `3a04cf6`; the Close button's tooltip shows on keyboard focus only (`:focus-visible`). Cancel is a secondary button in `d35b3b4`.
- **Rating:** problem

### Side panel (`ui.SidePanel`)
- **Does:** the issue in a modal panel with its own URL; Escape returns to the list.
- **Confusing:** in the panel the details column stacks under the comments: assignee, priority, type, due date and points start about 1,300 px down (WEB-44), below the comment box. The key shows three times in the first 120 px (panel head, breadcrumb, type line), and the panel's title is the word "Issue".
- **Suggestion:** in the panel put the details (as a compact two-column grid) right under the status row, before the description; title the panel with the key and drop the other two copies.
- **Rating:** problem
- **Fixed:** in `117ccbd`: the details come first, under the status (two a row where they fit), the panel is titled with the key and shows it nowhere else.

### Tabs (`ui.Tabs`, sb-tabs) and tab navigation (`ui.TabNav`)
- **Does:** Comments, History and Activity on an issue; project and admin sections as links.
- **Confusing:** the selected tab is a solid accent block that looks like a primary button, while TabNav marks the current item with an underline. Two looks for "you are here".
- **Suggestion:** give sb-tabs the TabNav underline style (the semantic difference stays in the markup).
- **Fixed:** sb-tabs draws the selected tab with TabNav's underline through its parts in `7574d29`.
- **Rating:** minor
- **Fixed:** the settings use the same tabs (`4ddd828`).

### Toasts (`ui.Toasts`)
- **Does:** news with no field left to sit by (a saved filter once its dialog closed).
- **Confusing:** the icon is a plus-like pixel glyph in both tones; it does not say info or warning. The first-visit hint uses the same corner on every page and covers the last board column and table rows until dismissed.
- **Suggestion:** use the notice icons (info, warning) in toasts; let the first-visit hint dismiss itself after the first page change or sit in the page flow on the home page only.
- **Fixed:** the first-visit hint shows on the first page a tab opens and steps aside on the next in `f324abb`. The toast's marker is sb-toast's own status light, which has no part to restyle: an icon per tone needs a change in Starbase.
- **Rating:** minor

### Notices and outcomes (`ui.Notice`, `ui.Outcome`)
- **Does:** tone, icon and words; refusals beside the control; "This did not go through." with Retry; the conflict notice with "Use Critical anyway".
- **Confusing:** nothing; the conflict wording names who, what and when, and keeps the person's value.
- **Rating:** ok

### Filter bar (issue list)
- **Does:** text search and thirteen filter buttons (Project to Resolved), each a popover of checkboxes, pickers or date ranges; Clear; saved filters through "Filters"; Save filter; Export CSV.
- **Confusing:** thirteen equal buttons in two rows at 1280 px; at 390 px they sit in one row that scrolls sideways with only Project and Type visible. The saved-filters menu is called "Filters" and sits beside the filter buttons, so "Filters" reads as "show the filters".
- **Inconsistent:** the list applies each filter at once; admin's account filters and the security log need a "Filter" button.
- **Suggestion:** show Project, Status, Assignee and Type, put the rest under "More filters", and show active ones as removable chips; rename the saved-filters menu "Saved filters"; below 48rem open all filters in one sheet. Apply admin's filters on change too.
- **Rating:** problem
- **Fixed:** in `1582edd`: Project, Status, Assignee, Type and More filters; active filters as removable chips; one sheet from the bottom on phones; "Saved filters". Admin's filters are the other side's.

### Board quick filters
- **Does:** assignee faces, Only my issues, five type icons, Labels, Filters (saved), Swimlanes, a text box.
- **Confusing:** the faces and type icons are unlabelled toggles; the faces look exactly like the presence row at the right end of the same bar, which shows who is on the board. A first-time user cannot tell "filter by Yuki" from "Yuki is here".
- **Suggestion:** a "Assignee:" label before the filter faces and "Type:" before the icons, or put each group in a menu like Labels; move the presence row up beside the page title, as on issues and pages.
- **Rating:** problem
- **Fixed:** in `7638568`: "Assignee" and "Type" name the groups, the presence row moved to the head, the saved filters' menu is "Saved filters" and Swimlanes names the grouping.

### Tables (`ui.Table`, `ui.SortHeader`)
- **Does:** plain tables, sortable heads with `aria-sort`, a wash for selected rows, sideways scroll on narrow screens.
- **Confusing:** labels sit inside the Summary cell and crush the summary to a few characters ("Voucher f…" with two labels). The Type column's head is an icon-less, nameless "TYPE" over icons only.
- **Suggestion:** give labels a column of their own (or put them under the summary on a second line), and let Summary take the room.
- **Rating:** minor
- **Fixed:** in `1582edd`: labels go on a line under the summary.

### Bulk bar (issue list) and backlog bar
- **Does:** Set status, Assign, Set priority, Labels, Set sprint, Clear selection for the selected rows; the backlog's Top, Bottom, Move to sprint.
- **Confusing:** the bar shows all its disabled buttons before anything is selected; at 390 px that is three rows of grey controls between the filters and the first issue (the table starts at 476 px). There is no Delete although FR-58.1 asks for one.
- **Inconsistent:** "Select issues to change several at once." on the list, "Check issues to move several at once." on the backlog.
- **Suggestion:** show the bar only once a row is selected, sticky at the bottom of the screen with the count; one sentence for both.
- **Rating:** minor
- **Fixed:** in `1582edd`: both bars show only with a selection, at the bottom of the screen, "n issues selected" in both; the focus rules hold when they hide. Delete was there already for whoever may delete (`23abfbe`); leads have the right (access table).

### Board card and lane (`ui.Card`, `ui.BoardCard`, `ui.Lane`)
- **Does:** type, key, summary, epic, priority, points, due date, labels, assignee; states pending, refused with its reason, landed, picked, dragged; lanes with count, "+", WIP limit.
- **Confusing:** story points are a bare number in a pill ("5") next to the priority icon, with no unit; priority is an icon without its name. The "…" menu button is invisible (opacity 0) until hover or focus, so mouse users learn of the keyboard menu by chance. In the card menu the card's own column is disabled but drawn like the others, so it does not read as "here now".
- **Suggestion:** "5 pts" or a points icon; mark the current column with a check; show the "…" at a low contrast instead of hiding it.
- **Rating:** minor
- **Fixed:** in `7638568`: points read "5 pts", the "…" shows faintly before a hover, and the card's menu marks its own column "Current".

### Page tree (`ui.Tree`, sb-tree) and the Move dialog's tree
- **Does:** the space's pages, current one highlighted, keyboard per the ARIA tree pattern; the Move dialog chooses a place in any space.
- **Confusing:** titles cut at the 15rem sidebar ("Restore a databas…", "Deploy to product…") without a tooltip. In the Move dialog "Engineering handbook (top)" and the home page "Engineering handbook" sit one under the other.
- **Suggestion:** a `title` with the full name on cut rows; call the top level "Top level of Engineering handbook".
- **Fixed:** the tree's links carry the full title as their tooltip since `b3a163a`; the Move dialog says "Top level of Engineering handbook" in `2f28d9a`.
- **Rating:** minor

### Outline (sb-toc in `.wk-outline`)
- **Does:** "On this page" with the current heading and "1/5", a bar above the text below 100rem, a column beside it above.
- **Confusing:** below 100rem the bar is sticky inside a wrapper of its own height, so it scrolls away with the first screen and is gone when it would help (postmortem page, 1280 px). Pages that hold a table-of-contents block get no outline at all, by design.
- **Suggestion:** make the bar sticky against the document column, not its 48 px wrapper.
- **Fixed:** the outline shares one grid item with the text and stays stuck all the way down in `a761020`, which also mends the text squeezed into the 18rem column between 64rem and 100rem.
- **Rating:** minor

### Presence row (`ui.PresenceRow`)
- **Does:** up to eight faces, the viewer first and outlined, "+n", a pencil for editors, name and state on hover.
- **Confusing:** it has no visible label anywhere: beside the board's quick filters it looks like more filter faces, above the page tree it looks like a toolbar.
- **Suggestion:** a small "Here now" eyebrow, or an eye icon before the faces; keep it in one place per page type (top right of the title row).
- **Rating:** minor
- **Fixed:** Fixed: a "Here now" caption from the stylesheet (`58bb38f`), and on the board the row sits at the head's end (`7638568`).

### Notification panel
- **Does:** the bell's popover: newest first, actor, verb, subject chip, time, Mark read and Dismiss per item, Mark all read and Dismiss all.
- **Confusing:** per item, two icon-only buttons (a check and an ×); the × reads as "close the panel". The bell's accessible name is "Notifications0", the label and the count without a space.
- **Inconsistent:** `/design` shows "Mark all as read" and an "All notifications" link to a page that does not exist; the app says "Mark all read" and has no such page.
- **Suggestion:** label the × "Dismiss" visibly on hover or use a trash icon; fix the name's space; bring `/design` in line.
- **Fixed:** in `3861087` the row buttons are named for their notification ("Dismiss: Quick Seal moved WEB-4 to In Review"), Dismiss shows a trash can, Dismiss all asks first, and `/design` draws the panel as the app does ("Mark all read", no "All notifications"). The bell's name was already "Notifications" or "Notifications 3" (checked through the accessibility tree in `TestBellLive`).
- **Rating:** minor

### Empty states (`ui.EmptyState`)
- **Does:** pixel picture, title, a sentence, an action.
- **Confusing:** a new dashboard tells its own owner "Its owner adds gadgets…" and does not point at the "Add a gadget" bar above the title.
- **Suggestion:** address the owner ("Add your first gadget above") and give the empty state the Add action itself.
- **Fixed:** a new dashboard tells its owner "Add your first gadget above" in `cc99d27`.
- **Rating:** ok

### Header and shell
- **Does:** brand, Projects, Spaces, Filters, Dashboards, staff links, search with Ctrl K, Create, bell, display menu, person menu; a menu button and an icon search below 48rem and 30rem.
- **Confusing:** nothing serious. The display menu (Dark, Light, System, 8-bit, Smooth, Roomy, Compact) sits behind an unlabelled sun icon.
- **Fixed:** the display menu names its corners Square and Rounded in `f89d19b`; the sidebar's Collapse is "Hide sidebar" in `45662b0`; Filters is a menu of the starred filters and All filters in `aa62c6d`.
- **Rating:** ok

### Editor toolbar (`ui.EditorToolbar`, sb-rich-editor)
- **Does:** H1 to H3 and an "H4+" select, bold, italic, strike, code, link, a "No colour" select, three lists, quote, code block, rule, table, image, a "No panel" select, status, table of contents, collapsible section, date, undo and redo; table row and column buttons when in a table. Above it a second row, "INSERT Issue, Mention, Page link, Issue list".
- **Confusing:** inserts live in two places (the INSERT row and the toolbar). Two native selects sit among icon buttons. At 1280 px the toolbar wraps and leaves undo and redo alone on a second line. Status, table of contents, collapsible section and date are icons few people recognise. The page shows the save state twice ("Saved" above the title and under the document).
- **Inconsistent:** `/design` shows another toolbar (one "H" button, a person icon for mentions, no selects).
- **Suggestion:** one toolbar: text styles, lists, then one "Insert" menu with names (Issue, Mention, Page link, Issue list, Table, Image, Status, Date, Panel, Table of contents, Collapsible section); undo and redo first; one save state.
- **Fixed:** one toolbar in `d9aa676`: Undo and Redo first, H1 to H3 and an H4+ menu, the marks, Link, a Text colour menu, the lists, Quote, Code block, then a named Insert menu (Issue, Mention, Page link, Issue list, Table, Image, Divider, Status, Date, Panel, Table of contents, Collapsible section, with a line that a pasted key becomes a chip). No native selects among the buttons; a Panel group with its kinds and Remove panel shows while the caret is in a panel. The page's INSERT row is gone, Saved shows once (beside Done), and `/design` shows the same toolbar. In a column of about 600 px it takes two rows, never undo and redo alone.
- **Rating:** problem

### Editor dialogs (link, image, status, date; insert issue, mention, page link)
- **Does:** small popovers inside the editor; the INSERT row opens tickit dialogs with a search.
- **Confusing:** the image library is broken: its thumbnails overlap each other in rows too short for them, and the images carry no names, so nobody can pick one with confidence. The selection bubble ("Comment", "Create issue") stays on top of the link and image popovers and covers their first rows. The link popover asks for an address only, while FR-103.1 has the link dialog search pages; that is a separate "Page link" button.
- **Inconsistent:** the popovers' Apply and Cancel are plain browser-looking buttons, not tickit's.
- **Suggestion:** fix the library grid (fixed row height or `grid-auto-rows: auto`) and show each image's name; hide the selection bubble while a popover is open; let the link popover search pages as well as take an address; style its buttons with tickit's classes.
- **Fixed:** in `d9aa676` the popovers' buttons and the image's Alt text are tickit's buttons, "Upload an image" comes first in the library, and the selection bar hides while a popover or menu is open; the library grid and names since `2a54c71`. Since `4e897ce` the link popover searches pages by title as one types, by keyboard too, and takes an address as before; "Link a page instead" is gone.
- **Rating:** problem

### Comment box
- **Does:** issue and page comments: a text area with Markdown-like markup, "@" for mentions, Ctrl Enter sends.
- **Confusing:** descriptions and pages use the rich editor; comments take a markup syntax whose hint is a line of symbols. Inline comments show Report on one line and Reply and Resolve on the next.
- **Suggestion:** reuse the editor in a small mode for comments (bold, italic, code, link, list, mention); put every comment action in one row.
- **Fixed:** page comments go with Ctrl Enter and say so, and an inline comment's Reply and Resolve share one row with Report in `3b1db4e`. The rich editor for comments is open (a decision: comments are stored as markup today).
- **Rating:** minor

### Chips, lozenges, labels, due dates, points
- **Does:** issue chips live with status, deleted and unknown chips, status lozenges, labels as links, due and overdue with icon and word.
- **Confusing:** see Board card for points; otherwise clear.
- **Rating:** ok

### Pagination, virtual feed, charts, stats
- **Does:** numbered pages with a total; the activity feed's window; counts by status with bars and numbers; created against resolved with a table.
- **Confusing:** on dashboards gadgets of different heights leave holes in the grid; gadget titles are uppercase links that look like eyebrows.
- **Suggestion:** let gadgets flow in columns (masonry or `grid-auto-flow: dense`); title them as headings with a separate "Open" link.
- **Rating:** ok

## Page-level forms

### Create issue dialog
- **Does:** project, type, summary, description, priority, assignee, parent or epic, labels.
- **Confusing:** the description is a markup text area here and the rich editor on the issue; parent is a typed key ("WEB-3" as placeholder) where the issue page has an epic picker; labels are a comma list.
- **Suggestion:** a parent picker filtered to the project's epics (or parents, for a subtask); labels as a picker with autocomplete; a small rich editor or a plain box without the markup hint.
- **Rating:** minor
- **Fixed:** in `58bb38f`: Enter in a one-line field creates (hinted), words instead of markup in the hint; parent and labels as pickers in `9c4e300` (see Pickers).

### Project settings
- **Does:** one page: Details (with Save), Members, Components, Add a member, Add a component, Workflow, Board columns, Add a status, Add a board column, Archive.
- **Confusing:** one long page with ten sections and no in-page navigation; three save models (Save button, apply on change, Add buttons); the requirement id leaks into the copy ("…default filters (FR-04)."); the archive button is a full-width red bar.
- **Suggestion:** split into Details, Members, Components, Workflow and board, Archive as TabNav items (as admin does); show "Saved" after an apply-on-change; drop "(FR-04)".
- **Rating:** problem
- **Fixed:** in `4ddd828`: tabs (Details, Members, Components, Workflow and board, Danger zone) with the tab in the address, "Saved." for the selects, no "(FR-04)". Space settings match (Details, Members, Templates, Danger zone).

### Workflow and board columns
- **Does:** per status a category, a board column, up and down, rename, "which statuses may follow" (a funnel icon), remove; per column statuses, limit, left and right, edit, remove.
- **Confusing:** the status-to-column mapping can be set in two places (the Board column select per status and the column's own edit); five icon-only buttons per row, of which the funnel for transition rules is not guessable.
- **Suggestion:** set the mapping in one place (the status row) and show the columns table read-only with its limits; replace the funnel with a labelled "Rules" button.
- **Rating:** problem
- **Fixed:** in `4ddd828`: the mapping is set in the status row alone, the columns table says so; "Rules" is a named button; row buttons name a status or a column.

### Login
- **Does:** email and password for staff, with a line that guests need no account.
- **Confusing:** an empty submit shows the browser's own bubble ("Please fill out this field.") instead of tickit's refusal beside the field.
- **Suggestion:** `novalidate` and the server's or the field's own message.
- **Fixed:** `novalidate`, and an empty field or a wrong password is refused at its field in tickit's words, `823e240`. "Email or password is wrong." names both fields, so it shows as the form's message since `599d4ff`.
- **Rating:** ok

### Account
- **Does:** change password (current, new twice) and the list of login sessions with End.
- **Confusing:** nothing links to `/account` (the person menu has the name and Log out only), a successful change clears the fields without a word, and refusals sit under the form instead of at their field. The hint states the rule well ("8 to 128 characters; every one counts.").
- **Suggestion:** "Your account" in the person menu for staff; "Password changed. Your other sessions ended." after a change; each refusal at its field.
- **Fixed:** in `26c34f4` each refusal sits at its field and takes the focus, the server checks the repeated password, "Your password is changed. Your other sessions ended." stays on screen, and the login list is live with this browser marked; "Your account" in the person menu since `fed1c13`.
- **Rating:** minor

### Moderation
- **Does:** a reason field, the newest content from visitors with Hide, open reports, paused guests, the moderation log.
- **Confusing:** the reason is one field at the top that "goes with the next action into the log", so it silently attaches to whatever the moderator clicks next, perhaps much later, and is invisible from the row being hidden.
- **Suggestion:** ask for the reason in a small popover on Hide, Delete and Pause, prefilled with the last one.
- **Fixed:** in `0d1a9a2` Hide, Delete and Block each ask their reason in a dialog that names the thing, prefilled with the last reason (or the report's); the field at the top is gone. A page has Hide in place, with its reason in the same kind of dialog, and the log's newest entry of a thing still hidden has Restore (`265871b`).
- **Rating:** minor

### Report dialog
- **Does:** a reason for moderators about an issue, page, comment or image.
- **Confusing:** focus starts on the close button, the reason's placeholder looks like a value, and the footer says "Close" rather than "Cancel".
- **Suggestion:** autofocus the reason, placeholder "What is wrong with it?", "Cancel".
- **Fixed:** in `f2382cd` and `1262f52`: the title says what is reported, the reason takes the focus, the placeholder is "What is wrong with it?", the footer says Cancel, and once sent the dialog keeps the thanks with the reason read-only and one Close.
- **Rating:** minor

### Admin: new account and filters
- **Does:** email, username, full name, site role, first password; search, role and status filters.
- **Confusing:** the role defaults to Moderator, the first item, rather than "No role"; the filters need a Filter button.
- **Suggestion:** default to No role; apply filters on change.
- **Fixed:** in `fe247d6` a new account starts with No role, refusals sit at their field, and the account and security log filters apply on change.
- **Rating:** minor

### Dashboard owner bar
- **Does:** Add a gadget (a select and Add), Rename, Delete.
- **Confusing:** the bar sits above the dashboard's title, so the page starts with tools before saying what it is.
- **Suggestion:** title first, then the owner's tools on the title row.
- **Fixed:** the title comes first with Rename and Delete on its row, the Add a gadget bar under it, in `cc99d27`; a missing project or filter is refused at its picker.
- **Rating:** minor

### Create page and Move page dialogs
- **Does:** title and template; a tree of places in every space and a place among siblings.
- **Confusing:** focus on the close button (see Dialogs); see Page tree for the "(top)" rows.
- **Fixed:** focus since `3a04cf6`; the create dialog says under which page the new one goes (`66247f0`); the Move tree's "Top level of" rows in `2f28d9a`; Create page in the space's sidebar opens it, at the top level on the space's home (`f0d6638`).
- **Rating:** minor

## Counts

30 components and patterns and 10 page-level forms: 9 ok, 22 minor, 9 problem.

## Top 10 changes

By user impact against effort (S hours, M a day or two, L more).

1. **Fix the editor's image library grid and name its images** (Editor dialogs). Inserting an image is broken to the eye today. S. Fixed in `2a54c71`.
2. **Focus the first field in every dialog** (create page, move, report, confirmations), not the close button. S. Fixed in `3a04cf6`.
3. **Keep the picker's current value when it opens** (assignee, epic, lead), so an assigned issue never reads "Unassigned". S to M, in Starbase's sb-select or tickit's wrapper.
4. **Put the issue's details at the top of the side panel** and show the key once. M. Fixed in `117ccbd`.
5. **Label the board's filter faces and type icons, and move the presence row away from them.** S. Fixed in `7638568`.
6. **Slim the issue list's filter bar**: four main filters, "More filters", active filters as chips, one sheet on phones; rename the saved-filters menu "Saved filters". M. Fixed in `1582edd`.
7. **One editor toolbar with a named Insert menu**, undo and redo first, one save state, popover buttons in tickit's style, selection bubble hidden while a popover is open. M. Fixed in `d9aa676`.
8. **Split project settings into tabs and set the board-column mapping in one place**, with a "Saved" outcome for apply-on-change controls and a named "Rules" button. M. Fixed in `4ddd828`.
9. **One absolute date format** ("27 Nov 2026") in pickers, settings and filters. S. Fixed in `3c70f62`.
10. **Hide the bulk bar until something is selected**, sticky at the bottom with the count, and add Delete for leads (FR-58.1). M. Fixed in `1582edd`; Delete was there for leads since `23abfbe`.
