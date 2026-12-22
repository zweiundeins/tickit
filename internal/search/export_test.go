package search

// The statements of a search, for their plans.
func KindSQL(k Kind) (docs, comments string) {
	where, _ := filters(k, Query{})
	return docSQL(k.table(), where), commentSQL(k.table(), where)
}
