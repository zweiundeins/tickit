# tickit's design system

Every screen of tickit is built from `internal/ui` (templ components with plain Go props) and the stylesheets in `internal/web/static/css/`. `/design` renders every component in every state, with composed screens to copy; `/design?theme=light&style=smooth&density=compact` shows the other looks. This page says how the parts fit and how to use them.

The look: tide (a teal-cyan, hue 203) as the one signal colour, slate neutrals so that status, type and priority carry the colour on dense screens, the system face for reading, JetBrains Mono for labels, keys and counts, Pixelify Sans for display text only, and 8-bit corners that the smooth style rounds. It is a sibling of lith's site and Starbase: the same layers, the same token mechanics, the same pending pixel.

## Principles

- **Tokens, never raw values.** Components and pages read `--tk-*` tokens. No hex, no `oklch()` and no pixel sizes outside `tokens.css`, except hairlines (`1px`) and the pixel art itself.
- **No `style=` in markup.** Server HTML carries classes and data attributes. A runtime value goes through a data attribute with a rule per value (`data-hue="7"`) or through `data-style:*` from Datastar, which writes CSSOM. `TestDesign` fails on a `style` attribute.
- **Colour is never alone** (NFR-50). Types, priorities and status categories each have their own shape and their name; overdue has a warning icon and the word; a refused card shakes and says why; a diff underlines and strikes.
- **Every icon has a name.** An icon sits beside its text (`ui.Icon`, decorative), or names itself (`ui.LabeledIcon`, `ui.TypeIcon`, `ui.PriorityIcon`) and shows the name in a tooltip.
- **Focus is always visible.** A 2px ring in `--tk-focus`. Menus, the page tree, the editor toolbar and the board's card menu all work by keyboard (NFR-47).
- **Pending, then the outcome** (MP-09). A control that sent a change is read-only and `aria-busy` until the frame with its op id; one that would turn `disabled` while it has the focus is `aria-disabled` instead (`views.OffKeepFocus`), since Chromium drops the focus of an element that turns disabled, and a bar whose buttons all turn disabled after its action hands the focus on (the issue list's bulk bar to the page's box, the backlog's bar to the first moved row's box); a refusal shows next to the control in a polite live region; a request with no outcome says "This did not go through." with Retry. The attributes change at once; the look waits `--tk-pending-delay` (200 ms, lith's rule since v0.5.10), so an op acked within a tick shows nothing: the faded label and walking pixel of a busy button, a read-only field's dashed edge, a picker's or choice menu's dashed `:state(pending)`, a faded issue value, a pending card or backlog row, a control dimmed by `disabled` and the editor's saving pixel. A rule takes the delay as `transition: <property> 0s var(--tk-pending-delay)` (`allow-discrete` for a border or outline style), and a mark that appears with the state as `animation: tk-pending-wait 0s var(--tk-pending-delay) backwards`, which hides it until then. Leaving the state is immediate.
- **Data stays in the UI face.** Lane names, issue summaries, page titles and documents hold umlauts and long words; they are never set in Pixelify Sans.
- **No feature behaviour in `internal/ui`.** Components take `templ.Attributes` (`Attrs`, `RetryAttrs`, `CreateAttrs`, `ErrorAttrs`) for the Datastar wiring a feature adds. The expressions they carry themselves (in `internal/ui/expr.go`) are view behaviour: arrow keys, `aria-expanded`, Escape for tooltips. All are constants, none holds a person's value (NFR-13).

## Files and how a page loads them

| File | Layer | Holds |
| --- | --- | --- |
| `css/tokens.css` | tokens, theme | the layer order, `@font-face`, primitives, semantic tokens, the hue tokens |
| `css/starbase.css` | theme, components | `--sb-*` mapped onto `--tk-*`; Starbase components before they are defined |
| `css/base.css` | reset, base | reset, type, links, focus, selection, code, reduced motion |
| `css/layout.css` | layout | the app frame, main's widths, `.stack`, `.cluster`, `.split`, page grids |
| `css/components.css` | components | every component of `internal/ui` |
| `css/shell.css` | components | header, demo notice, sidebar, narrow-screen menu, footer |
| `css/prose.css` | components | rich text, inline issue chips, mentions, page links, diffs |
| `css/editor.css` | components | editor frame, toolbar, save status, remote carets and selections |
| `css/board.css` | components | board, lanes, cards and the states of a move |
| `css/app.css` | components | the app's own pages: home, login, privacy, 404 and 410, the person's menu, the first-visit hint, the floating notices |
| `css/utilities.css` | utilities | `.visually-hidden`, `.pixel-frame`, `.muted`, `.mono`, `.truncate` |
| `css/design.css` | components | the styleguide's own layout, loaded by `/design` only |

A page links one stylesheet. `web.BundleCSS` joins `web.Stylesheets` in the order above into `css/tickit.css`, with the font URLs rewritten to their hashed names, and `edge.Static` fingerprints, minifies and precompresses it. One request, nothing imported at runtime, and the font preloads ask for the same immutable URLs as the stylesheet. A new stylesheet goes into `web.Stylesheets`. `web.New` registers the bundle and `art/mark.svg` (the favicon, `web.Mark`), and every page links them and preloads the fonts (`views.Layout`).

The head of a page, as `/design` writes it:

```html
<html lang="en" data-tk-theme="dark" data-tk-style="pixel" data-tk-density="comfortable">
<meta name="color-scheme" content="dark">
<link rel="icon" type="image/svg+xml" href="/static/art/mark.<hash>.svg">
<link rel="preload" href="/static/fonts/jetbrains-mono.<hash>.woff2" as="font" type="font/woff2" crossorigin>
<link rel="preload" href="/static/fonts/pixelify-sans.<hash>.woff2" as="font" type="font/woff2" crossorigin>
<link rel="stylesheet" href="/static/css/tickit.<hash>.css">
<script type="importmap" nonce="…">{"imports":{"datastar":"/static/vendor/datastar-rocket.<hash>.js"}}</script>
<script type="module" src="/static/vendor/datastar-rocket.<hash>.js"></script>
<script type="module" src="/static/vendor/starbase/select/select.<hash>.js"></script>
```

`ui.Prefs{Theme, Style, Density}` gives the `<html>` attributes (`Prefs.Attrs()`) and the `color-scheme` meta (`Prefs.ColorScheme()`). The app's pages take the session's choice from its prefs row (`tabs.Prefs`; NFR-31 allows one cookie only), with `system` as the default theme; `/design` takes it from the query.

## Themes, styles and density

A theme is a `color-scheme`: every semantic token is `light-dark(light, dark)`. `data-tk-theme="dark|light|system"` works on `<html>` and on any element, so a panel can show the other theme. `data-tk-style="smooth"` sets `--tk-notch: 0` (polygons become boxes and radii take over), a 1px frame step and the UI face for display text. `data-tk-density="compact"` makes rows 1.75rem and medium controls 1.75rem.

## Tokens

The semantic tokens components read. Primitives (`--tk-slate-0` to `13`, `--tk-tide-1` to `10`) are for `tokens.css` only.

| Token | Use |
| --- | --- |
| `--tk-bg` | the page |
| `--tk-surface-1` | panels, cards, tables |
| `--tk-surface-2` | table heads, chips, counts, footers of layers |
| `--tk-surface-inset` | fields, lanes, code |
| `--tk-surface-hover`, `--tk-surface-selected` | hovered rows, selected rows |
| `--tk-surface-overlay`, `--tk-scrim` | menus and dialogs, the backdrop behind them |
| `--tk-border`, `--tk-border-subtle`, `--tk-border-strong` | edges, lines between regions, hovered edges |
| `--tk-control-border` | a field's edge (3:1 against its surroundings) |
| `--tk-text-1`, `--tk-text-2`, `--tk-text-muted` | text, secondary text, meta and hints |
| `--tk-accent`, `--tk-on-accent`, `--tk-accent-strong` | the primary fill, text on it, its hover |
| `--tk-accent-text`, `--tk-accent-edge`, `--tk-accent-subtle` | links and current items, the edge of accent fills, washes |
| `--tk-focus`, `--tk-glow`, `--tk-selection` | focus rings, glows, text selection |
| `--tk-ok`, `--tk-warn`, `--tk-danger`, `--tk-info` | status as text, each with `-subtle` for a wash |
| `--tk-on-danger` | text on a danger fill |
| `--tk-tip-bg`, `--tk-tip-text` | the inverted tooltip and name tag bubble |
| `--tk-code-*` | code blocks: bg, text, keyword, function, string, number, comment |
| `--tk-shadow-1`, `-2`, `-overlay` | small, card, overlay (one shadow without spread) |

**Hues.** An element that carries a hue sets `--h` through an attribute, and reads `--tk-hue-text`, `--tk-hue-fill`, `--tk-hue-on` (a glyph on the fill), `--tk-hue-wash`, `--tk-hue-edge` and `--tk-hue-tile`. The attributes: `data-type` (epic 295, story 145, task 235, bug 25, subtask 200), `data-prio` (low 235, medium 80, high 50, critical 22), `data-cat` (todo is neutral, progress 250, done 150), `data-hue="0"` to `"15"` (faces, carets, selections, epics and labels, 22.5 degrees apart), and a document's palette: `data-color` for text colours and statuses (red 25, orange 55, yellow 85, green 150, teal 195, blue 250, purple 300; grey and neutral are neutral as todo is) and `data-panel` for panels (info blue, note purple, warning yellow, success green, error red), from the `--tk-hue-<name>` primitives. The tokens are declared on those elements, since a custom property that refers to `--h` is resolved where it is declared.

**Space, sizes, motion.** Space is a 4px rhythm: `--tk-space-0_5` (2px) to `--tk-space-16` (4rem). Controls are `--tk-control-sm|md|lg` (28, 32, 40px), rows `--tk-row-height` (2rem). The header is `--tk-header-height` (3rem, plus the top safe-area inset in the installed app), `--tk-safe-top|right|bottom|left` the insets of a phone's notch, status bar and home indicator (`env(safe-area-inset-*)`, 0 in a browser tab, FR-160.3), which whatever sits at an edge of the screen keeps clear of, the sidebar `--tk-sidebar-width` (15rem), documents `--tk-prose-max` (46rem), pages `--tk-content-max` (80rem), the side panel `--tk-panel-width` (40rem), lanes `--tk-lane-width` (17rem, at least `--tk-lane-min`, 260px, NFR-56). Motion: `--tk-dur-1` to `5` (120 to 640ms); `--tk-ease-glide` puts things into place, `--tk-ease-snap` answers a press, `--tk-ease-zoom` opens a layer, `--tk-ease-steps` is pixel motion. `--tk-pending-delay` (200ms) is how long a pending state waits before it shows. Reduced motion turns everything off, except that wait, which is not motion. Stacking: `--tk-z-raised`, `-caret`, `-sticky`, `-dropdown`, `-overlay`, `-modal`, `-toast`, `-tooltip`.

`TestContrast` (`internal/web/contrast_test.go`) reads `tokens.css` and checks every text token on every surface at 4.5:1, focus rings and field edges at 3:1, text on washes composited over each surface, and each hue's text, fill, glyph and tile, in both themes. Change a colour and run it.

## Type scale

| Token | Size | Use |
| --- | --- | --- |
| `--tk-text-2xs` | 11px | lozenges, eyebrows (`.tk-eyebrow`), counts, keys on cards |
| `--tk-text-xs` | 12px | meta, timestamps, buttons, table heads |
| `--tk-text-sm` | 13px | table cells, cards, menus |
| `--tk-text-md` | 14px | UI body, forms, comments |
| `--tk-text-lg` | 16px | documents and descriptions |
| `--tk-text-xl` | 18px | document h3, dialog titles |
| `--tk-text-2xl` | 22px | issue summary, document h2 |
| `--tk-text-3xl` | 28px | page titles |
| `--tk-text-4xl` | 36px | display text |

`--tk-font-ui` is the system face, `--tk-font-mono` JetBrains Mono (buttons, nav links, keys, lozenges, counts, code), `--tk-font-display` Pixelify Sans (the brand, styleguide headings, empty states). Both font files are Starbase's subsets with Latin-1 letters, self-hosted with their OFL texts in `static/fonts/` (NFR-29).

## Components

Each takes a props struct; zero values are the defaults. The calls below are templ.

### Frame

```templ
@ui.Shell(ui.ShellProps{
	Header:  ui.HeaderProps{Nav: ui.MainNav("projects"), CreateFor: "create", Unread: 3,
		Notifications: notifications(), Me: me, MeMenu: meMenu(), Display: ui.DisplayProps{Prefs: prefs, Attrs: prefAttrs}},
	Sidebar: ui.SideNav(ui.SideNavProps{Title: "Website", Key: "WEB", Href: "/WEB", Sections: sections, Collapsible: true}),
	Notice:  ui.DemoNotice(ui.DemoProps{NextReset: "5 h", PrivacyHref: "/privacy"}),
	Footer:  ui.FooterProps{Links: []ui.NavItem{{Label: "Privacy", Href: "/privacy"}}},
	Width:   "full", // "", "prose" or "full"
}) {
	…the page…
}
```

The header holds the brand, Projects, Spaces, Filters and Dashboards with the current one marked, `Admin` links for those who may use them, search with its Ctrl K hint (the shortcut works on every page), Create, the bell (a button with `aria-expanded` and a polite live region `#tk-unread` for the count), the display menu and the person's menu (FR-137). Below 48rem the links and the sidebar move into a panel that the menu button opens (the sidebar's one copy moves into the panel while it is open and back when it closes, so its ids stay unique and frames reach it); below 30rem the search is an icon button that opens the field over the header, which closes when the focus leaves it or on Escape. The shell hides tooltips on Escape. `DisplayProps` takes `Href` (links) or `Attrs` (buttons that post a preference).

