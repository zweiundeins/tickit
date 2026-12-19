-- The agent session that owns an issue (FR-157.7) and a project's default
-- for new issues (FR-157.8), '' for none. tracker_issues and
-- tracker_projects keep them. 101 is left to a parallel branch.
ALTER TABLE issues ADD COLUMN session TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN default_session TEXT NOT NULL DEFAULT '';

CREATE INDEX issues_session ON issues (project_id, session) WHERE session != '' AND deleted_at IS NULL;
