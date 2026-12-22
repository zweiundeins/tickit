package tracker

import (
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/dbtest"
)

// NFR-39: the saved filters and an issue's children come in their index's
// order, without sorting every row.
func TestListPlans(t *testing.T) {
	e := dbtest.Open(t)
	for _, c := range []struct{ query, index string }{
		{savedFiltersQuery, "saved_filters_name"},
		{childrenQuery, "issues_parent_rank (parent_id=?)"},
	} {
		p := e.Plan(t, c.query, "x")
		if !strings.Contains(p, c.index) || strings.Contains(p, "TEMP B-TREE") {
			t.Errorf("plan: %s", p)
		}
	}
}
