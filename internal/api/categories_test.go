package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
)

const tokSiteAdmin = "tk_siteadmin"

// siteAdmin adds an account with the site admin's role and its token.
func (w *world) siteAdmin() {
	w.t.Helper()
	id := people.NewAccountID()
	w.e.Do(w.t, people.CreateAccount{ID: id, Email: "root@example.com", Username: "root", FullName: "The root", Role: people.Admin,
		PasswordHash: hash(), At: time.Now().Add(-time.Hour)})
	w.p["root"] = people.Person{ID: id, Kind: people.Account, Name: "The root", Role: people.Admin}
	w.auth.tokens[tokSiteAdmin] = api.Token{ID: "t9", Person: w.p["root"], Write: true}
}

// FR-159.4: site admins create categories; everyone lists them with the
// number of their projects they may read.
func TestAPICategories(t *testing.T) {
	w := newWorld(t, worldOptions{})
	w.siteAdmin()
	res, b := w.call("POST", "/api/v1/categories", tokOwner, `{"name":"acme"}`)
	if e := errorOf(t, b); res.StatusCode != 403 || e.Code != api.CodeForbidden {
		t.Errorf("a project admin's create: %d %s", res.StatusCode, b)
	}
	var acme api.Category
	res, b = w.call("POST", "/api/v1/categories", tokSiteAdmin, `{"name":"acme","description":"The agency"}`)
	if res.StatusCode != 201 || json.Unmarshal([]byte(b), &acme) != nil || acme.Name != "acme" || acme.Description != "The agency" || acme.ID == "" {
		t.Fatalf("create: %d %s", res.StatusCode, b)
	}
	res, b = w.call("POST", "/api/v1/categories", tokSiteAdmin, `{"name":"ACME"}`)
	if e := errorOf(t, b); res.StatusCode != 422 || e.Field != "name" || e.Message != `A category named "acme" exists.` {
		t.Errorf("a taken name: %d %s", res.StatusCode, b)
	}
	if res, b := w.call("POST", "/api/v1/categories", tokReadOnly, `{"name":"x"}`); res.StatusCode != 403 {
		t.Errorf("a read-only token: %d %s", res.StatusCode, b)
	}
	sec := acme.ID
	w.e.Do(t, tracker.EditProject{By: w.by("owner"), Project: w.ids["sec"], Category: &sec})
	w.e.Do(t, tracker.EditProject{By: w.by("owner"), Project: w.ids["opn"], Category: &sec})
	var list struct{ Categories []api.Category }
	w.get("/api/v1/categories", tokOther, 200, &list)
	if len(list.Categories) != 1 || list.Categories[0].Projects != 1 || list.Categories[0].ID != acme.ID {
		t.Errorf("other reads OPN alone: %+v", list.Categories)
	}
	w.get("/api/v1/categories", tokOwner, 200, &list)
	if list.Categories[0].Projects != 2 {
		t.Errorf("the owner's count: %+v", list.Categories)
	}

	// FR-159.3, FR-159.4: a category without a readable project is
	// hidden, and unknown to ?category=, but to site admins.
	var secret api.Category
	_, b = w.call("POST", "/api/v1/categories", tokSiteAdmin, `{"name":"secret"}`)
	json.Unmarshal([]byte(b), &secret)
	w.call("POST", "/api/v1/categories", tokSiteAdmin, `{"name":"empty"}`)
	w.e.Do(t, tracker.EditProject{By: w.by("owner"), Project: w.ids["sec"], Category: &secret.ID})
	for tok, want := range map[string]int{tokOther: 1, tokOwner: 2, tokSiteAdmin: 3} {
		w.get("/api/v1/categories", tok, 200, &list)
		if len(list.Categories) != want {
			t.Errorf("%s lists %+v", tok, list.Categories)
		}
	}
	for _, q := range []string{"secret", secret.ID, "nowhere"} {
		if res, b := w.call("GET", "/api/v1/projects?category="+q, tokOther, ""); res.StatusCode != 400 || errorOf(t, b).Message != "There is no category "+q+"." {
			t.Errorf("?category=%s of a hidden category: %d %s", q, res.StatusCode, b)
		}
	}
	var projects struct{ Projects []api.Project }
	w.get("/api/v1/projects?category=secret", tokOwner, 200, &projects)
	if len(projects.Projects) != 1 || projects.Projects[0].Key != "SEC" {
		t.Errorf("the owner's ?category=secret: %+v", projects.Projects)
	}
	w.get("/api/v1/projects?category=empty", tokSiteAdmin, 200, &projects)
	if len(projects.Projects) != 0 {
		t.Errorf("a site admin's empty category: %+v", projects.Projects)
	}
}

