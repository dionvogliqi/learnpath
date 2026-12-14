// Package web serves the HTML interface: server-rendered pages with htmx for in-place updates.
package web

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/dionvogliqi/learnpath/internal/app"
	"github.com/dionvogliqi/learnpath/internal/coach"
	"github.com/dionvogliqi/learnpath/internal/graph"
	"github.com/dionvogliqi/learnpath/internal/learn"
	"github.com/dionvogliqi/learnpath/internal/store"
)

//go:embed templates static
var assets embed.FS

// Server holds the handlers' dependencies.
type Server struct {
	svc   *app.Service
	graph *graph.Graph
	demo  bool
	log   *slog.Logger
	base  *template.Template            // layout + partials, for fragments
	pages map[string]*template.Template // page name → base + page
	runs  *coachRuns
}

// New returns the HTTP handler for the whole interface.
// demo turns on the "advance a day" control used to show the coming-back flow.
func New(svc *app.Service, g *graph.Graph, demo bool, log *slog.Logger) (http.Handler, error) {
	s := &Server{svc: svc, graph: g, demo: demo, log: log, pages: make(map[string]*template.Template), runs: newCoachRuns()}
	if err := s.parseTemplates(); err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	static, err := fs.Sub(assets, "static")
	if err != nil {
		return nil, err
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })

	mux.HandleFunc("GET /who", s.who)
	mux.HandleFunc("POST /who", s.login)
	mux.HandleFunc("GET /intro", s.withUser(s.intro))
	mux.HandleFunc("POST /intro", s.withUser(s.parseIntro))
	mux.HandleFunc("GET /profile", s.withUser(s.profilePage))
	mux.HandleFunc("POST /profile", s.withUser(s.saveProfile))
	s.routes(mux)
	return mux, nil
}

func (s *Server) parseTemplates() error {
	funcs := template.FuncMap{
		"levelName":       levelName,
		"duration":        duration,
		"plural":          plural,
		"stepMark":        stepMark,
		"seq":             func(n int) []int { return make([]int, n) },
		"add":             func(a, b int) int { return a + b },
		"splitParagraphs": splitParagraphs,
	}
	base, err := template.New("").Funcs(funcs).ParseFS(assets, "templates/layout.html", "templates/partials/*.html")
	if err != nil {
		return fmt.Errorf("web: templates: %w", err)
	}
	s.base = base
	pages, err := fs.Glob(assets, "templates/pages/*.html")
	if err != nil {
		return err
	}
	for _, p := range pages {
		t, err := template.Must(base.Clone()).ParseFS(assets, p)
		if err != nil {
			return fmt.Errorf("web: template %s: %w", p, err)
		}
		name := strings.TrimSuffix(strings.TrimPrefix(p, "templates/pages/"), ".html")
		s.pages[name] = t
	}
	return nil
}

// view is what every page template receives.
type view struct {
	Title   string
	Nav     string // which nav item is current
	User    string
	Demo    bool
	Offline bool // some content on the page came from a fallback
	Data    any
}

// render writes a full page. It renders into a buffer so a template error never leaves a half-written page.
func (s *Server) render(w http.ResponseWriter, status int, page string, v view) {
	t, ok := s.pages[page]
	if !ok {
		s.serverError(w, fmt.Errorf("web: no page %q", page))
		return
	}
	v.Demo = s.demo
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", v); err != nil {
		s.serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

// fragment writes one named partial template, for htmx swaps.
func (s *Server) fragment(w http.ResponseWriter, name string, data any) {
	var buf bytes.Buffer
	if err := s.base.ExecuteTemplate(&buf, name, data); err != nil {
		s.serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	buf.WriteTo(w)
}

func (s *Server) serverError(w http.ResponseWriter, err error) {
	s.log.Error("web: request failed", "err", err)
	http.Error(w, "Something went wrong on our side. Reload the page to try again.", http.StatusInternalServerError)
}

// fail maps service errors to HTTP responses.
func (s *Server) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "That step isn't on your path.", http.StatusNotFound)
	case errors.Is(err, app.ErrUnknownSkill), errors.Is(err, store.ErrInvalidName):
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		s.serverError(w, err)
	}
}

func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }

// redirect sends the browser elsewhere; for htmx requests it uses HX-Redirect so the whole page changes.
func redirect(w http.ResponseWriter, r *http.Request, to string) {
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", to)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

const cookieName = "uid"

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

type userHandler func(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile)

// withUser loads the profile named by the cookie, or sends the visitor to pick one.
func (s *Server) withUser(h userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil {
			redirect(w, r, "/who")
			return
		}
		uid, err := strconv.ParseInt(c.Value, 10, 64)
		if err != nil {
			redirect(w, r, "/who")
			return
		}
		p, err := s.svc.Profile(r.Context(), uid)
		if errors.Is(err, store.ErrNotFound) {
			redirect(w, r, "/who")
			return
		}
		if err != nil {
			s.serverError(w, err)
			return
		}
		h(w, r, uid, p)
	}
}

func (s *Server) who(w http.ResponseWriter, r *http.Request) {
	users, err := s.svc.Users(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	s.render(w, http.StatusOK, "who", view{Title: "Who's learning?", Data: users})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	uid, err := s.svc.Login(r.Context(), r.FormValue("name"))
	if errors.Is(err, store.ErrInvalidName) {
		users, _ := s.svc.Users(r.Context())
		s.render(w, http.StatusBadRequest, "who", view{Title: "Who's learning?", Data: users})
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: itoa(uid), Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: 365 * 24 * 3600,
	})
	redirect(w, r, "/")
}

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil
}

func offline(src coach.Source) bool { return src == coach.SourceFallback }

var levelNames = [...]string{"New to it", "Basics", "Working", "Strong"}

func levelName(l learn.Level) string {
	if l < 0 || int(l) >= len(levelNames) {
		return ""
	}
	return levelNames[l]
}

// duration formats minutes as "40 min" or "4 h 40 min".
func duration(min int) string {
	h, m := min/60, min%60
	switch {
	case h == 0:
		return fmt.Sprintf("%d min", m)
	case m == 0:
		return fmt.Sprintf("%d h", h)
	default:
		return fmt.Sprintf("%d h %d min", h, m)
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// stepMark is the short state label on the path page.
func stepMark(st learn.Step) string {
	switch st.State {
	case learn.StateVerified:
		return "checked"
	case learn.StateDone:
		if st.CheckPending {
			return "done, check pending"
		}
		return "done"
	case learn.StateSkipped:
		return "skipped"
	}
	return ""
}

// splitParagraphs splits text on blank lines (or single newlines) into paragraphs.
func splitParagraphs(text string) []string {
	var out []string
	for _, p := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
