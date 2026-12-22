-- Indexes that serve lists in their order: the dashboards and the saved
-- filters by name, an issue's children by rank (EpicChildren), which
-- replaces issues_parent.
CREATE INDEX dashboards_name ON dashboards (name COLLATE NOCASE, id);
CREATE INDEX saved_filters_name ON saved_filters (name COLLATE NOCASE, id);
CREATE INDEX issues_parent_rank ON issues (parent_id, rank);
DROP INDEX issues_parent;
