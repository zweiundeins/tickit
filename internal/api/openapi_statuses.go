package api

// oaStatuses adds the route that adds a status to a workflow (FR-157.10)
// and the dropped flag to the document.
func oaStatuses(paths, schemas oaMap) {
	props := func(name string) oaMap { return schemas[name].(oaMap)["properties"].(oaMap) }
	dropped := oaMap{"type": "boolean", "description": "A done status that closes an issue without doing it, such as Won't Do: it shows as neutral, and its points count in no sprint's progress"}
	props("Status")["dropped"] = dropped
	props("NewStatus")["dropped"] = dropped
	paths[Prefix+"projects/{key}/statuses"] = oaMap{"post": oaMap{
		"summary":    "Add a status to a project's workflow, as its settings do; its admin's right. A name the workflow has answers that status with 200 and changes nothing",
		"parameters": []any{oaParam("key", "path", "A project key, now or before", true), oaIdemParam}, "requestBody": oaBody(oaRef("StatusIn")),
		"responses": oaWith(oaMap{"201": oaAnswer("The new status", oaRef("Status")), "200": oaAnswer("The status of that name the workflow had", oaRef("Status"))}, oaErrors(oaWriteErrors...))}}
	schemas["StatusIn"] = oaObj([]string{"name", "category"}, oaMap{
		"name":      oaStr("1 to 40 characters; its id comes from it, the same in every project"),
		"category":  oaMap{"type": "string", "enum": []string{"todo", "inprogress", "done"}},
		"attention": oaMap{"type": "boolean", "description": "Shows as a warning, such as Blocked"},
		"dropped":   dropped,
		"column":    oaStr("A board column by id or name to put the status in; a new column of its own without it"),
	})
}
