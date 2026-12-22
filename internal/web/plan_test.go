package web

import (
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/dbtest"
)

// NFR-39: the page's "Create issue" finds the project a person created an
// issue in last by its index, not by walking every issue (FR-105).
func TestLastReportedPlan(t *testing.T) {
	if p := dbtest.Open(t).Plan(t, lastReported, "g-nobody"); !strings.Contains(p, "USING INDEX issues_reporter (reporter=?)") {
		t.Errorf("plan: %s", p)
	}
}
