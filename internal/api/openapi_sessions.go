package api

// oaSessions adds FR-157.7 to FR-157.9's parameter and fields to the
// document, after specRefs and oaCategories.
func oaSessions(paths, schemas oaMap) {
	issues := paths[Prefix+"issues"].(oaMap)["get"].(oaMap)
	issues["parameters"] = append(issues["parameters"].([]any), oaMap{"name": "session", "in": "query", "required": false,
		"description": "Owning sessions, exactly, repeated or separated by commas (OR); none: the issues without one", "schema": oaArr(oaMap{"type": "string"}), "style": "form", "explode": true})
	session := oaMap{"type": "string", "description": "The agent session that owns the issue: 1 to 64 letters, digits and . _ : -", "maxLength": 64}
	props := func(name string) oaMap { return schemas[name].(oaMap)["properties"].(oaMap) }
	props("IssueSummary")["session"] = session
	props("Issue")["session"] = session
	props("NewIssue")["session"] = oaStr("The owning session; the project's default_session when absent")
	clear := oaNull("string", "The owning session; null clears it")
	props("IssuePatch")["session"] = clear
	props("IssueUpsert")["session"] = clear
	def := oaStr("The session new issues get when they name none: 1 to 64 letters, digits and . _ : -")
	props("Project")["default_session"] = def
	props("NewProject")["default_session"] = def
	props("ProjectPatch")["default_session"] = oaNull("string", "The session of new issues; null or empty clears it")
}
