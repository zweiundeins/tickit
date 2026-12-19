# User stories

What each kind of person does in tickit, one line per story, with the requirements of docs/requirements.md each one maps to. docs/ux-review.md walks every story in the running app and says how intuitive it is.

## People

- **Guest**: anyone with a browser, under a pseudonym and a face. In the demo a guest has the rights of a Member in every open project and space, so the guest is also the project member and the space editor of these stories.
- **Project lead**: the Admin of a project; whoever creates a project becomes one, and a site admin is one everywhere.
- **Space editor**: a Member of a space (every guest in the demo).
- **Moderator**: a staff account that hides, restores and deletes content and pauses guests.
- **Site admin**: a staff account that manages accounts and the demo.
- **Account holder**: any logged-in staff account, moderator or admin; on an instance without guests (DM-14), everyone who works in it.
- **API client**: a script or an LLM agent that acts for an account with the account's token, on an instance with the API turned on (FR-151).

## Projects

- **US-01** As a guest, I browse the projects with their key, lead and open issues, so that I pick one to look at. (FR-01.1)
- **US-02** As a guest, I open a project and switch between its board, backlog, issues and activity, so that I see its work from each side. (FR-01.2)
- **US-03** As a guest, I create a project with a name, a key and a description, so that I get a board of my own. (FR-02, DM-04)
- **US-04** As a project lead, I change a project's name, description and lead, so that it says what it is now. (FR-03)
- **US-05** As a project lead, I archive and unarchive a project, so that finished work takes no new issues. (FR-04)
- **US-06** As a project lead, I add members, change their roles and remove them, so that the right people can work in it. (FR-05)
- **US-07** As a project lead, I define and remove components, so that issues can be grouped by part of the product. (FR-24)
- **US-174** As a project lead, I change my project's key in its settings, after a confirmation that says how many issues get new keys, and old keys and links keep leading to the same issues, so that the key matches the name the project goes by now. (FR-07.1 to FR-07.4)
- **US-175** As an API client, I change a project's key with its other settings and keep using the old issue keys I stored, so that a rename breaks no script. (FR-07.5)
- **US-170** As a site admin, I make categories such as a client, the company or "personal", rename them and delete them, so that the projects fall into groups people know. (FR-159.1)
- **US-171** As a project lead, I put my project into a category in its settings, so that it shows with the others of its client. (FR-159.2)
- **US-172** As a guest, I see the projects grouped by category and filter the list to one, so that I find a project among sixty. (FR-159.3)
- **US-173** As an API client, I list the categories, read and filter projects by category and set one when I create or change a project, so that a new project lands in its client's group. (FR-159.4, FR-159.5)

## Issues

- **US-08** As a guest, I create an issue from Create in the header, with the current project chosen, so that I can report work from anywhere. (FR-10, DM-01)
- **US-09** As a member, I create an issue with the "+" at the top of a board column, so that it starts in that column. (FR-10.1)
- **US-10** As a guest, I open an issue by its key in the address bar (`/WEB-12`), and get a search box for an unknown key, so that keys work as links. (FR-12)
- **US-11** As a guest, I read an issue's fields, people, parent, children, links and pages, so that I understand it without asking. (FR-13.1)
- **US-12** As a guest, I open an issue in a side panel from the board, list or search, and close it to return where I was, so that I do not lose my place. (FR-13.2, FR-55.2)
- **US-13** As a member, I edit an issue's summary in place, so that a typo costs one click. (FR-14)
- **US-14** As a member, I edit the description in the rich-text editor, so that it can hold lists, code and links. (FR-15)
- **US-15** As a member, I change the status from the status menu, so that the issue shows where it stands. (FR-16)
- **US-16** As a member, I assign an issue to someone, to me or to nobody, so that it is clear who works on it. (FR-17)
- **US-17** As a member, I change the priority, so that urgent work stands out. (FR-18)
- **US-18** As a member, I change an issue's type, and learn why when the rules refuse it, so that it is filed right. (FR-19)
- **US-19** As a member, I see an epic's child issues and its progress, so that I know how far it is. (FR-20.1)
- **US-20** As a member, I pick the epic or parent of an issue, so that it rolls up into the right epic. (FR-20.2)
- **US-21** As a member, I add a subtask from its parent, so that I can split the work. (FR-21)
- **US-22** As a member, I link two issues as blocks, relates to or duplicates, and remove a link, so that dependencies are visible on both. (FR-22)
- **US-23** As a member, I add and remove labels, and click a label to list its issues, so that I can tag and find work. (FR-23)
- **US-24** As a member, I put an issue into components, so that it is filed under its part of the product. (FR-24)
- **US-25** As a member, I set or clear a due date and see when an issue is overdue, so that deadlines are not missed. (FR-25)
- **US-26** As a member, I set story points and estimates, so that the board and backlog can sum them. (FR-26)
- **US-27** As a guest, I watch and unwatch an issue and see who watches it, so that I follow what matters to me. (FR-27)
- **US-28** As a project lead or moderator, I delete an issue after confirming, and its key then says who deleted it, so that mistakes go without losing history. (FR-28, FR-12.2)
- **US-29** As a member, I move an issue to another project, so that it lands where it belongs. (FR-29)
- **US-30** As a guest, I copy an issue's link, so that I can share it. (none)