### Buttons and fields

```templ
@ui.Button(ui.ButtonProps{Label: "Create", Icon: "plus", Variant: ui.Primary})
@ui.Button(ui.ButtonProps{Label: "Copy link", Icon: "link", IconOnly: true, Variant: ui.Ghost, Size: ui.SizeSM})
@ui.Button(ui.ButtonProps{Label: "Save", Variant: ui.Primary, Attrs: templ.Attributes{"data-attr:aria-busy": pendingExpr}})

{{ f := ui.FieldProps{ID: "summary", Label: "Summary", Hint: "One line.", Required: true, ErrorAttrs: refusalAttrs} }}
@ui.Field(f) {
	@ui.Input(ui.InputProps{ID: f.ID, Name: "summary", DescribedBy: f.DescribedBy(), Attrs: inputAttrs})
}
```

Variants are `Primary` (one per view), `Secondary`, `Ghost` and `Danger`. A dialog's footer holds a `Secondary` Cancel first and its primary (or danger) action last. `Name` is the accessible name where it must say more than the label: an icon-only row button names its item ("Dismiss: Quick Seal moved WEB-4 to In Review"), and its tooltip keeps the label. `Command: "show-modal", CommandFor: id` opens a dialog without script. A field's message element is always present and polite, so a refusal that arrives later is read (NFR-48.2); a form that refuses in tickit's words is `novalidate`, its controls carry `aria-required` instead of `required` (so the browser paints no untouched field invalid), each refusal goes to its field (`views.FieldError`, `invalidIf`) with the focus, and the form's own outcome shows only refusals without a field; a pending input is `Readonly` (dashed). Also: `ui.Textarea`, `ui.Select` (native, for short plain lists), `ui.Checkbox`, `ui.Toggle` (role=switch), `ui.RadioGroup` (with `Segmented` for a row of choices with icons, using `ui.TypeMark` and `ui.PriorityMark` as option icons), `ui.Picker` (sb-select: searchable, several, remote) and `ui.DatePicker` (sb-date-picker). Pickers carry their own label inside the component, so they take no Field; `HideLabel` keeps it for screen readers where the page names the field already (a row of an issue's details), `Size: ui.SizeSM` makes the control as tall as a small button, and `Confirm` marks a value the server has not confirmed (dashed, `:state(pending)`). A picker always renders its `value` attribute, `value=""` included, since Starbase ignores a removed one. Typing into a single picker searches the typed text alone, whatever it showed. A single picker that opens keeps its value's label in its field, selected, so typing replaces it (Starbase v0.12.0). `Optional` on a picker shows its label beside it with a muted "(optional)", as a field's, and keeps the plain label for screen readers inside it. `ui.DatePicker` is en-GB (weeks from Monday, typed numbers day first) with `format="medium"`: it shows its date as every absolute date in tickit reads, "27 Nov 2026" (`ui.Date`, `ui.DateLayout`), and reads a date typed so, or as 27.11.2026, 27/11/2026 or ISO, with a four-digit year; its value stays ISO. One difference: the field writes September "Sept", as the browser's en-GB does, where `ui.Date` writes "Sep"; it reads both. The editor's date picker has the same attributes, and its date nodes read as `ui.Date`. Relative times stay ("5 minutes ago", `ui.Ago`). Native selects, menus and filter buttons end in the one caret `caret-down`, drawn as Starbase's pickers and choice menus draw theirs. `ui.CopyButton` (sb-copy-button) copies a text, or with `Path` the page's origin and a path, which a shared view can render without knowing the host; it says "Copied" (or `Copied`) beside itself in a polite status.

### Menus and layers

```templ
@ui.Menu(ui.MenuProps{ID: "sort", Label: "Sort by", Icon: "sort", Caret: true, Variant: ui.Secondary}) {
	@ui.MenuItem(ui.MenuItemProps{Label: "Rank", Checked: ui.Pressed(true), Autofocus: true})
	@ui.MenuSeparator()
	@ui.MenuItem(ui.MenuItemProps{Label: "Delete", Icon: "trash", Danger: true, Attrs: deleteAttrs})
}
@ui.ActionMenu(ui.ActionMenuProps{Label: "Actions", Name: "issue", Items: []ui.MenuEntry{{Value: "watch", Label: "Watch"}, {Label: "Move to", Children: lanes}}, Attrs: selectAttrs})
@ui.ChoiceMenu(ui.ChoiceProps{ID: "issue-priority", Label: "Priority", Name: "priority", Value: "high", Choices: choices, Confirm: true, Attrs: pickAttrs})
@ui.Dialog(ui.DialogProps{ID: "create", Title: "Create an issue", Size: ui.SizeLG, Footer: footer()}) { …fields… }
@ui.SidePanel(ui.PanelProps{ID: "issue", Title: summary, Lead: lead()}) { …the issue… }
@ui.Tip("Calm Lynx, away") { …a focusable anchor… }
```

`Menu` is a native popover anchored to its button: Escape and a click outside close it, the focus returns to the button, arrow keys move through items. `ActionMenu` is Starbase's sb-dropdown, for submenus; it emits `sb-select {name, value}`. `ChoiceMenu` is sb-dropdown with `type="radio"`, for one value of a short list shown with its icon or lozenge (an issue's status, priority and type): each `Choice` (`ui.PriorityChoice`, `ui.TypeChoice`) is a `<button slot="item">` with a pixel SVG marked `data-icon` and its name, which the component copies into its rows and, for the chosen one, its trigger, named "Priority: High". `ui.StatusChoice` puts the status's lozenge in place of the name, and `ui.ChoiceHeading("Move to")` heads the choices after it (`<div slot="item" data-group>`, a group named by its text). The copies sit in its shadow root, out of reach of the page's classes and data attributes, so the icons and lozenges carry part names instead: `hue` and `prio-<p>`, `type-<t>` or `status-<category>` give the hue tokens (`tokens.css`), `prio`, `type-tile`, `type-glyph`, `lozenge` and `cat` the fills and the lozenge (`components.css`); the rows' text is `::part(label)`, a heading `::part(group-label)`. `Variant: ui.Secondary` gives the trigger a secondary button's plate (the status). A pick checks the item at once; with `Confirm` it is `:state(pending)` (a dashed edge) until the server's `value` says the same, and `revert()` shows the server's value again. It emits `sb-change {name, value}`. Rows that each need the same menu share one sb-context-menu (load "context-menu"): the page renders the menu once, as a `<template data-sb-menu>` of `.tk-menu__item` buttons with `role="menuitem"` and a `data-action`, in a `sb-context-menu.tk-menu` with `data-ignore-morph`, and each row has a `ContextMenuButton` with its `ContextID` and, as attributes, the actions checked (`data-menu-checked`, on items with `data-menu-check="radio"`), hidden (`data-menu-hidden`) or disabled. The menu emits `sb-menu-action {action, contextId}`; a checked mark changes when the next frame brings the row's new attributes. The accounts in admin use it. `SidePanel` takes `TitleAttrs` for a title the open item gives (the issue panel's key). `Dialog` and `SidePanel` are modal `<dialog>`s: focus stays inside, Escape closes, the focus returns (NFR-47.2). A destructive action that needs a reason (moderation's Hide, Delete and Block) asks in a small dialog that names the thing, with the reason prefilled; `DialogProps.TitleAttrs` lets one dialog's title follow a signal (`data-text`), and `DescriptionAttrs` its line under the title (where the create page dialog puts the page), and a footer whose buttons are all hidden takes no room. A panel's body is a container of its own, so an issue laid out for a page stacks inside it. Close (and a panel's actions) come last in the markup and show in the head, so a dialog opens on its first field, or on its footer's first button when it has none (Cancel, in a confirmation); `autofocus` picks another, and `FocusTitle` opens a panel on its title (the issue panel, whose body comes with a frame).

