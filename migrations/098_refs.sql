-- A project's repository, a path or URL (FR-157.2), and an issue's
-- external reference (FR-157.3): unique in its project among the issues
-- not deleted, NULL for none. tracker_projects and tracker_issues keep
-- them; the commands refuse a taken ref before the index would.
ALTER TABLE projects ADD COLUMN repo TEXT NOT NULL DEFAULT '';
ALTER TABLE issues ADD COLUMN ref TEXT;

CREATE UNIQUE INDEX issues_project_ref ON issues (project_id, ref) WHERE ref IS NOT NULL AND deleted_at IS NULL;
