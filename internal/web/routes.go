package web

import (
	"net/http"

	"github.com/dion-flovi/learnpath/internal/learn"
)

// routes registers the path and daily-loop pages.
func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.withUser(s.home))
}

// home sends people without a goal to the intro; everyone else gets today's card.
func (s *Server) home(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	if p.Goal.Text == "" {
		redirect(w, r, "/intro")
		return
	}
	redirect(w, r, "/gap")
}