### Navigation

```templ
@ui.Tabs(ui.TabsProps{Labels: []string{"Comments", "History"}}) {
	@ui.TabPanel("Comments") { … }
	@ui.TabPanel("History") { … }
}
@ui.TabNav("Project settings", items)
@ui.Breadcrumbs([]ui.Crumb{{Label: "Engineering", Href: "/spaces/eng", Icon: "space"}, {Label: "Release checklist"}})
@ui.Pagination(ui.PaginationProps{Page: 2, Pages: 7, Total: 312, Noun: "issues", Href: pageURL})
@ui.Tree(ui.TreeProps{Label: "Pages in Engineering", Items: items})
```

`Tabs` is sb-tabs, its selected tab marked by TabNav's underline (styled through its `tablist`, `tab`, `selected` and `panel` parts), so both say "you are here" the same way: the panels are light-DOM children in slots, so live regions inside them still morph by id; the issue's Comments, History and Activity bind `selected` to a signal (`data-attr:selected`) and set it from `sb-tab-change`. Real tabs only: navigation between pages with their own URL is `TabNav` (a project's tabs, admin's). A project's and a space's settings are tabs (`views.SettingsTabsAttrs`), whose slug goes into the address's fragment, so `/projects/WEB/settings#workflow-and-board` opens that tab.