// FR-159.4: a project takes its category at creation, by id or name; the
// list shows it and filters by it; PATCH changes the settings with the
// Admin's right and clears the category with null.
func TestAPIProjectCategory(t *testing.T) {
	w := newWorld(t, worldOptions{})
	w.siteAdmin()
	var acme, personal api.Category
	_, b := w.call("POST", "/api/v1/categories", tokSiteAdmin, `{"name":"acme"}`)
	json.Unmarshal([]byte(b), &acme)
	_, b = w.call("POST", "/api/v1/categories", tokSiteAdmin, `{"name":"personal"}`)
	json.Unmarshal([]byte(b), &personal)
	var p api.Project
	res, b := w.call("POST", "/api/v1/projects", tokOwner, `{"key":"bbz","name":"acme: bbz","category":"ACME"}`)
	if res.StatusCode != 201 || json.Unmarshal([]byte(b), &p) != nil || p.Category != "acme" {
		t.Fatalf("create: %d %s", res.StatusCode, b)
	}
	res, b = w.call("POST", "/api/v1/projects", tokOwner, `{"key":"bad","name":"Bad","category":"nowhere"}`)
	if e := errorOf(t, b); res.StatusCode != 422 || e.Field != "category" || e.Message != "That category does not exist." {
		t.Errorf("a missing category: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PATCH", "/api/v1/projects/opn", tokOwner, `{"category":"`+personal.ID+`","name":"Open things","repo":"/develop/open"}`)
	if res.StatusCode != 200 || json.Unmarshal([]byte(b), &p) != nil || p.Key != "OPN" || p.Category != "personal" || p.Name != "Open things" || p.Repo != "/develop/open" {
		t.Errorf("PATCH: %d %s", res.StatusCode, b)
	}
	var list struct{ Projects []api.Project }
	for q, want := range map[string]string{"acme": "BBZ", acme.ID: "BBZ", "Personal": "OPN"} {
		w.get("/api/v1/projects?category="+q, tokOwner, 200, &list)
		if len(list.Projects) != 1 || list.Projects[0].Key != want {
			t.Errorf("?category=%s: %+v", q, list.Projects)
		}
	}
	if res, b := w.call("GET", "/api/v1/projects?category=nowhere", tokOwner, ""); res.StatusCode != 400 || errorOf(t, b).Field != "category" {
		t.Errorf("an unknown category: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PATCH", "/api/v1/projects/OPN", tokOther, `{"category":null}`)
	if e := errorOf(t, b); res.StatusCode != 403 || e.Code != api.CodeForbidden {
		t.Errorf("a PATCH without the admin's right: %d %s", res.StatusCode, b)
	}
	for _, key := range []string{"SEC", "NOPE"} {
		if res, b := w.call("PATCH", "/api/v1/projects/"+key, tokOther, `{"category":"acme"}`); res.StatusCode != 404 {
			t.Errorf("PATCH of %s, which other may not read: %d %s", key, res.StatusCode, b)
		}
	}
	for body, field := range map[string]string{`{"lead":"x"}`: "lead", `{"name":null}`: "name", `{"category":3}`: "category"} {
		if res, b := w.call("PATCH", "/api/v1/projects/OPN", tokOwner, body); res.StatusCode != 400 || errorOf(t, b).Field != field {
			t.Errorf("PATCH %s: %d %s", body, res.StatusCode, b)
		}
	}
	res, b = w.call("PATCH", "/api/v1/projects/OPN", tokOwner, `{"category":null}`)
	p = api.Project{}
	if res.StatusCode != 200 || json.Unmarshal([]byte(b), &p) != nil || p.Category != "" {
		t.Errorf("PATCH null: %d %s", res.StatusCode, b)
	}
	if res, _ := w.call("PATCH", "/api/v1/projects/OPN", tokReadOnly, `{"name":"x"}`); res.StatusCode != http.StatusForbidden {
		t.Errorf("a read-only PATCH: %d", res.StatusCode)
	}
}
