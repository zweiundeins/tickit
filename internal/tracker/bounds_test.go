package tracker

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/migrations"
)

// clones inserts n copies of an issue's projection row, the k-th (from 1)
// numbered after the project's last, ranked after the source in k's
// order and created k ms after it, with the columns of set as SQL of k
// and src: rows the reads see, without the commands a thousand would take.
func (e *env) clones(id string, n int, set map[string]string) {
	e.t.Helper()
	rows, err := e.DB.R.Query(`SELECT name FROM pragma_table_info('issues')`)
	if err != nil {
		e.t.Fatal(err)
	}
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			e.t.Fatal(err)
		}
		cols = append(cols, c)
	}
	rows.Close()
	expr := map[string]string{
		"id":         "src.id || '-' || k",
		"number":     "(SELECT max(number) FROM issues WHERE project_id = src.project_id) + k",
		"rank":       "src.rank || printf('%06dV', k)",
		"created_at": "src.created_at + k",
		"updated_at": "src.updated_at + k",
		"ref":        "NULL",
	}
	for k, v := range set {
		expr[k] = v
	}
	var exprs []string
	for _, c := range cols {
		if x, ok := expr[c]; ok {
			exprs = append(exprs, x)
		} else {
			exprs = append(exprs, "src."+c)
		}
	}
	query := fmt.Sprintf(`INSERT INTO issues (%s) WITH RECURSIVE seq(k) AS (SELECT 1 UNION ALL SELECT k + 1 FROM seq WHERE k < ?2)
		SELECT %s FROM seq, issues src WHERE src.id = ?1`, strings.Join(cols, ", "), strings.Join(exprs, ", "))
	e.must(writer.Func(func(tx *writer.Tx) error {
		_, err := tx.ExecUncached(query, id, n)
		return err
	}))
}

// NFR-39: the lists of the board, the backlog, the issue list and an
// issue's comments read through an index in their order, without
// sorting every row.
func TestTrackerListPlans(t *testing.T) {
	e := newEnv(t)
	f := filterArgs([]string{"p"}, Filter{Projects: []string{"WEB"}})
	with := func(extra ...any) []any { return append(append([]any{}, f...), extra...) }
	idx, err := readIssueIndexes(ctx, e.DB.R)
	if err != nil {
		t.Fatal(err)
	}
	for _, by := range []string{SortCreated, SortUpdated} {
		from := idx.hint(issueFrom, sortIndex[by])
		p := e.Plan(t, pageQuery(from, filterWhere, Sort{By: by, Desc: true}), with(25, 0)...)
		if !strings.Contains(p, "SCAN i USING INDEX "+sortIndex[by]) || strings.Contains(p, "TEMP B-TREE FOR ORDER BY") {
			t.Errorf("issue list by %s: %s", by, p)
		}
	}
	for _, c := range []struct {
		name, query, index string
		args               []any
	}{
		{"column", columnRead(idx, false, true, false), "issues_project_status_rank (project_id=? AND status=?)", with("todo", 201, "p")},
		{"done column", columnRead(idx, false, true, true), "issues_project_resolved (project_id=? AND status=? AND resolved_at>?)", with("done", 201, "p", 1)},
		{"backlog", backlogRest, "issues_backlog (project_id=?)", []any{"p", `[]`, 201}},
		{"comments", commentColumns + ` WHERE subject = 'issue' AND subject_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`, "comments_subject_order (subject_id=?)", []any{"i", 51}},
	} {
		p := e.Plan(t, c.query, c.args...)
		if !strings.Contains(p, c.index) {
			t.Errorf("%s: %s", c.name, p)
		}
		// A column of one status and the backlog walk the index in rank
		// order; a done column sorts what its days hold.
		if c.name != "done column" && strings.Contains(p, "TEMP B-TREE FOR ORDER BY") {
			t.Errorf("%s sorts: %s", c.name, p)
		}
	}
}

// FR-54.1, NFR-39: past CountCap the list counts "1000+", its pages end
// at CountCap, and a page past them is the last.
func TestSearchCap(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	e.clones(e.issue(sunny, CreateIssue{Project: p, Summary: "First"}), CountCap+10, nil)
	res, err := Search(ctx, e.DB.R, Query{Readable: []string{p}, Page: 99})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Capped || res.Total != CountCap || res.Count() != "1000+" || res.Pages != CountCap/PageSize || res.Page != res.Pages || len(res.Issues) != PageSize {
		t.Errorf("capped: %d %v %q, page %d of %d, %d issues", res.Total, res.Capped, res.Count(), res.Page, res.Pages, len(res.Issues))
	}
	// WEB-1 to WEB-1011, newest first: the last page ends at the 1000th.
	if n := res.Issues[PageSize-1].Number; n != 12 {
		t.Errorf("the last issue of the last page: WEB-%d", n)
	}
}

