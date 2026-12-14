package web

import (
	"net/http"
	"strconv"

	"github.com/dionvogliqi/learnpath/internal/app"
	"github.com/dionvogliqi/learnpath/internal/graph"
	"github.com/dionvogliqi/learnpath/internal/learn"
)

type gapData struct {
	Gap    []learn.GapSkill
	Diff   learn.Diff
	Skills []graph.Skill
	Goal   learn.Goal
}

func (s *Server) gapData(r *http.Request, uid int64, p learn.Profile, diff learn.Diff) (gapData, error) {
	gap, err := s.svc.GapView(r.Context(), uid)
	return gapData{Gap: gap, Diff: diff, Skills: s.graph.All(), Goal: p.Goal}, err
}

func (s *Server) gapPage(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	d, err := s.gapData(r, uid, p, learn.Diff{})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, http.StatusOK, "gap", view{Title: "Your gap", Nav: "gap", User: p.Name, Data: d})
}

// gapChanged answers a gap edit: the updated list with a banner for htmx, a redirect otherwise.
func (s *Server) gapChanged(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile, diff learn.Diff) {
	if !isHTMX(r) {
		redirect(w, r, "/gap")
		return
	}
	d, err := s.gapData(r, uid, p, diff)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.fragment(w, "gaplist", d)
}

func (s *Server) removeGap(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	id, err := strconv.Atoi(r.PathValue("skill"))
	if err != nil {
		http.Error(w, "Unknown skill.", http.StatusBadRequest)
		return
	}
	diff, err := s.svc.RemoveGapSkill(r.Context(), uid, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.gapChanged(w, r, uid, p, diff)
}

func (s *Server) addGap(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	sk, ok := s.graph.Find(r.FormValue("skill"))
	if !ok {
		http.Error(w, "Pick a skill from the list.", http.StatusBadRequest)
		return
	}
	diff, err := s.svc.AddGapSkill(r.Context(), uid, sk.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.gapChanged(w, r, uid, p, diff)
}

type pathData struct {
	app.PathView
	Pace   int
	NextID int64
}

func (s *Server) pathPage(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	pv, err := s.svc.Path(r.Context(), uid)
	if err != nil {
		s.fail(w, err)
		return
	}
	d := pathData{PathView: pv, Pace: p.PacePerWeek}
	if next, ok := learn.Next(pv.Steps); ok {
		d.NextID = next.ID
	}
	s.render(w, http.StatusOK, "path", view{Title: "Your path", Nav: "path", User: p.Name, Data: d})
}
