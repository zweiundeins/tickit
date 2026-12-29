package tracker

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith-coedit/collab"
	"github.com/zweiundeins/lith/writer"
)

// dump is every row of a table, in order, as text.
func (e *env) dump(table string) string {
	e.t.Helper()
	sel := "*"
	if table == "issue_doc" { // a fold moves the checkpoint, and the ref of a head it folded: the head documents are compared instead
		sel = "issue_id, epoch, version, bytes, blocks, last_at"
	}
	rows, err := e.DB.R.Query(`SELECT ` + sel + ` FROM ` + table + ` ORDER BY 1, 2, 3`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var b strings.Builder
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			e.t.Fatal(err)
		}
		for i, v := range vals {
			if s, ok := v.([]byte); ok {
				v = string(s)
			}
			fmt.Fprintf(&b, "%s=%v ", cols[i], v)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

var projectionTables = []string{"projects", "statuses", "board_columns", "components", "sprints", "issues", "issue_labels", "labels", "issue_links", "issue_watchers", "issue_pages", "comments", "issue_doc", "issue_history", "issue_history_heads"}

// FR-155.2: rebuilding every read model from the stored events yields the
// same tables. FR-155.1: every event has its actor, time and op id.
func TestRebuild(t *testing.T) {
	e := newSearch(t)
	web1, web2, web3, web4 := e.ids["WEB-1"], e.ids["WEB-2"], e.ids["WEB-3"], e.ids["WEB-4"]
	epic := e.issue(sunny, CreateIssue{Project: e.web, Type: Epic, Summary: "Epic"})
	e.must(SetParent{By: e.by(sunny), Issue: web2, Seen: 1 << 40, Parent: epic})
	sub := e.issue(sunny, CreateIssue{Project: e.web, Type: Subtask, Parent: web2, Summary: "Sub"})
	e.must(SetType{By: e.by(sunny), Issue: web3, Seen: 1 << 40, Type: Bug})
	e.must(Move{By: e.by(sunny), Issue: web4, Status: StatusInProgress, After: web1, Seen: 1 << 40})
	e.must(Move{By: e.by(sunny), Issue: web1, Before: web2, Seen: 1 << 40})
	e.must(SetDescription{By: e.by(sunny), Issue: web1, Description: PlainDoc("Now with words, a < b & c")})
	// FR-15: a co-edited description, a version of it, its fold.
	for i := range collab.Checkpoint + 3 {
		e.commitDesc(rainy, web2, e.descState(web2).Version, fmt.Sprintf("r%d", i), steps(insert(1, "<&>")))
	}
	e.must(CutDescriptions{At: e.now})
	e.must(&FoldDescriptions{At: e.now.Add(collab.FoldAfter + time.Hour)})
	e.commitDesc(sunny, web2, e.descState(web2).Version, "after-fold", steps(insert(1, "y")))
	e.must(SetDue{By: e.by(sunny), Issue: web1, Seen: 1 << 40, Due: "2026-12-24"})
	// FR-157.7, FR-157.8: a session set and changed, a project's default given to a new issue.
	e.must(SetSession{By: e.by(sunny), Issue: web1, Seen: 1 << 40, Session: "tickit"})
	e.must(SetSession{By: e.by(sunny), Issue: web1, Seen: 1 << 40, Session: "south"})
	dflt := "libretto"
	e.must(EditProject{By: e.by(admin), Project: e.app, DefaultSession: &dflt})
	e.issue(sunny, CreateIssue{Project: e.app, Summary: "With the default"})
	e.must(SetPoints{By: e.by(sunny), Issue: web1, Seen: 1 << 40, Points: ptr(8)})
	e.must(SetEstimate{By: e.by(sunny), Issue: web1, Seen: 1 << 40, Estimate: ptr(60)})
	e.must(SetRemaining{By: e.by(sunny), Issue: web1, Seen: 1 << 40, Remaining: ptr(30)})
	e.must(SetSummary{By: e.by(sunny), Issue: web1, Seen: 1 << 40, Summary: "Fix the login for good"})
	e.must(SetLabels{By: e.by(sunny), Issue: web1, Add: []string{"auth"}, Remove: []string{"ux"}})
	e.must(DefineComponent{By: e.by(admin), Project: e.web, Name: "Cart", Description: "The cart"})
	e.must(SetComponents{By: e.by(sunny), Issue: web2, Add: []string{"Cart", "Search"}})
	e.must(RemoveComponent{By: e.by(admin), Project: e.web, Name: "Search"})
	e.must(SetWIPLimit{By: e.by(admin), Project: e.web, Status: StatusInReview, Limit: 2})
	e.must(LinkIssues{By: e.by(sunny), Issue: web1, Type: Blocks, Other: web4})
	e.must(LinkIssues{By: e.by(sunny), Issue: web1, Type: Duplicates, Other: e.ids["APP-1"]})
	e.must(UnlinkIssues{By: e.by(sunny), Issue: web1, Type: Duplicates, Other: e.ids["APP-1"]})
	page1, page2 := NewID(), NewID() // FR-102
	e.must(LinkPage{By: e.by(sunny), Issue: web1, Page: page1, Title: "Plan"})
	e.must(LinkPage{By: e.by(sunny), Issue: web1, Page: page2, Title: "Notes"})
	e.must(LinkPage{By: e.by(sunny), Issue: web1, Page: page2, Unlink: true})
	e.must(Watch{By: e.by(rainy), Issue: web3, Watch: true})
	e.must(Watch{By: e.by(sunny), Issue: web3, Watch: false})
	c := e.result(AddComment{By: e.by(sunny), Issue: web1, Body: PlainDoc("First")})["id"]
	e.must(EditComment{By: e.by(sunny), Comment: c, Body: PlainDoc("First, edited")})
	e.must(HideComment{By: e.by(moderator), Comment: c, Hidden: true, Reason: "spam"})
	e.must(HideComment{By: e.by(moderator), Comment: c, Hidden: false})
	e.must(DeleteComment{By: e.by(sunny), Comment: c})
	sp2 := e.result(CreateSprint{By: e.by(sunny), Project: e.web, Name: "S2", Goal: "More"})["id"]
	e.must(SetSprint{By: e.by(sunny), Issue: web4, Seen: 1 << 40, Sprint: e.sprint})
	goal := "Ship the cart"
	e.must(StartSprint{By: e.by(sunny), Project: e.web, Sprint: e.sprint, End: "2026-10-30", Goal: &goal}) // US-47
	e.must(CompleteSprint{By: e.by(sunny), Project: e.web, Sprint: e.sprint, MoveTo: sp2})
	e.must(DeleteIssue{By: e.by(admin), Issue: sub})
	e.must(HideIssue{By: e.by(moderator), Issue: web3, Hidden: true, Reason: "spam"}) // DM-07.1
	e.must(HideIssue{By: e.by(moderator), Issue: web2, Hidden: true})
	e.must(HideIssue{By: e.by(moderator), Issue: web2, Hidden: false})
	e.must(MoveToProject{By: e.by(admin), Issue: web4, Project: e.app, Status: StatusSelected})
	name, desc := "Web shop", "The storefront"
	e.must(EditProject{By: e.by(admin), Project: e.web, Name: &name, Description: &desc})
	// FR-159.2: a category set, and cleared by its deletion.
	cat := e.result(CreateProjectCategory{By: e.by(siteAdmin), Name: "Clients"})["id"]
	e.must(EditProject{By: e.by(admin), Project: e.web, Category: &cat})
	e.must(EditProject{By: e.by(admin), Project: e.app, Category: &cat})
	e.must(DeleteProjectCategory{By: e.by(siteAdmin), Category: cat})
	cat = e.result(CreateProjectCategory{By: e.by(siteAdmin), Name: "Shops"})["id"]
	e.must(EditProject{By: e.by(admin), Project: e.web, Category: &cat})
	e.must(ArchiveProject{By: e.by(admin), Project: e.arc, Archived: false})
	// FR-36, FR-37, FR-43: the workflow and the board as an Admin sets them.
	e.result(AddStatus{By: e.by(admin), Project: e.web, Name: "In QA", Category: InProgress})
	e.must(SetStatus{By: e.by(sunny), Issue: web1, Seen: 1 << 40, Status: "in-qa"})
	e.must(SetStatusCategory{By: e.by(admin), Project: e.web, Status: "in-qa", Category: Done})
	e.must(SetStatusAttention{By: e.by(admin), Project: e.web, Status: StatusInReview, Attention: true})
	e.must(SetStatusAttention{By: e.by(admin), Project: e.web, Status: "in-qa", Attention: true})
	e.must(SetStatusDropped{By: e.by(admin), Project: e.web, Status: "in-qa", Dropped: true}) // FR-157.10
	e.result(AddStatus{By: e.by(admin), Project: e.web, Name: "Duplicate", Category: Done, Dropped: true, Column: StatusDone})
	e.must(RenameStatus{By: e.by(admin), Project: e.web, Status: StatusInReview, Name: "Code review"})
	e.must(MoveStatus{By: e.by(admin), Project: e.web, Status: StatusToDo, Earlier: true})
	e.must(SetTransitionRule{By: e.by(admin), Project: e.web, Status: StatusDone, From: []string{StatusInReview, StatusBlocked}})
	e.must(MapStatus{By: e.by(admin), Project: e.web, Status: StatusBacklog, Column: StatusToDo})
	e.must(EditColumn{By: e.by(admin), Project: e.web, Column: StatusToDo, Name: "Open", Limit: 4})
	e.must(AddColumn{By: e.by(admin), Project: e.web, Name: "Later"})
	e.must(MoveColumn{By: e.by(admin), Project: e.web, Column: StatusDone, Earlier: true})
	e.must(RemoveColumn{By: e.by(admin), Project: e.web, Column: StatusSelected})
	e.must(RemoveStatus{By: e.by(admin), Project: e.web, Status: StatusBlocked, MoveTo: StatusInProgress})
	e.must(RemoveStatus{By: e.by(admin), Project: e.web, Status: "in-qa", MoveTo: StatusInProgress})
	// FR-07: a key change, of the project an issue moved into too, and one taken back.
	e.must(ChangeProjectKey{By: e.by(siteAdmin), Project: e.app, Key: "MOB"})
	e.must(ChangeProjectKey{By: e.by(siteAdmin), Project: e.web, Key: "SHOP"})
	e.must(ChangeProjectKey{By: e.by(siteAdmin), Project: e.web, Key: "WEB"})

	before := map[string]string{}
	for _, tb := range projectionTables {
		before[tb] = e.dump(tb)
		if before[tb] == "" {
			t.Errorf("%s is empty: the test covers too little", tb)
		}
	}
	e.sameHistory(t)
	head := e.descHead(web2)
	collab.ResetCaches()
	e.must(writer.Func(func(tx *writer.Tx) error {
		if _, err := tx.Exec(`UPDATE lith_projections SET version = version + 100 WHERE name LIKE 'tracker_%'`); err != nil {
			return err
		}
		for _, tb := range projectionTables {
			if _, err := tx.Exec(`DELETE FROM ` + tb); err != nil {
				return err
			}
		}
		return nil
	}))
	r := e.Run(t, Store())
	// Run may return before the runner has read its projectors.
	for deadline := time.Now().Add(10 * time.Second); ; {
		ps, live := r.Stats().Projectors, true
		for _, p := range ps {
			live = live && p.Status == "live"
		}
		if live && len(ps) == len(Parts()) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not rebuilt: %+v", ps)
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, tb := range projectionTables {
		if got := e.dump(tb); got != before[tb] {
			t.Errorf("%s rebuilt differs:\n%s\nwas\n%s", tb, got, before[tb])
		}
	}
	collab.ResetCaches()
	if got := e.descHead(web2); got != head {
		t.Errorf("the description rebuilt %q, was %q", got, head)
	}
	e.readsAfterRebuild(t)
	var missing int
	e.View(t, func(tx *sql.Tx) error {
		return tx.QueryRow(`SELECT count(*) FROM lith_events WHERE stream IN ('project', 'issue', 'comment', 'issuedoc')
			AND (actor IS NULL OR causation IS NULL OR at = 0)`).Scan(&missing)
	})
	if missing != 0 {
		t.Errorf("FR-155.1: %d events lack an actor, an op or a time", missing)
	}
}

// readsAfterRebuild runs the board and the lists that walk an index of
// issues, which a rebuild renamed to x__vN (FR-155.2, NFR-39).
func (e *searchEnv) readsAfterRebuild(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	var renamed int
	e.View(t, func(tx *sql.Tx) error {
		return tx.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE type = 'index' AND tbl_name = 'issues' AND name LIKE '%\_\_v%' ESCAPE '\'`).Scan(&renamed)
	})
	if renamed == 0 {
		t.Fatal("the rebuild renamed no index of issues: the test covers too little")
	}
	b, err := Board(ctx, e.DB.R, e.web, Filter{}, e.now)
	if err != nil || len(b.Columns) == 0 {
		t.Errorf("the board after a rebuild: %d columns, %v", len(b.Columns), err)
	}
	if _, err := Board(ctx, e.DB.R, e.web, Filter{Text: "login"}, e.now); err != nil {
		t.Errorf("the filtered board after a rebuild: %v", err)
	}
	readable := []string{e.web, e.app}
	for i, q := range []Query{
		{Readable: readable},
		{Readable: readable, Sort: Sort{By: SortUpdated, Desc: true}},
		{Readable: readable, Filter: Filter{Text: "login"}},
		{Readable: readable, Me: sunny.ID, Filter: Filter{Assignees: []string{Me}}},
	} {
		if _, err := Search(ctx, e.DB.R, q); err != nil {
			t.Errorf("search %d after a rebuild: %v", i, err)
		}
		if _, _, err := SearchAfter(ctx, e.DB.R, q, nil, 10); err != nil {
			t.Errorf("search %d by keyset after a rebuild: %v", i, err)
		}
	}
}

// sameHistory checks that every issue's history read from the projection
// equals the one its stream gives (FR-68.1), at every version too (FR-70).
func (e *env) sameHistory(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	rows, err := e.DB.R.Query(`SELECT DISTINCT stream_id FROM lith_events WHERE stream = 'issue'`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	entries := 0
	for _, id := range ids {
		got, err := History(ctx, e.DB.R, id)
		if err != nil {
			t.Fatal(err)
		}
		want, err := historyFromLog(ctx, e.DB.R, id, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the projection's history\n%+v\nthe stream's\n%+v", id, got, want)
		}
		entries += len(got)
		for _, w := range want {
			at, latest, err := HistoryAt(ctx, e.DB.R, id, w.Version)
			if err != nil || len(at) != 1 || !reflect.DeepEqual(at[0], w) || latest != want[len(want)-1].Version {
				t.Errorf("%s at %d: %+v, latest %d, %v", id, w.Version, at, latest, err)
			}
		}
	}
	if entries < 40 {
		t.Errorf("only %d entries: the test covers too little", entries)
	}
	// While the projection is first built, the history comes from the stream.
	want, _ := History(ctx, e.DB.R, ids[0])
	e.must(writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`DELETE FROM issue_history WHERE issue_id = ?`, ids[0])
		return err
	}))
	if got, err := History(ctx, e.DB.R, ids[0]); err != nil || len(want) == 0 || !reflect.DeepEqual(got, want) {
		t.Errorf("an issue the projection lacks: %+v, %v", got, err)
	}
}
