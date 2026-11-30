package views

import "testing"

// FR-67.2: the constant that turns names into ids when a comment is sent
// is the comment box's own list's.
func TestMentionIDs(t *testing.T) {
	if mentionIDs != issueMentionsBox.IDs() {
		t.Error("mentionIDs differs from issueMentionsBox.IDs()")
	}
}