## Workflow settings

- **US-31** As a project lead, I add, rename, reorder and remove statuses and set each one's category, so that the workflow fits the team. (FR-36)
- **US-32** As a project lead, I remove a status that issues hold and choose where they go, so that no issue is left without a status. (FR-36.2)
- **US-33** As a project lead, I restrict which status may follow which, so that work passes review. (FR-37)
- **US-34** As a project lead, I map statuses to board columns, reorder columns and set a WIP limit, so that the board shows the flow I want. (FR-43)

## Board

- **US-35** As a guest, I see the board's columns with counts and cards that show type, key, summary, priority, assignee, labels, due date, epic and points, so that I read the state at a glance. (FR-40)
- **US-36** As a member, I drag a card to another column or another rank, so that status and order change in one move. (FR-41.1, MP-04)
- **US-37** As a keyboard user, I move a card through its menu, so that I need no mouse. (FR-41.2, NFR-47)
- **US-38** As a phone user, I move a card by touch, so that the board works on my phone. (NFR-56)
- **US-39** As a member, I move a card where the workflow forbids it and see why, so that I know what to do instead. (FR-41.3, FR-37)
- **US-40** As a member, I filter the board by people, my issues, type, label, text or a saved filter, so that I see only what I care about. (FR-42, FR-56.2)
- **US-41** As a member, I group the board by epic or assignee, so that I see work per stream or person. (FR-44)
- **US-42** As a member, I see other people's card moves arrive as they happen, so that my board is never stale. (MP-04.1, MP-03)
- **US-43** As a member who moved a card at the same moment as someone else, I see who was first and where the card went, so that I can decide again. (MP-04.3)

## Backlog and sprints

- **US-44** As a member, I rank the backlog by dragging, so that the most important work is on top. (FR-45.1)
- **US-45** As a member, I select several backlog issues and move them to a sprint, the top or the bottom, so that planning takes few steps. (FR-45.2)
- **US-46** As a member, I create a sprint with a name, goal and dates, so that the team has a timebox. (FR-46.1)
- **US-47** As a member, I start a sprint and see its days left and points on the board, so that we track it. (FR-46)
- **US-48** As a member, I complete a sprint and choose where unfinished issues go, so that nothing is lost. (FR-46.1)

## List and bulk

- **US-49** As a guest, I read the issue list with its columns, the count and pages of 25, so that I can scan many issues. (FR-50, FR-54)
- **US-50** As a guest, I filter the list by project, type, status, category, priority, people, label, component, sprint and dates, so that I find a set of issues. (FR-51, FR-38)
- **US-51** As a guest, I type in the list's search and see matches update, with an exact key first, so that I find an issue fast. (FR-52)
- **US-52** As a guest, I sort by a column header, so that I see the issues in the order I need. (FR-53)
- **US-53** As a guest, I copy the list's address or use back and forward, so that a filtered list can be shared and revisited. (FR-55)
- **US-54** As a member, I select issues and change status, assignee, priority, labels or sprint for all, and see which were refused and why, so that bulk work is quick and honest. (FR-58)
- **US-55** As a project lead, I delete several selected issues at once, so that clean-up is quick. (FR-58.1)
- **US-56** As a guest, I export the current list as CSV, so that I can use it elsewhere. (FR-152)

