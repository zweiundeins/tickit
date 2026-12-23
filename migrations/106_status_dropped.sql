-- A Done status whose issues were closed without being done
-- (project.status_dropped_set), such as Won't Do: its lozenge is the
-- neutral one. tracker_projects keeps it.
ALTER TABLE statuses ADD COLUMN dropped INTEGER NOT NULL DEFAULT 0;