The header's links are `ui.MainNav`; a `NavItem` with a `Menu` is a `Menu` in the header that reads as the links do (Filters, with the starred saved filters and All filters), and a plain link in the phone's menu panel. A menu that has nothing to list says why in a `.tk-menu__note` line.

`Tree` is Starbase's sb-tree on the server's nested lists (load "tree"): items with `Href` are links (Enter and a click follow them, a middle click opens a tab), the `Current` one is `aria-current="page"` and its tab stop, its branches open by themselves, and `Meta` shows muted after the label. Up and Down move, Right and Left open and close, Home and End jump. Open and closed branches are the component's own state, so frames keep what the reader opened; an `Expanded` the server changes wins. Before the bundle runs the lists show as plain links. Items without `Href`, with `Name` and `Value`, make a tree to choose from: Enter or a click selects, `sb-change {name, value}` reports it (the Move dialog). Each row's icon is a copy of the item's pixel SVG (`data-icon`), whose second shade is an attribute since the page's styles do not reach the copy. `Lazy` sends a branch without its children (`data-lazy`): opening it emits `sb-load {id}`, and the page puts a `TreeBranch` list into the item; sb-tree keeps those children when a frame sends the item lazy again.

### Long lists

```templ
@ui.VirtualList(ui.VirtualProps{ID: "activity-home-list", Label: "Recent activity", Role: "feed", Total: total, Offset: from,
	ItemSize: "var(--tk-feed-row)", Buffer: views.FeedBuffer, Step: views.FeedStep, Attrs: windowAttrs}) {
	…one element per item of the window, each one row high…
}
```

