package web

import (
	"context"
	"time"

	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/views"
)

// RenderIssue renders the issue view's regions as its Render does.
func RenderIssue(ctx context.Context, q sqlite.Querier, id string) ([]byte, error) {
	m, err := loadIssue(ctx, q, id, time.Now(), func(string) bool { return true }, tracker.CommentStep)
	if err != nil {
		return nil, err
	}
	return patch(ctx, views.IssueRegions(m))
}