## Filters

- **US-57** As a guest, I save the current list filter with a name, so that I can come back to it. (FR-56.1)
- **US-58** As a guest, I star saved filters and find them in the Filters menu and page, so that my favourites are close. (FR-56.1)
- **US-59** As a filter's owner, I rename and delete it, so that the list stays tidy. (FR-56.3)

## Search

- **US-60** As a guest, I type in the header search (or press Ctrl K) and see the first issues and pages while typing, so that I jump to one. (FR-57.1, FR-137)
- **US-61** As a guest, I open the full results, filter them by kind, project, space, label and person, and read highlighted snippets, so that I find the right one. (FR-57.2, FR-57.3)
- **US-62** As a guest, I type an exact issue key or page title and get it first, so that I need no second look. (FR-52.1, FR-57.3)

## Dashboards

- **US-63** As a guest, I create a dashboard, so that I have a page of my own numbers. (FR-60.1)
- **US-64** As a dashboard's owner, I add, move and remove gadgets (a filter's results, counts by status, my issues, activity, created against resolved), so that it shows what I need. (FR-60.1)
- **US-65** As a dashboard's owner, I rename and delete it, so that old ones go. (none)
- **US-66** As a guest, I watch a dashboard's gadgets update when issues change, so that I never reload. (FR-60.2, MP-03)

## Home and activity

- **US-67** As a first-time visitor, I land on a home page with the projects, the spaces, the demo notice and a hint, so that I know where to start. (FR-59.2, DM-01, DM-10, DM-11)
- **US-68** As a guest, I see my assigned, due and overdue issues and what I edited and viewed lately, so that I resume my work. (FR-59.1)
- **US-69** As a guest, I read the activity feed of the home page, a project and a space, scroll back, and jump to newer entries, so that I see what happened. (FR-69)
- **US-70** As a guest, I read an issue's History and Activity tabs, so that I see who changed what and when. (FR-68)
- **US-71** As a guest, I drag an issue's or a page's history slider to see it as it was, and return to now, so that I understand how it got here. (FR-70)
- **US-72** As a guest, I open a person's page from a name or mention and see what they did, so that I know who they are. (FR-67.2)

## Wiki spaces

- **US-73** As a guest, I list the spaces and open one on its home page with the page tree, so that I find documentation. (FR-75)
- **US-74** As a space editor, I create a space with a name, key and description, so that my team gets its own wiki. (FR-76)
- **US-75** As a space's admin, I edit, archive and manage the members of a space, so that it stays current. (FR-77)
- **US-76** As a guest, I navigate the page tree with mouse and keyboard, and it keeps what I opened, so that I find pages in a deep space. (FR-78.1, NFR-47.2)
- **US-77** As a guest, I read a space's overview with its recent activity, so that I see what changed in it. (FR-69)

## Pages and the editor