`VirtualList` is sb-virtual-scroll: a box that scrolls a list of `Total` rows of which the server rendered the window from `Offset`; `Total: -1` says the server does not know the length yet, and the window that reaches the end brings it. Every item is exactly one row of `ItemSize`, px or a CSS length such as a token, which the component measures and measures again when it changes. When the reader scrolls past the window the component emits `sb-window {offset, count}`, and the feature answers with a frame of another window; with `Step` the windows it asks for start and end on a multiple of it, so readers at about the same place ask for the same window and the server renders it once for them. `Role: "feed"` hands the semantics to the host (articles with `aria-posinset` and `aria-setsize`, `-1` while the total is unknown: the ARIA feed pattern), and the component gives it the feed's keys: Page Down and Page Up move the focus to the next and the previous article, also to one whose window is still on its way, Ctrl+End and Ctrl+Home to the Tab stop after and before the feed. Without a role it is a list named by `Label`. Before the bundle defines it, the window scrolls as a plain box. The activity feeds use it through `views.FeedWindow` (docs/architecture.md, "Activity and the home page"): rows of `--tk-feed-row` in a box of `--tk-feed-height`, one line of who did what with the subject cut short, one of the time and the quote, windows of 50 entries on a step of 10 (`views.FeedStep`: the rounding adds up to 9 entries at each end, well inside the window of 50 the server sends), and `static/feed/feed.js` for "Newer activity", which shows once entries arrived above the reader's place and leads back to the newest. Short lists stay plain (`ui.Feed`, tables, `ui.Pagination` for search results).

### Tables

```templ
@ui.Table(ui.TableProps{Caption: "Open issues", HideCaption: true, Sticky: true}) {
	<thead><tr>@ui.SortHeader(ui.SortProps{Label: "Priority", Dir: "descending", Attrs: sortAttrs})…</tr></thead>
	<tbody><tr aria-selected="true">…</tr></tbody>
}
```

Plain tables (NFR-50). In cells: `.tk-key` for keys, `.tk-grow` for the column that takes the room and cuts its text, `.tk-num` for numbers, `.tk-cell` for a face beside a name. A select in a cell is as wide as its longest option, and the tooltips of the row's last cell open towards the start. The table scrolls sideways inside its region on narrow screens.

### People

```templ
@ui.Avatar(ui.AvatarProps{Person: ui.Person{Seed: id, Name: "Sunny Otter"}, Size: ui.SizeMD})
@ui.PresenceRow(ui.PresenceProps{Label: "People on this board", People: entries})
@ui.Byline(ui.BylineProps{Person: p, Verb: "edited", At: t, Now: now})
@ui.Mention(id, "Sunny Otter", "/people/"+id)
```

`ui.FaceOf(seed)` draws lith's identicon from the person's id: a mirrored 5 by 5 face and one of sixteen hues, which their caret and selection share. `Person.Hue` sets a person's own hue in its place (a seeded person's); app code makes a `ui.Person` with `views.UIPerson`, which always passes the stored hue, an index of 0 to 15 like `data-hue`. Sizes: `SizeXS` 1rem, `SizeSM` 1.5rem, `SizeMD` 2rem, `SizeLG` 3rem. `Person.Away` dims a face, `Person.Deactivated` greys it; `Photo` replaces the face in the same tile. A name in running text, a feed or a byline links to the person's page with `views.WhoLink` (bold, underlined on hover and focus; a deleted person's is plain). `PresenceRow` starts with a "Here now" caption, from the stylesheet so a frame that patches the row keeps it, puts the viewer first and outlined, shows eight faces and then "+n", marks editors with a pencil, and gives each face its name, tab count and state on hover and focus; it announces nothing by itself (MP-02, NFR-48.2). With `Shared: true` (and an `ID`) the row is the same for every viewer, as a shared view renders it: every face carries `data-who`, those after the eighth `data-overflow`, and the document's own style orders, outlines and reveals the viewer's face (`views.Presence`).

### Issues

```templ
@ui.TypeIcon(ui.Bug)                  // names itself, with a tooltip
@ui.TypeLabel(ui.Story)               // icon and name
@ui.PriorityIcon(ui.High)
@ui.StatusLozenge("In Review", ui.InProgress)
@ui.StatusLozenge("Blocked", ui.Attention) // a status that needs attention: the warning hue and a "!" marker, whatever its category
@ui.StatusLozenge("Won't Do", ui.Dropped)  // a dropped Done status: neutral, muted text and a cross, so it does not read as a success
@ui.IssueChip(ui.IssueChipProps{Key: "WEB-12", Summary: s, Type: ui.Bug, Status: "In Review", Category: ui.InProgress, Href: "/WEB-12"})
@ui.Label("a11y", "/issues?label=a11y")
@ui.Due(due, now, overdue)
@ui.Points("3")
@ui.Progress(5, 8, "Board v1")
```

