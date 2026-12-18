package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strconv"

	"github.com/zweiundeins/tickit/internal/tracker"
)

// listKey binds a cursor of the issue list to its filter and sort, with
// "me" as the person: a cursor of another list answers 422 (FR-151.4).
func listKey(q tracker.Query) string {
	s := q.Sort
	if !s.Valid() {
		s = tracker.DefaultSort
	}
	return q.Filter.Normalize(q.Me).Key() + "." + s.By + "." + strconv.FormatBool(s.Desc)
}

// listCursor is the issue list's cursor: the list it belongs to and the
// sort values of the issue the next page starts after, its key and
// number last.
type listCursor struct {
	List   string `json:"l"`
	Values []any  `json:"v"`
}

func encodeListCursor(list string, values []any) string {
	b, _ := json.Marshal(listCursor{List: list, Values: values})
	return base64.RawURLEncoding.EncodeToString(b)
}

// decodeListCursor reads a cursor of the list; one of another list, or
// one that does not read, is refused.
func decodeListCursor(s, list string, n int) ([]any, error) {
	bad := refused("cursor", "The cursor belongs to another filter or sort; start again without it.")
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, bad
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var c listCursor
	if err := d.Decode(&c); err != nil || c.List != list || len(c.Values) != n {
		return nil, bad
	}
	for i, v := range c.Values {
		switch x := v.(type) {
		case json.Number:
			if n, err := x.Int64(); err == nil {
				c.Values[i] = n
			} else if f, err := x.Float64(); err == nil {
				c.Values[i] = f
			} else {
				return nil, bad
			}
		case string, nil:
		default:
			return nil, bad
		}
	}
	return c.Values, nil
}
