package web

import (
	"net/http"

	"github.com/dionvogliqi/learnpath/internal/learn"
)

// routes registers the path and daily-loop pages.
func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.withUser(s.home))
	mux.HandleFunc("GET /gap", s.withUser(s.gapPage))
	mux.HandleFunc("POST /gap/remove/{skill}", s.withUser(s.removeGap))
	mux.HandleFunc("POST /gap/add", s.withUser(s.addGap))
	mux.HandleFunc("GET /path", s.withUser(s.pathPage))

	mux.HandleFunc("GET /steps/{id}/content", s.withUser(s.stepContent))
	mux.HandleFunc("POST /steps/{id}/done", s.withUser(s.done))
	mux.HandleFunc("POST /steps/{id}/check", s.withUser(s.check))
	mux.HandleFunc("POST /steps/{id}/accept", s.withUser(s.accept))
	mux.HandleFunc("POST /steps/{id}/skip", s.withUser(s.skip))
	mux.HandleFunc("POST /skills/{skill}/skip-rest", s.withUser(s.skipRest))
	mux.HandleFunc("GET /recap", s.withUser(s.recap))
	mux.HandleFunc("GET /later", s.withUser(s.later))

	mux.HandleFunc("GET /coach", s.withUser(s.coachForm))
	mux.HandleFunc("POST /coach", s.withUser(s.coachStart))
	mux.HandleFunc("GET /coach/runs/{id}", s.withUser(s.coachRunState))
	mux.HandleFunc("POST /coach/runs/{id}/stop", s.withUser(s.coachStop))
	if s.demo {
		mux.HandleFunc("POST /demo/advance", s.advanceDay)
	}
}

// home sends people without a goal to the intro; everyone else gets today's card.
func (s *Server) home(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	if p.Goal.Text == "" {
		redirect(w, r, "/intro")
		return
	}
	s.todayPage(w, r, uid, p)
}