The key of an issue whose status is in the Done category carries `data-done`, wherever it shows: chips (`IssueChipProps.Done`, or a `Category` of Done), cards (`CardProps.Done`), crumbs (`Crumb.Done`), table cells and lists. A board's column of Done statuses alone marks its list instead (`LaneProps.Done`, `data-done-keys`), which costs a frame of a hundred cards a few bytes rather than one mark a card (NFR-37.1). One rule in `utilities.css` strikes it and mutes it, the type icon stays as it is (FR-11.4). The strike is visual only: where the status does not show beside the key, `ui.DoneNote()` after it says ", done" to a screen reader. `IssueChipProps.Glyph` draws the type as a mask of `ui.Glyphs`, for rows that repeat chips (a feed's window). `IssueChip`, `Mention` and `PageLink` render the same elements as documents (`a.issue-chip[data-key]`, `a.mention[data-person]`, `a.page-link[data-page]`, see docs/editor.md), so one stylesheet serves both. A chip of a deleted or unknown issue says so (`State: ui.ChipDeleted`).

### Board

```templ
@ui.Board(ui.BoardProps{Label: "Board of Website"}) {
	@ui.Lane(ui.LaneProps{ID: "lane-review", Name: "In Review", Category: ui.InProgress, Count: 5, WIP: 4, CreateAttrs: createAttrs}) {
		@ui.Card(ui.CardProps{Key: "WEB-12", Summary: s, Href: "/WEB-12", Type: ui.Bug, Priority: ui.High,
			Assignee: &sunny, Labels: labels, Due: due, Now: now, Epic: "Board v1", Points: "3",
			State: ui.CardRefused, Note: "Sunny Otter moved WEB-12 to In Review first.", MenuID: "card-menu"})
		@ui.DropMarker()
	}
}
@ui.CardMenu(ui.CardMenuProps{ID: "card-menu", Lanes: lanes, Attrs: menuAttrs})
```

A board of many cards uses `ui.BoardCard` instead, in a Board with Class `tk-board--flat`: the same parts flat in one list item, its type, priority and icons drawn as masks of the stylesheet `ui.Glyphs()` writes once in the page (`<i data-type="bug">`, `<i data-prio="high">`, `<i data-cat>`, `.tk-icon-glyph[data-icon]`) and its faces as masks of `ui.FaceStyles(people)` in the frame (`.tk-av[data-face]`), so a hundred cards fit in 60 KB (NFR-37.1). `LaneProps.Lean` draws a lane's head the same way. A card shows every part of FR-40.2. Its summary links the issue and the whole card takes the click; the grip is the touch handle; "…" opens the board's one `CardMenu` (Move to each lane, Move up, Move down, Open), the keyboard's way to move a card (FR-41.2). The menu's items carry `data-lane`, `data-move` and `data-open`, and the button that opened it carries `data-card`: one delegated handler on the menu reads both. `State` is `CardPending` (faded, the pixel walking), `CardRefused` (a shake, `Note` under it), `CardLanded` (a glow that cools), `CardPicked` (raised, keyboard) or `CardDragged` (a hole). A lane over its limit says so in words. `Lane.Target` lights the lane a drag is over. Lanes scroll sideways at 260px or more.

### Selection bars

A page whose rows people select for one action (the issue list's bulk edit, the backlog's moves) shows the actions in a `.tk-selbar` inside a `.tk-selbar__dock` after the rows: hidden until a row is selected (and while a change for the selection is on its way), then sticky at the bottom of the screen with "n issues selected" (`views.Selected`) and the actions; what an action did shows in the dock above the bar. The count is said by a polite region outside the bar, which is on the page from the start. A bar that hides with the focus in it hands the focus on first (the list's to the page's box, the backlog's to the first moved row's box).

### Filter bars

The issue list shows its text box, the first four filters (Project, Status, Assignee, Type) and "More filters"; every filter is a section of one popover, which shows the section of the button that opened it (`data-only`), and all of them as a sheet from the bottom of the screen below 48rem, under one "Filters" button. The filters in use show as chips under the bar (`static/list.js`), each with a button that removes it; a removed chip hands the focus to the next one, else the previous, else the text box. The board's quick filters name their groups ("Assignee", "Type") in muted text before them.

### Feedback

```templ
@ui.Notice(ui.NoticeProps{Tone: ui.ToneDanger, Live: true, Action: ui.Button(ui.ButtonProps{Label: "Use Critical anyway", Size: ui.SizeSM, Attrs: retryAttrs})}) {
	<p>Sunny Otter changed the priority to High 5 seconds ago. Your Critical was not saved.</p>
}
@ui.Outcome(ui.OutcomeProps{Kind: ui.OutcomeRefused, Text: "Move the 4 child issues first."})
@ui.Outcome(ui.OutcomeProps{Kind: ui.OutcomeFailed, RetryAttrs: retryAttrs})
@ui.Toasts(ui.ToastsProps{Toasts: toasts})
@ui.EmptyState(ui.EmptyProps{Icon: "board", Title: "Nothing on the board", Text: t, Action: create})
@ui.Skeleton("card", 3)
@ui.Stats([]ui.Stat{{Label: "Overdue", Value: "3", Tone: ui.ToneDanger}})
@ui.Feed("Notifications") { @ui.FeedItem(ui.FeedItemProps{Person: p, At: t, Now: now, Unread: true}) { … } }
@ui.Kbd("Ctrl", "K")
@ui.RelativeTime(t.In(zone), now)
```

