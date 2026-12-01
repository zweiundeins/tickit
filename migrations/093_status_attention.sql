-- A status that needs attention (project.status_attention_set), such as
-- Blocked: it shows with the warning lozenge. tracker_projects keeps it.
ALTER TABLE statuses ADD COLUMN attention INTEGER NOT NULL DEFAULT 0;
