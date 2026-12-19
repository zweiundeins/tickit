package api

// specRefs adds FR-157's parameters, fields and route to the document.
func specRefs(paths, schemas oaMap) {
	projects := paths[Prefix+"projects"].(oaMap)["get"].(oaMap)
	projects["parameters"] = []any{oaParam("repo", "query", "Only the projects with this repository, exactly", false)}
	paths[Prefix+"projects"].(oaMap)["post"].(oaMap)["summary"] = "Create a project with the workflow it names, or the default one, open to every account; its creator becomes its admin"

	issues := paths[Prefix+"issues"].(oaMap)["get"].(oaMap)
	issues["parameters"] = append(issues["parameters"].([]any), oaMap{"name": "ref", "in": "query", "required": false,
		"description": "External refs, exactly; repeat the parameter for more than one (OR).", "schema": oaArr(oaMap{"type": "string"}), "style": "form", "explode": true})

	ref := oaMap{"type": "string", "description": "An external reference, unique in the project: 1 to 100 letters, digits and : . _ / -", "maxLength": 100}
	props := func(name string) oaMap { return schemas[name].(oaMap)["properties"].(oaMap) }
	props("Status")["attention"] = oaMap{"type": "boolean", "description": "The status needs attention: it shows as a warning"}
	props("Project")["repo"] = oaStr("The project's repository, a path or URL")
	props("IssueSummary")["ref"] = ref
	props("Issue")["ref"] = ref
	props("NewIssue")["ref"] = ref
	props("IssuePatch")["ref"] = oaNull("string", "An external reference, unique in the project; null clears it")
	np := props("NewProject")
	np["repo"] = oaStr("A path or URL, at most 200 characters")
	np["statuses"] = oaArr(oaRef("NewStatus"))
	np["start"] = oaStr("The status new issues start in, by id or name: the first todo status by default")
	np["statuses"].(oaMap)["description"] = "The workflow, 1 to 20 statuses in order; the default workflow without it"
	np["like"] = oaStr("A project key the caller may read: the new project copies its statuses and start; not with statuses")
	schemas["NewStatus"] = oaObj([]string{"name", "category"}, oaMap{
		"id":        oaStr("Lower-case letters, digits and dashes; from the name when absent, the same in every project"),
		"name":      oaStr("1 to 40 characters, unique in the workflow"),
		"category":  oaMap{"type": "string", "enum": []string{"todo", "inprogress", "done"}},
		"attention": oaMap{"type": "boolean", "description": "Shows as a warning, such as Blocked"},
	})
	upsert := oaMap{}
	for k, v := range props("IssuePatch") {
		if k != "ref" {
			upsert[k] = v
		}
	}
	upsert["project"] = oaStr("The path's project key, if given")
	upsert["reopen"] = oaMap{"type": "boolean", "description": "Move an issue of the done category to the workflow's start"}
	schemas["IssueUpsert"] = oaObj(nil, upsert)

	paths[Prefix+"projects/{key}/issues/by-ref/{ref}"] = oaMap{"put": oaMap{
		"summary": "Create the project's issue that holds ref with the body's fields (201), or change the fields the body gives of the one that does (200), in one command",
		"parameters": []any{oaParam("key", "path", "A project key", true), oaParam("ref", "path", "The external reference; it may hold slashes", true),
			oaIfMatchParam, oaIdemParam},
		"requestBody": oaBody(oaRef("IssueUpsert")),
		"responses": oaWith(oaMap{"200": oaAnswer("The changed issue", oaRef("Issue")), "201": oaAnswer("The new issue", oaRef("Issue"))},
			oaErrors(oaWriteErrors...))}}
}
