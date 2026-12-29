-- tab_state, prefs and the editors' rows are keyed by tabs.StoreKey of the
-- session id, no longer by the id itself; the rows keyed by a raw id go.
DELETE FROM tab_state;
DELETE FROM prefs;
DELETE FROM page_editors;
DELETE FROM issue_editors;
