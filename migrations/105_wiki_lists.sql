-- What a page shows of its space's tree, its versions and its comments,
-- read through indexes (TICK-24). wiki_pages bumps a space's rev with
-- every change to its tree, which the page's lazy branches follow; a
-- parent's current pages come in their order; replies by their thread.
CREATE TABLE page_tree_revs (
    space_id TEXT PRIMARY KEY,
    rev      INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

CREATE INDEX pages_children ON pages (space_id, parent_id, state, rank, id);
CREATE INDEX page_comment_threads_parent ON page_comment_threads (parent_id);