The conflict of MP-08.3 is a danger `Notice` beside the field with the retry as its action; the person's value stays in the field. `Outcome` is a polite live region (a failure is an alert). `Toasts` is for an outcome that has no field or region left to sit by: a dialog that closed with it ("Saved. It is in Filters now.", with an Open Filters link: `Toast.Href` and `Label`), news from elsewhere; its status light has a shape per tone (a dot for info, a check, an exclamation mark, a cross), so the tone does not rest on colour alone (Starbase's parts `light` and `light-<variant>`). Never for a refusal: that stays beside its field, as MP-08's conflict does. The first-visit hint is a `Notice` at the end of the window on the first page a tab opens; it steps aside on the next page until the next visit, and Dismiss ends it for the session. An `EmptyState` speaks to whoever can fill it: a new dashboard tells its owner to add the first gadget above, and everyone else that its owner adds them. `RelativeTime` writes English text and the absolute date, time and zone in its title (NFR-51); the zone is `t`'s location. Its text is the server's at render time.

### Charts

```templ
@ui.CountBars("Website by status", []ui.CountBar{{Label: "In Review", Category: ui.InProgress, Count: 5, Href: href}})
@ui.DayChart("Created and resolved per day", days) // []ui.DayPair{{Day, Created, Resolved}}
```

Dashboards' gadgets (FR-60). `CountBars` is a table whose rows carry a bar: the status's marker and name, the bar (decorative, `aria-hidden`) and the count as text, so a screen reader reads a table and colour is never alone. `DayChart` is two series on one axis, created plain and resolved hatched (texture as well as hue), with a legend that names them, each day's numbers in its tooltip, and the same numbers in a table under "Show as a table". Marks read `--tk-hue-chart`, a hue's step inside the dataviz checks' lightness band in both themes (validated with the dataviz skill's `validate_palette.js`: created is `data-hue="11"`, resolved `data-cat="done"`); sizes are steps of 5 % from `data-w` and `data-h`, never `style=`.

### Editor

```templ
<div class="tk-editor">
	<div class="tk-editor__bar">
		@ui.EditorToolbar("Formatting", ui.DefaultToolbar)
		@ui.EditorStatus(ui.Saving)
	</div>
	<sb-rich-editor …><div class="pm-mount prose" data-ignore-morph data-ignore></div></sb-rich-editor>
</div>
```

