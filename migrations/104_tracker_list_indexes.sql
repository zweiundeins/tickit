-- Indexes that bound the tracker's lists (NFR-39): a board's column in
-- rank order, its done column by resolution, the backlog's open issues in
-- rank order, the issue list by update, and an issue's newest comments.
CREATE INDEX issues_project_status_rank ON issues (project_id, status, rank);
DROP INDEX issues_project_status;
CREATE INDEX issues_project_resolved ON issues (project_id, status, resolved_at);
CREATE INDEX issues_backlog ON issues (project_id, rank, number) WHERE deleted_at IS NULL AND status_category != 'done';
CREATE INDEX issues_updated ON issues (updated_at);
CREATE INDEX comments_subject_order ON comments (subject_id, created_at, id);
DROP INDEX comments_subject;