- **US-78** As a guest, I read a page with its breadcrumbs, labels, byline, body, live issue chips and comments, so that I get its content and context. (FR-80, FR-100)
- **US-79** As a space editor, I create a page, blank or from a template, at the top or as a child, so that new docs go in the right place. (FR-81, FR-78.2, FR-92)
- **US-80** As a space editor, I format text with the toolbar, Markdown shortcuts and keyboard shortcuts, so that writing is quick. (FR-82.1, FR-82.2, NFR-49)
- **US-81** As a space editor, I insert a table and add or remove rows and columns, so that I can lay out data. (FR-83)
- **US-82** As a space editor, I insert an image from the library and set its alt text, so that pages have pictures. (FR-84)
- **US-83** As a space editor, I upload an image, so that I can show my own screenshot. (FR-85)
- **US-84** As a space editor, I insert an issue chip, a mention and a page link, so that pages connect to work and people. (FR-100.1, FR-67.1, FR-103.1)
- **US-85** As a space editor, I paste formatted text, an issue key or a tickit address and get formatting, a chip or a link, so that I can bring in content. (FR-82.3)
- **US-86** As a space editor, I edit a page at the same time as others and see their carets, names and the save state, so that we write together without losing anything. (FR-86, MP-05, MP-06, MP-07.3)
- **US-87** As a space editor, I rename a page and get told when the title is taken, so that titles stay unique. (FR-86.2, FR-81.2)
- **US-88** As a space editor, I save a version with a message, so that a milestone is marked. (FR-87.1)
- **US-89** As a guest, I browse a page's history and open an old version, so that I see what it said. (FR-87.2, FR-87.3)
- **US-90** As a guest, I compare two versions of a page, so that I see what changed. (FR-88)
- **US-91** As a space editor, I restore an old version, so that a bad edit is undone. (FR-89)
- **US-92** As a space editor, I move a page in the tree or with the Move dialog, so that the structure stays sensible. (FR-79)
- **US-93** As a page's creator or a space's admin, I move a page to the trash and restore or delete it there, so that mistakes can be undone. (FR-94)
- **US-94** As a space editor, I label a page and open a label to see its pages and issues, so that related content is found together. (FR-93)
- **US-95** As a guest, I watch a page, so that I hear about its comments. (FR-95)
- **US-96** As a space editor, I insert a live issue list from a saved filter or a typed filter, so that a page shows current work. (FR-104)
- **US-97** As a space editor, I select text and create an issue from it, so that a note becomes a task without copying. (FR-105)
- **US-98** As a member, I link a page from an issue and see the issue under the page's linked issues, so that the two point at each other. (FR-102)
- **US-99** As a guest, I see on an issue the pages that mention it, so that I find its documentation. (FR-101)
- **US-100** As a guest, I see the pages that link to a page, so that I can follow links backwards. (FR-103.2)
- **US-101** As a guest, I export a page as Markdown, so that I can take it elsewhere. (FR-152)
- **US-102** As a space editor who loses the connection, I keep typing and my text merges when it comes back, so that nothing is lost. (MP-05.6, MP-10.3)
- **US-103** As a space editor whose page is reset, trashed or hidden while I type, I am told and can copy my unsaved text, so that I keep my work. (MP-13)
- **US-104** As a space editor whose edits are rate-limited or paused, I see why at the editor and my text stays, so that I know what happened. (MP-14)

## Comments

- **US-105** As a guest, I comment on an issue with formatting and see it appear for everyone, so that we discuss the work in place. (FR-65.1, FR-65.2)
- **US-106** As a guest, I see who is typing a comment and keep my draft across a reconnect, so that the conversation feels live and safe. (FR-65.3, MP-07.2)
- **US-107** As a comment's author, I edit or delete my comment, so that I can fix what I wrote. (FR-66.1)
- **US-108** As a project lead or moderator, I hide someone's comment, so that abuse goes. (FR-66.2, DM-07)
- **US-109** As a guest, I mention someone with "@" and a picker, so that they are told. (FR-67)
- **US-110** As a guest, I comment on a page and reply to a comment, so that we discuss the page. (FR-90)
- **US-111** As a guest, I select text on a page, comment on it, and resolve it later, so that feedback sits by the words it is about. (FR-91)

## Notifications

- **US-112** As a guest, I see the unread count on the bell and in the window title, open the panel and click through to the subject, so that I catch up. (FR-110, FR-115.2)
- **US-113** As a guest, I am notified when someone assigns an issue to me, so that I know it is mine. (FR-111)
- **US-114** As a guest, I am notified when someone mentions me, with the sentence around it, so that I can answer. (FR-112)
- **US-115** As a watcher, I am notified of comments and status changes on issues I watch, so that I follow them without looking. (FR-113, FR-27.3)
- **US-116** As a page watcher, I am notified of comments on the page, so that I can answer. (FR-114)
- **US-117** As a guest, I mark one or all notifications read and dismiss one or all, so that the panel shows what is left. (FR-115.1)

## Presence, conflicts and live updates

- **US-118** As a guest, I see the faces of the people on the same issue, board, page or tree, and who is away, so that I know I am not alone. (MP-01, MP-02)
- **US-119** As a guest, I see when someone edits a description, so that I do not edit it at the same time unknowingly. (MP-07.1)
- **US-120** As a member whose field change collides with someone else's, I read who changed what and can apply mine anyway, so that no change is lost silently. (MP-08)
- **US-121** As a guest, I see my change pending, then its outcome, and get a retry when it did not go through, so that I always know where I stand. (MP-09)
- **US-122** As a guest, I see others' changes appear without a reload, without losing my focus or scroll, so that the page is always current. (MP-03)
- **US-123** As a guest, I see "Reconnecting" when the connection drops and the page catches up by itself, after a deploy too, so that I never reload by hand. (MP-10, NFR-42)

