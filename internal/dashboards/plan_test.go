package dashboards

import (
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/dbtest"
)

// NFR-39: the list of dashboards comes in the order of its index.
func TestListPlan(t *testing.T) {
	if p := dbtest.Open(t).Plan(t, listQuery); !strings.Contains(p, "dashboards_name") || strings.Contains(p, "TEMP B-TREE") {
		t.Errorf("plan: %s", p)
	}
}