The toolbar is `role=toolbar` with one tab stop and Left and Right along it; every button has a name, a shortcut in `aria-keyshortcuts` and `aria-pressed` for marks and blocks (NFR-49). It holds no native selects: a choice is a menu inside the toolbar (a button with a caret that opens a list with the current choice checked: smaller headings, text colour), the groups for a table, a panel and a code block's language show only while the caret is in one, and everything that inserts something sits in one named Insert menu. `ui.ToolButton` takes `Text` (a text button) and `Menu` (its items). The editor's popovers use the `tk-btn` look, the first button primary. A page that shows its own save state (a page's "Saved" beside Done) hides the editor's with `::part(saved)`. sb-rich-editor keeps its toolbar and status in its shadow root and follows these classes and tokens. Other editors' carets and selections are ProseMirror decorations in the light-DOM mount: `<span class="tk-caret" data-hue="7"><span class="tk-caret__tag">Sunny Otter</span></span>` (add `data-idle` to hide the tag, MP-06.3) and `<span class="tk-remote-sel" data-hue="7">`. Both are hidden from screen readers.

### Prose

A wiki page's outline is Starbase's `sb-toc` in `.wk-outline` (wiki.css): its `--sb-*` colours, fonts and notch come from tickit's tokens, it is a 13rem column from a 100rem viewport and a sticky compact bar above the text below that, where headings get a larger `scroll-margin` so a jump lands below the bar.

`.prose` styles exactly the HTML of a document (docs/editor.md): `h2` to `h6` and `p[role=heading][aria-level="7"]` for headings, `div.doc-panel[data-panel]` (its kind's hue as wash and edge, and its pixel icon as a mask, `ui.IconMask`, which `TestProsePanelIcons` checks), `nav.doc-toc`, `span.doc-status` (a `.tk-lozenge` in `data-color`'s hue), `span.doc-color[data-color]`, `pre[data-language] > code` with the language in a tab, `ul.task-list > li.task-item[data-checked]`, `figure.doc-image > img`, tables with a header row, the inline references, `span.link-unsafe`, and `ins.diff-ins` / `del.diff-del` for version compare (FR-88). `.prose--small` is for comments.

## Starbase components

`cmd/vendor-starbase` copies components from a Starbase checkout: it reads `static/vendor/starbase/pins.json`, copies each component's module and those of the components it renders, the fonts with their OFL texts and Starbase's MIT licence, and writes `lock.json` (the commit and each file's SHA-384) and `VERSION`. It refuses a checkout with uncommitted changes in what it copies, and one whose Datastar build is another Datastar or Rocket release than the one tickit serves, lith's (`lith/datastar`). `TestVendored` checks the files against the lock.

```sh
go tool task vendor-starbase STARBASE=/develop/starbase
```

Vendored (Starbase v0.13.0, 5137d77; `lock.json` records the release): `context-menu`, `copy-button`, `date-picker`, `dropdown`, `popover`, `select`, `tabs`, `toast`, `toc`, `tree`, `virtual-scroll`. The modules stay as Starbase wrote them; `edge.Static` minifies them in production. A page loads a component by naming it in `Page.Components` (`web.StarbaseScripts` adds the modules it renders, in order, after the import map); `/design` loads them all.

The `internal/ui` components and the views write the elements through Starbase's typed templ wrappers (`github.com/zweiundeins/starbase/templ/sb`: `sb.Select`, `sb.Dropdown` and the others), for the markup only, at the same release as the vendored modules (`templ/v0.13.0`). Pages never use `sb.Imports` or `sb.Tracked`: the scripts stay the vendored modules above, and Datastar is lith's, loaded once. `render` collects what the wrappers render (`sb.Collect`) and logs an error for a component the page's `Components` does not load; `TestPagesLoadTheirComponents` follows the seeded site's links and fails on one. `Components` still names what frames bring later (the issue panel on a board), which the first render does not hold. `TestVendored` checks that the wrappers belong to the vendored release (`sb.Release`), were made for the vendored Datastar and know every vendored component.

Where the app uses them:

| Component | `internal/ui` | Used on |
| --- | --- | --- |
| sb-tabs | `ui.Tabs` | the issue's Comments, History and Activity, on its page and in the side panel (the issue page, board, backlog, issue list, search: `web.panelComponents`) |
| sb-virtual-scroll | `ui.VirtualList` | the activity feeds of the home page, a project's Activity tab and a space's overview (`views.FeedWindow`, `web.feedComponents`) |
| sb-tree | `ui.Tree` | a space's page tree beside its pages (`views.PageTree`, `web.treeComponents`), and the places of a page's Move dialog |

The other lists stay plain on purpose: a person's page and a dashboard's activity gadget show 20 and 10 entries, the moderation page the newest 50, search results are pages of a ranked result with numbered links, and an issue's History and Activity are part of the issue's one view, which renders them whole.

Where the app uses them (the styleguide shows them all):

| Component | Wrapper | Pages |
| --- | --- | --- |
| sb-select | `ui.Picker` | an issue's assignee and epic (page and panel), the create dialog's project and assignee, the issue list's Assignee and Reporter filters (several, in their popovers) and its bulk bar's Assign (in a popover, emptied after each choice), a project's lead and the member to add in its settings, a dashboard gadget's project and saved filter |
| sb-date-picker | `ui.DatePicker` | an issue's due date, the issue list's Due, Created and Resolved ranges (From and To), a sprint's start and end |
| sb-copy-button | `ui.CopyButton` | "Copy link" on an issue (page and panel) and on a page in view |
| sb-toast | `ui.Toasts` | the issue list: a saved filter, once its dialog closed |
| sb-dropdown | `ui.ChoiceMenu`, `ui.ActionMenu` | an issue's status, priority and type (page and panel: `web.issueComponents`); `ActionMenu` on `/design` only |
| sb-context-menu | `ui.ContextMenuButton` | the accounts' row menu in admin: one menu for every row, the row's role checked, Reactivate, Deactivate and Erase as they apply (a page of 50 accounts went from 472 KB to 67 KB) |

Native selects stay for short fixed lists in forms: priority and type in the create dialog, category, roles, a workflow's statuses and columns. The other hand-made menus stay. The board's card menu is one menu for every card already (NFR-37, `TestBoardFrameSize`), and the columns a card may not go to come from the rules the lanes carry, which sb-context-menu would need on every card as `data-menu-hidden`. These stay `ui.Menu`: the issue's sprint menu (a list with hints) and components menu (several values), the bulk bar's menus, "Set priority" among them (actions for the selection with no current value, one per list), and the saved filters' menus (links).

The issue's pickers and choice menus sit in the frame of the shared view `issue:<id>`: a frame updates their `value` and `options` attributes, which never touches the open list, the typed search or the focus inside the shadow root (MP-03.3). The frame's `sb-change` handler sends the field with the version the page showed when the picker took the focus or the menu opened (`sb-open`, MP-08.2). The outcome ends the pending state: an accepted value comes back as the server's `value`; a refused one, whose `value` may come back unchanged, calls `revert()` when the op's outcome arrives (`issueSettle`), never on a status. Starbase's `rev` (v0.11.0) cannot take its place: a refusal touches only the tab's row, so no frame of the shared view comes with it, and a `rev` that moved on a refusal would need the view rendered per tab. After a conflict a picker keeps the person's value for "Use it anyway", while a choice menu shows the server's, the notice beside it the person's, and "Use Critical anyway" checks Critical pending again.

Not vendored, on purpose: dialogs and the side panel are native `<dialog>`s (sb-modal, sb-drawer), tooltips are CSS with an Escape hush (sb-tooltip), disclosures are `<details>` (sb-details), notices are markup (sb-alert), and sb-relative-time's title lacks the time zone NFR-51 asks for. Starbase's components read `--sb-*`, which `starbase.css` maps onto tickit's tokens, so themes and the smooth style reach them.

## Do and do not

- Do read semantic tokens. Do not use primitives or raw colours outside `tokens.css`.
- Do pass runtime values as data attributes. Do not write `style=`.
- Do give every type, priority and status its shape and name. Do not show colour alone.
- Do name every icon, as text beside it or as its label. Do not leave an icon-only control without `aria-label`.
- Do keep the focus ring. Do not set `outline: none` without a visible replacement.
- Do mark a sent control pending and end it with its outcome. Do not show a result before the server renders it.
- Do put a refusal next to its control. Do not put an outcome in a toast while its field or region is still on screen.
- Do keep Datastar expressions in Go constants that read ids from the element. Do not put a person's value in an expression.
- Do set data in the UI face. Do not set names, titles or documents in Pixelify Sans.
- Do put behaviour on a container and delegate (the card menu). Do not repeat an expression on a hundred cards.

## Adding an icon

1. Draw it in `internal/ui/sprites.go` as 16 rows of 16 characters: `#` a pixel, `+` a pixel in the second tone, `.` nothing. Keep a pixel of margin and two-pixel strokes where the shape allows.
2. Give it a plain name; add an alias in `aliases` if a tracker word fits better (`overdue` for `warning`).
3. Run `go test ./internal/ui`: a sprite of the wrong size fails at init. Look at it on `/design#icons` at 16 and 32 pixels, in both themes.

Issue type glyphs are in `typeGlyphs` (drawn in `--tk-hue-on` on the notched tile), priorities in `prioGlyphs` (each its own shape: `TestIcons` checks), status markers in `catMarkers` on a grid of 10 (`attention` and `dropped` among them; a lozenge drawn without its marker, as a document's chip, gets theirs from components.css).

## Testing what you build

- `TestContrast` for any colour change.
- `TestDesign` renders `/design` in three looks: no `style` attribute, `lang="en"`, the import map with the CSP nonce, the bundle with hashed fonts.
- Look at it: `go run ./cmd/tickit -dev -demo -addr 127.0.0.1:18090`, then `/design?theme=light`, `?style=smooth`, and at 375 pixels wide.