## Account and session

- **US-124** As a guest, I get a name and a face without signing up, and a private window makes another guest, so that I can try multiplayer alone. (FR-120, DM-01)
- **US-125** As a guest or an account holder, I change my display name and colour, so that others recognise me. (FR-121)
- **US-126** As a guest, I choose the theme, the style and the density, so that tickit looks the way I like. (none)
- **US-127** As staff, I log in and land on the page I asked for, so that I can moderate or administer. (FR-122)
- **US-128** As an account holder, I log out and continue as a guest, so that the next person at this browser is not me. (FR-123)
- **US-129** As an account holder, my login ends by itself after a day, so that a forgotten browser does not stay logged in. (FR-124)
- **US-130** As an account holder, I change my password, which ends my other sessions, so that a leaked password stops working. (FR-125)
- **US-131** As an account holder, I see where I am logged in and end a session, so that I can close one I left open. (FR-129)
- **US-132** As a visitor, I register an account, verify it and reset a forgotten password, so that I can log in without staff. (FR-126, FR-127, FR-128)
- **US-133** As a guest, I read what tickit stores about me on the privacy page, so that I can trust it. (DM-10.2, NFR-31)

## Moderation and admin

- **US-134** As a moderator, I see the newest content from visitors and hide any with one click, so that the demo stays clean. (DM-07.3)
- **US-135** As a moderator, I hide, restore or delete an issue, a comment, a page, a page version or an image where it is, so that I act without hunting. (DM-07.1, FR-85.2)
- **US-136** As a moderator, I pause a guest for 24 hours and lift the pause, so that a vandal stops. (DM-07.2)
- **US-137** As a moderator, I give a reason that goes into the moderation log, so that others see why. (DM-07.4, FR-156)
- **US-138** As a guest, I report an issue, a comment, a page or an image with a reason, so that moderators look at it. (DM-08)
- **US-139** As a moderator, I see open reports first and close them, so that none is forgotten. (DM-08)
- **US-140** As a site admin, I list, search and filter accounts, so that I find one. (FR-140.1)
- **US-141** As a site admin, I list the guests active in the last day with their changes, so that I see who uses the demo. (FR-140.2)
- **US-142** As a site admin, I create an account with a first password that must be changed, so that new staff can log in. (FR-141)
- **US-143** As a site admin, I make an account a moderator, an admin or neither, so that rights follow the job. (FR-142)
- **US-144** As a site admin, I deactivate and reactivate an account, so that leavers lose access at once. (FR-143)
- **US-145** As a site admin, I erase an account, so that its personal data goes while its history stays. (NFR-27)
- **US-146** As a site admin, I read the statistics of the demo and the server, so that I see its health. (FR-144)
- **US-147** As a site admin, I read the security log filtered by account and kind, so that I can trace an incident. (FR-156)
- **US-148** As a site admin, I reset the demo now and see the day's caps, so that I can clean up at once. (DM-03.1, DM-04.3)

## Demo

- **US-149** As a guest, I read the demo notice with the time to the next reset and hide it, so that I know my work is public and temporary. (DM-10.1)
- **US-150** As a guest, I get a warning ten minutes before the reset, and my open pages show the fresh seed afterwards, so that the reset never surprises me. (DM-03.2, DM-03.4)
- **US-151** As a guest, I find coherent seeded projects, issues and pages to explore, so that the demo makes sense at once. (DM-02)
- **US-152** As a guest who acts too fast, I am told to wait a moment, so that I know the limit and nothing breaks. (DM-04.2, MP-09.3)
- **US-153** As a paused guest, I am told my changes are paused while I still read, so that I understand. (DM-07.2)
- **US-154** As a guest, I am told the limit in words when my text is too long, so that I can shorten it. (DM-05.2)
- **US-155** As a guest, I see where a link in a page or comment goes before I follow it, so that I am not tricked. (DM-06.2)

## Across the app