// FR-52.1, FR-54.2: the exact key comes first on the first page, and the
// pages after it go on without a gap or a repeat.
func TestSearchExactKeyPages(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	for i := range 60 {
		e.issue(sunny, CreateIssue{Project: p, Summary: fmt.Sprint("About web-5, part ", i+1)})
	}
	seen := map[string]bool{}
	for page := 1; page <= 3; page++ {
		res, err := Search(ctx, e.DB.R, Query{Readable: []string{p}, Filter: Filter{Text: "web-5"}, Page: page})
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != 60 || res.Pages != 3 {
			t.Fatalf("page %d: %d issues, %d pages", page, res.Total, res.Pages)
		}
		if page == 1 && res.Issues[0].Key != "WEB-5" {
			t.Errorf("first: %s", res.Issues[0].Key)
		}
		for _, i := range res.Issues {
			if seen[i.Key] {
				t.Errorf("page %d repeats %s", page, i.Key)
			}
			seen[i.Key] = true
		}
	}
	if len(seen) != 60 {
		t.Errorf("%d issues on the pages", len(seen))
	}
}

// FR-52, NFR-39: a text filter reads the TextScan newest issues of the
// other filters, and says so.
func TestSearchTextBound(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	old := e.issue(sunny, CreateIssue{Project: p, Summary: "The old needle"})
	res, _ := Search(ctx, e.DB.R, Query{Readable: []string{p}, Filter: Filter{Text: "needle"}})
	if res.Total != 1 || res.TextBounded {
		t.Fatalf("few issues: %d, bounded %v", res.Total, res.TextBounded)
	}
	e.clones(old, TextScan, map[string]string{"summary": "'Hay'", "search": "'hay'"})
	e.now = e.now.Add(time.Hour)
	e.issue(sunny, CreateIssue{Project: p, Summary: "A new needle"})
	res, err := Search(ctx, e.DB.R, Query{Readable: []string{p}, Filter: Filter{Text: "needle"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || !res.TextBounded || res.Issues[0].Summary != "A new needle" {
		t.Errorf("bounded: %d, %v, %+v", res.Total, res.TextBounded, res.Issues)
	}
	// FR-52.1: an exact key older than the floor still comes first, and counts.
	res, err = Search(ctx, e.DB.R, Query{Readable: []string{p}, Filter: Filter{Text: "WEB-1"}})
	if err != nil || len(res.Issues) == 0 || res.Issues[0].Key != "WEB-1" || res.Total != 1 {
		t.Errorf("an old exact key: %d, %+v, %v", res.Total, res.Issues, err)
	}
	// Other filters still count every issue.
	if res, _ := Search(ctx, e.DB.R, Query{Readable: []string{p}}); res.Total != CountCap || !res.Capped {
		t.Errorf("without text: %d", res.Total)
	}
}

// FR-40.5, NFR-39: without an active sprint a done column shows the
// issues resolved in the last DoneDays days and says older ones exist;
// a column shows ColumnCap cards and counts the rest.
func TestBoardBounds(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	start := e.now
	old := e.issue(sunny, CreateIssue{Project: p, Summary: "Done long ago", Status: StatusDone})
	e.now = start.AddDate(0, 0, 20)
	recent := e.issue(sunny, CreateIssue{Project: p, Summary: "Done lately", Status: StatusDone})
	todo := e.issue(sunny, CreateIssue{Project: p, Summary: "To do"})
	e.clones(todo, ColumnCap+4, nil)
	now := e.now
	column := func(b BoardView, id string) Column {
		for _, c := range b.Columns {
			if c.ID == id {
				return c
			}
		}
		t.Fatalf("no column %s", id)
		return Column{}
	}
	b, err := Board(ctx, e.DB.R, p, Filter{}, now)
	if err != nil {
		t.Fatal(err)
	}
	done := column(b, StatusDone)
	if len(done.Cards) != 1 || done.Cards[0].ID != recent || !done.Earlier || done.Since.IsZero() || done.Count != 1 {
		t.Errorf("done: %d cards, earlier %v, since %v", len(done.Cards), done.Earlier, done.Since)
	}
	td := column(b, StatusToDo)
	if len(td.Cards) != ColumnCap || td.Count != ColumnCap+5 || td.More() != 5 || td.Cards[0].ID != todo {
		t.Errorf("to do: %d cards of %d", len(td.Cards), td.Count)
	}
	if b.Total != ColumnCap+6 {
		t.Errorf("total %d", b.Total)
	}
	counts, err := BoardCounts(ctx, e.DB.R, p, done.Since)
	if err != nil || counts[StatusDone] != 1 || counts[StatusToDo] != ColumnCap+5 {
		t.Errorf("counts %v %v", counts, err)
	}
	// A filter by resolution shows what it asks for.
	b, _ = Board(ctx, e.DB.R, p, Filter{ResolvedFrom: "2026-01-01"}, now)
	if done := column(b, StatusDone); len(done.Cards) != 2 || !done.Since.IsZero() || done.Earlier {
		t.Errorf("resolved since January: %d cards", len(done.Cards))
	}
	// An active sprint bounds the board instead.
	sp := e.result(CreateSprint{By: e.by(sunny), Project: p, Name: "Sprint 1"})["id"]
	for _, id := range []string{old, recent} {
		e.must(SetSprint{By: e.by(sunny), Issue: id, Seen: 1 << 40, Sprint: sp})
	}
	e.must(StartSprint{By: e.by(sunny), Project: p, Sprint: sp})
	b, _ = Board(ctx, e.DB.R, p, Filter{}, now)
	if done := column(b, StatusDone); len(done.Cards) != 2 || done.Earlier || !done.Since.IsZero() {
		t.Errorf("the sprint's done: %d cards", len(done.Cards))
	}
}

// FR-45.1, NFR-39: the backlog shows BacklogStep issues in no sprint and
// counts the rest with their points; show asks for more.
func TestBacklogBounds(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	first := e.issue(sunny, CreateIssue{Project: p, Summary: "First", Points: ptr(2)})
	e.clones(first, BacklogStep+9, nil)
	e.issue(sunny, CreateIssue{Project: p, Summary: "Done", Status: StatusDone})
	b, err := Backlog(ctx, e.DB.R, p, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Cards) != BacklogStep || b.Count != BacklogStep+10 || b.More() != 10 || b.Points != 2*(BacklogStep+10) || b.Cards[0].ID != first {
		t.Errorf("first step: %d of %d, %d points", len(b.Cards), b.Count, b.Points)
	}
	for i := 1; i < len(b.Cards); i++ {
		if b.Cards[i-1].Rank >= b.Cards[i].Rank {
			t.Fatalf("not in rank order at %d", i)
		}
	}
	b, _ = Backlog(ctx, e.DB.R, p, 2*BacklogStep)
	if len(b.Cards) != BacklogStep+10 || b.More() != 0 || b.Shown != 2*BacklogStep {
		t.Errorf("two steps: %d of %d", len(b.Cards), b.Count)
	}
	if b, _ := Backlog(ctx, e.DB.R, p, 1<<20); b.Shown != BacklogMax {
		t.Errorf("shown %d", b.Shown)
	}
}

// FR-45.1, NFR-39: each future sprint shows BacklogMax cards at most,
// counting the rest, so a full sprint cuts no other.
func TestBacklogSprintBounds(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	a := e.result(CreateSprint{By: e.by(sunny), Project: p, Name: "A"})["id"]
	b := e.result(CreateSprint{By: e.by(sunny), Project: p, Name: "B"})["id"]
	full := e.issue(sunny, CreateIssue{Project: p, Summary: "Full", Points: ptr(1)})
	e.must(SetSprint{By: e.by(sunny), Issue: full, Seen: 1 << 40, Sprint: a})
	e.clones(full, BacklogMax, nil)
	other := e.issue(sunny, CreateIssue{Project: p, Summary: "Other"})
	e.must(SetSprint{By: e.by(sunny), Issue: other, Seen: 1 << 40, Sprint: b})
	bl, err := Backlog(ctx, e.DB.R, p, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(bl.Sprints) != 2 {
		t.Fatalf("%d sprints", len(bl.Sprints))
	}
	if s := bl.Sprints[0]; len(s.Cards) != BacklogMax || s.Count != BacklogMax+1 || s.Points != BacklogMax+1 {
		t.Errorf("the full sprint: %d of %d, %d points", len(s.Cards), s.Count, s.Points)
	}
	if s := bl.Sprints[1]; len(s.Cards) != 1 || s.Count != 1 || s.Cards[0].ID != other {
		t.Errorf("the other sprint: %d of %d", len(s.Cards), s.Count)
	}
}

// FR-65.2, NFR-39: an issue's page reads its newest comments, oldest
// first, and how many it has.
func TestNewestComments(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	i := e.issue(sunny, CreateIssue{Project: p})
	for n := range 7 {
		e.result(AddComment{By: e.by(rainy), Issue: i, Body: PlainDoc(fmt.Sprint("Comment ", n+1))})
	}
	list, total, err := NewestComments(ctx, e.DB.R, i, 5)
	if err != nil {
		t.Fatal(err)
	}
	if total != 7 || len(list) != 5 || !strings.Contains(string(list[0].Body), "Comment 3") || !strings.Contains(string(list[4].Body), "Comment 7") {
		t.Errorf("%d of %d: %s ... %s", len(list), total, list[0].Body, list[len(list)-1].Body)
	}
	if list, total, _ := NewestComments(ctx, e.DB.R, i, 50); total != 7 || len(list) != 7 {
		t.Errorf("all: %d of %d", len(list), total)
	}
}

// NFR-39: a database without 104's indexes (migrated past 104 by a build
// without it) still reads its board and lists, and migration 107 adds them.
func TestMissingListIndexes(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	e.issue(sunny, CreateIssue{Project: p, Summary: "First"})
	drop := []string{"issues_project_status_rank", "issues_project_resolved", "issues_backlog", "issues_updated", "comments_subject_order"}
	e.must(writer.Func(func(tx *writer.Tx) error {
		for _, x := range drop {
			if _, err := tx.Exec(`DROP INDEX ` + x); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`CREATE INDEX issues_project_status ON issues (project_id, status)`)
		return err
	}))
	if _, err := Board(ctx, e.DB.R, p, Filter{}, e.now); err != nil {
		t.Errorf("the board without its index: %v", err)
	}
	if _, err := Search(ctx, e.DB.R, Query{Readable: []string{p}, Sort: Sort{By: SortUpdated, Desc: true}}); err != nil {
		t.Errorf("the list by update without its index: %v", err)
	}
	sqlText, err := migrations.FS.ReadFile("107_tracker_list_indexes_again.sql")
	if err != nil {
		t.Fatal(err)
	}
	e.must(writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(string(sqlText))
		return err
	}))
	for _, x := range append(drop, "-issues_project_status") {
		want := "1"
		if x[0] == '-' {
			x, want = x[1:], "0"
		}
		if got := e.row(`SELECT count(*) FROM sqlite_schema WHERE type = 'index' AND name = ?`, x); got != want {
			t.Errorf("after 107, %s of %s", got, x)
		}
	}
}

// FR-43, FR-40.5: the counts without a quick filter cut old done issues
// only in a column of done statuses alone, as the board does, so a
// column that mixes Done with another status counts them.
func TestBoardCountsMixedColumn(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	start := e.now
	e.issue(sunny, CreateIssue{Project: p, Summary: "Done long ago", Status: StatusDone})
	e.now = start.AddDate(0, 0, 20)
	e.issue(sunny, CreateIssue{Project: p, Summary: "To do"})
	e.must(MapStatus{By: e.by(admin), Project: p, Status: StatusDone, Column: StatusToDo})
	b, err := Board(ctx, e.DB.R, p, Filter{}, e.now)
	if err != nil {
		t.Fatal(err)
	}
	var since time.Time
	want := map[string]int{}
	for _, c := range b.Columns {
		if !c.Since.IsZero() {
			since = c.Since
		}
		if c.Count > 0 {
			want[c.ID] = c.Count
		}
	}
	if since.IsZero() || want[StatusToDo] != 2 {
		t.Fatalf("the board: since %v, %v", since, want)
	}
	got, err := BoardCounts(ctx, e.DB.R, p, since)
	if err != nil || got[StatusToDo] != want[StatusToDo] {
		t.Errorf("counts %v, the board %v, %v", got, want, err)
	}
}
