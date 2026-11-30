package views

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/a-h/templ"
)

// RowID is the id of a list's row by its key: the morph keeps each row
// apart by it, and tkRows (static/ops.js) finds the rows around one that
// left. Lists that lose rows mark them with RowAttrs.
func RowID(prefix, key string) string {
	sum := sha256.Sum256([]byte(key))
	return prefix + "-" + hex.EncodeToString(sum[:6])
}

// RowAttrs mark a row of a list that loses rows (data-rows): its id, and
// the name "<name> removed." says once it left.
func RowAttrs(prefix, key, name string) templ.Attributes {
	return templ.Attributes{"id": RowID(prefix, key), "data-row": name}
}

// RowsAttrs mark a list that loses rows: empty is the id of what takes the
// focus once its last row left.
func RowsAttrs(empty string) templ.Attributes {
	return templ.Attributes{"data-rows": "", "data-rows-empty": empty}
}

// removes marks the control that removes its row; kind tells it from the
// row's other controls.
func removes(kind string) templ.Attributes { return templ.Attributes{"data-removes": kind} }