- **US-156** As a guest, I reach projects, spaces, filters, dashboards, search, Create, the bell and my menu from every page, so that I never get lost. (FR-137)
- **US-157** As a keyboard user, I do every action without a mouse, with focus kept in dialogs and panels, so that tickit works for me. (NFR-47)
- **US-158** As a phone user, I use every page at 390 pixels, so that tickit works on my phone. (NFR-46, NFR-56)
- **US-159** As a screen reader user, I hear refusals and the unread count, and controls named for what they show, so that I can work alone. (NFR-48, NFR-45, NFR-50)
- **US-176** As an account holder, I install tickit on my phone and my desktop and open it like an app, full screen and clear of the notch, and see a plain offline page when it cannot reach the server, so that it feels like one. (FR-160)

## Instances and the API

- **US-160** As a site admin, I run tickit without `-demo`, so that only accounts log in, nothing resets and no demo notice shows. (DM-12, DM-14)
- **US-161** As a site admin, I know that a database holding real work is never reset or seeded, whatever flags a deploy passes. (DM-13)
- **US-162** As an account holder, I create a token with a name, read or read-and-write permission and an expiry on my account page, and copy it once, so that a script or an LLM acts as me. (FR-153)
- **US-163** As an account holder, I see when each of my tokens was last used and revoke one, so that a lost token stops working at once. (FR-153)
- **US-164** As an API client, I connect to `/mcp` with a token and get the tools my token may use, each with a description of when to use it. (FR-154)
- **US-165** As an API client, I list projects and who can be assigned in them, search issues with the issue list's filters, and read an issue with its comments, links and history, so that I know the state of the work. (FR-151)
- **US-166** As an API client, I create an issue, change its fields, move its status, comment and link it, and a retry with the same idempotency key creates nothing twice. (FR-151)
- **US-167** As an API client, I read what changed in a project since a time, so that I catch up without reading every issue. (FR-151)
- **US-168** As an API client, I get a conflict with the current values when a field I change changed since the version I read, by anyone, me included, so that I do not overwrite a change I have not seen. (FR-151.7)
- **US-169** As a person in the browser, I see an API client's changes live, under the name of the person whose token made them. (FR-151.10, FR-155)
- **US-178** As an API client, one of several agent sessions that share a token, I give the tickets I open my session's name, or let the project's default give it, and list the tickets of my session, so that each ticket has one session that comes back to it. (FR-157.7 to FR-157.9)
- **US-179** As an account holder, I see and change the session that owns a ticket on its page and filter the issue list by session, so that I know which session will answer it. (FR-157.7, FR-157.9)

## Gaps

### Requirements with no story

These are not things a person does in the interface: operation, security and performance rules, and what is out of scope.

- Won't for now, no story by design: FR-06, FR-30, FR-61, FR-118, FR-131 to FR-136, FR-145, FR-150, MP-12.
- Rules with no action of their own: FR-11 (numbering), FR-35 (default workflow; seen in US-15 and US-52), FR-116 (no notification for views and restarts), FR-117 (notification retention), FR-155 (author and time on every change), MP-11 (one render per shared view), DM-09 (search engines kept out).
- Non-functional: NFR-01 to NFR-20 (security), NFR-25 to NFR-30 except NFR-27, NFR-35 to NFR-44 except NFR-42 (performance), NFR-51 (language and dates; seen in every relative time), NFR-55 (browsers), NFR-60 to NFR-78 (deployment, backups, observability).

### Stories with no requirement

- **US-30** Copy an issue's link: the button exists on issues and pages; no requirement asks for it.
- **US-65** Rename and delete a dashboard: FR-60 says how a dashboard is made, not how it ends.
- **US-126** Theme, style and density: the display menu has no requirement.
- Hiding the demo notice (part of US-149): DM-10.1 says every page shows it.

### Requirements whose stories have no way in

Found in the walk (docs/ux-review.md): the requirement has code or nothing, and the interface offers no path.

- **FR-126** to **FR-128** Register, verify, reset (US-132): not built, as Q14 and Q16 decided; `/register` and `/forgot-password` answer 404.

## Top 10 changes

The ten changes with the most effect for the least work, from the walk of these stories, close docs/ux-review.md; those for the components close docs/ui-review.md. The requirement gaps this walk found besides FR-126 to FR-128 are built since: moving an issue (FR-29), bulk delete (FR-58.1, which the walk missed because a guest who administers no project is not offered it), space settings (FR-77), templates from a page (FR-92), the colour (FR-121) and a page's Markdown (FR-152).
