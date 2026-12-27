-- 104's indexes again, for a database migrated past 104 by a build that
-- did not have it (105 merged first). The drops name both of an index's
-- names, as a rebuild of a projection renames x to x__vN.
CREATE INDEX IF NOT EXISTS issues_project_status_rank ON issues (project_id, status, rank);
DROP INDEX IF EXISTS issues_project_status;
DROP INDEX IF EXISTS issues_project_status__v1;
CREATE INDEX IF NOT EXISTS issues_project_resolved ON issues (project_id, status, resolved_at);
CREATE INDEX IF NOT EXISTS issues_backlog ON issues (project_id, rank, number) WHERE deleted_at IS NULL AND status_category != 'done';
CREATE INDEX IF NOT EXISTS issues_updated ON issues (updated_at);
CREATE INDEX IF NOT EXISTS comments_subject_order ON comments (subject_id, created_at, id);
DROP INDEX IF EXISTS comments_subject;
DROP INDEX IF EXISTS comments_subject__v1;
