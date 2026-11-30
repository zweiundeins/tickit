package web

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/zweiundeins/lith/live"
	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/views"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// routesSpace registers a space's settings (FR-77): the page
// /spaces/{key}/settings for the space's Admins, its view
// spacesettings:<KEY> (key spacesettings:<spaceID>: the members, on the
// space's topic and people's), and the actions, each naming the space by
// its key:
//
//	POST /cmd/spaces/edit {space, name, description}
//	POST /cmd/spaces/archive {space, archived}
//	POST /cmd/spaces/member {space, person, role}
//	POST /cmd/spaces/member/remove {space, person}
//
// The page answers to whoever may manage the space's members, which an
// archive does not take away, so its Admins reach an archived space's
// settings and unarchive it.
func (s *Server) routesSpace() {
	s.get("GET /spaces/{key}/settings", http.HandlerFunc(s.spaceSettingsPage), "/spaces/ENG/settings")
	s.post("POST /cmd/spaces/edit", s.editSpace)
	s.post("POST /cmd/spaces/archive", s.archiveSpace)
	s.post("POST /cmd/spaces/member", s.setSpaceMember)
	s.post("POST /cmd/spaces/member/remove", s.removeSpaceMember)
	s.views.Register("spacesettings", s.spaceSettingsView)
}

// readableSpace is the space with the key, if actor may read it.
func readableSpace(ctx context.Context, q sqlite.Querier, actor people.Person, key string) (wiki.Space, error) {
	sp, err := wiki.SpaceByKey(ctx, q, key)
	if err != nil {
		return sp, err
	}
	return sp, canRead(ctx, q, actor, sp.ID)
}

// spaceAdmin reports whether actor holds the settings of the space.
func spaceAdmin(ctx context.Context, q sqlite.Querier, actor people.Person, space string) bool {
	return canIn(ctx, q, actor, access.ManageMembers, space)
}

func (s *Server) spaceSettingsPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := people.Actor(ctx)
	status := http.StatusOK
	if allowed, err := s.db.ViewValue(ctx, func(tx *sql.Tx) (bool, error) {
		sp, err := readableSpace(ctx, tx, me, r.PathValue("key"))
		return err != nil || spaceAdmin(ctx, tx, me, sp.ID), nil
	}); err == nil && !allowed {
		status = http.StatusForbidden
	}
	s.render(w, r, status, func(ctx context.Context, q sqlite.Querier) (Page, error) {
		sp, err := readableSpace(ctx, q, me, r.PathValue("key"))
		if err != nil {
			return Page{}, err
		}
		if !spaceAdmin(ctx, q, me, sp.ID) {
			return Page{Title: sp.Name + " settings", Nav: "spaces", Body: views.SpaceForbidden(sp, "Only admins of this space can change its settings.")}, nil
		}
		live, err := readSpaceSettings(ctx, q, sp.ID)
		if err != nil {
			return Page{}, err
		}
		cands, err := wiki.MemberCandidates(ctx, q, sp.ID)
		if err != nil {
			return Page{}, err
		}
		sidebar, err := s.sidebar(ctx, q, sp, "", "settings")
		if err != nil {
			return Page{}, err
		}
		return Page{Title: sp.Name + " settings", Nav: "spaces", Sidebar: sidebar, SidebarLabel: "Space",
			Views: []string{"spacesettings:" + sp.Key}, Components: append([]string{"select"}, treeComponents...), Scripts: treeScripts,
			Body: views.SpaceSettingsPage(views.SpaceSettings{Space: sp, Live: live, Candidates: cands})}, nil
	})
}

func readSpaceSettings(ctx context.Context, q sqlite.Querier, space string) (views.SpaceSettingsLive, error) {
	var l views.SpaceSettingsLive
	var err error
	if l.Members, err = wiki.Members(ctx, q, space); err != nil {
		return l, err
	}
	ids := make([]string, len(l.Members))
	for i, m := range l.Members {
		ids[i] = m.Person
	}
	l.People, err = people.Lookup(ctx, q, ids...)
	return l, err
}

// spaceSettingsView is a space's members, for those who hold its settings.
func (s *Server) spaceSettingsView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	sp, err := readableSpace(ctx, q, actor, arg)
	if err != nil {
		return live.View{}, err
	}
	if !spaceAdmin(ctx, q, actor, sp.ID) {
		return live.View{}, &access.Denial{}
	}
	return live.View{
		Key:    "spacesettings:" + sp.ID,
		Topics: []string{wiki.SpaceTopic(sp.ID), people.Topic},
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			l, err := readSpaceSettings(ctx, querier(ctx, tx), sp.ID)
			if err != nil {
				return nil, err
			}
			return patch(ctx, views.SpaceSettingsRegion(l))
		},
	}, nil
}

type spaceRequest struct {
	Payload
	Space string `json:"space"`
}

// spaceID is the id of the space with the key, if the actor may read it:
// 404 otherwise, as for a space that does not exist.
func (s *Server) spaceID(w http.ResponseWriter, r *http.Request, key string) (string, bool) {
	ctx := r.Context()
	sp, err := s.db.ViewValue(ctx, func(tx *sql.Tx) (wiki.Space, error) {
		return readableSpace(ctx, tx, people.Actor(ctx), key)
	})
	switch {
	case errors.Is(err, access.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
		return "", false
	case err != nil:
		s.failAction(w, r, err)
		return "", false
	}
	return sp.ID, true
}

func (s *Server) editSpace(w http.ResponseWriter, r *http.Request) {
	var req struct {
		spaceRequest
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	if id, ok := s.spaceID(w, r, req.Space); ok {
		s.act(w, r, a, wiki.EditSpace{By: a.By, Space: id, Name: &req.Name, Description: &req.Description})
	}
}

func (s *Server) archiveSpace(w http.ResponseWriter, r *http.Request) {
	var req struct {
		spaceRequest
		Archived bool `json:"archived"`
	}
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	if id, ok := s.spaceID(w, r, req.Space); ok {
		s.act(w, r, a, wiki.ArchiveSpace{By: a.By, Space: id, Archived: req.Archived})
	}
}

func (s *Server) setSpaceMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		spaceRequest
		Person string `json:"person"`
		Role   string `json:"role"`
	}
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	if id, ok := s.spaceID(w, r, req.Space); ok {
		s.actMember(w, r, a, id, req.Person, wiki.SetSpaceMember{By: a.By, Space: id, Person: req.Person, Role: access.Role(req.Role)})
	}
}

func (s *Server) removeSpaceMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		spaceRequest
		Person string `json:"person"`
	}
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	if id, ok := s.spaceID(w, r, req.Space); ok {
		s.actMember(w, r, a, id, req.Person, wiki.RemoveSpaceMember{By: a.By, Space: id, Person: req.Person})
	}
}
