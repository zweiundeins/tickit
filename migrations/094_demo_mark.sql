-- Whether the database is a demo's (DM-13.1): demo.Seed sets it, `tickit
-- demo mark` and `unmark` change it, and only a demo's database is seeded
-- over or reset. Every database before this one is not a demo's until it
-- is marked.
ALTER TABLE demo_state ADD COLUMN demo INTEGER NOT NULL DEFAULT 0;
