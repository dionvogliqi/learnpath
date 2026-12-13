package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dion-flovi/learnpath/internal/app"
	"github.com/dion-flovi/learnpath/internal/coach"
	"github.com/dion-flovi/learnpath/internal/graph"
	"github.com/dion-flovi/learnpath/internal/learn"
	"github.com/dion-flovi/learnpath/internal/llm"
	"github.com/dion-flovi/learnpath/internal/store"
)

type env struct {
	t   *testing.T
	h   http.Handler
	svc *app.Service
	g   *graph.Graph
}

func newEnv(t *testing.T, c llm.Client, demo bool) *env {
	t.Helper()
	root := os.DirFS("../..")
	g, err := graph.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	seeds, err := coach.LoadSeeds(root)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := app.New(st, coach.New(c, g, seeds, log), g, func() time.Time { return time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local) })
	h, err := New(svc, g, demo, log)
	if err != nil {
		t.Fatal(err)
	}
	return &env{t: t, h: h, svc: svc, g: g}
}

// do sends a request as user uid (0 = no cookie). htmx marks it as an htmx request.
func (e *env) do(method, path string, uid int64, form url.Values, htmx bool) *httptest.ResponseRecorder {
	e.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if uid != 0 {
		req.AddCookie(&http.Cookie{Name: "uid", Value: itoa(uid)})
	}
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *env) login(name string) int64 {
	e.t.Helper()
	uid, err := e.svc.Login(context.Background(), name)
	if err != nil {
		e.t.Fatal(err)
	}
	return uid
}

func TestRootRedirectsToWhoWithoutCookie(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	rec := e.do("GET", "/", 0, nil, false)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/who" {
		t.Errorf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := e.do("GET", "/who", 0, nil, false); rec.Code != 200 || !strings.Contains(rec.Body.String(), "<form") {
		t.Errorf("/who = %d", rec.Code)
	}
}

func TestLoginSetsCookieAndRedirects(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	rec := e.do("POST", "/who", 0, url.Values{"name": {"Ana"}}, false)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	c := rec.Result().Cookies()
	if len(c) != 1 || c[0].Name != "uid" || !c[0].HttpOnly || c[0].Value == "" {
		t.Errorf("cookies = %+v", c)
	}
	// A new profile has no goal yet, so / sends them to the intro.
	uid := e.login("Ana")
	if rec := e.do("GET", "/", uid, nil, false); rec.Header().Get("Location") != "/intro" {
		t.Errorf("new user / → %q", rec.Header().Get("Location"))
	}
	if rec := e.do("POST", "/who", 0, url.Values{"name": {"  "}}, false); rec.Code != http.StatusBadRequest {
		t.Errorf("empty name = %d", rec.Code)
	}
}

func TestUnknownUserCookieGoesToWho(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	if rec := e.do("GET", "/", 999, nil, false); rec.Header().Get("Location") != "/who" {
		t.Errorf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestIntroFallbackShowsPicker(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.login("Ana")
	rec := e.do("POST", "/intro", uid, url.Values{"text": {"I write TypeScript, want Go"}}, false)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "pick your skills") || !strings.Contains(body, "I write TypeScript, want Go") {
		t.Errorf("got %d: %s", rec.Code, body)
	}
}

func TestSaveProfileRedirectsToGap(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.login("Ana")
	form := url.Values{
		"skill": {"TypeScript", "htmx", ""}, "level": {"3", "1", "2"},
		"years": {"5"}, "goal_kind": {"role"}, "goal_text": {"Go backend developer"}, "pace": {"5"},
	}
	rec := e.do("POST", "/profile", uid, form, false)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/gap" {
		t.Fatalf("got %d %q %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	p, _ := e.svc.Profile(context.Background(), uid)
	if len(p.Skills) != 2 || p.Skills[0].Name != "TypeScript" || p.Skills[1].SkillID >= 0 || p.Goal.Text != "Go backend developer" {
		t.Errorf("profile = %+v", p)
	}
	if rec := e.do("GET", "/profile", uid, nil, false); !strings.Contains(rec.Body.String(), "TypeScript") {
		t.Error("profile page doesn't show saved skills")
	}
}

// onboard creates a user whose goal matches the Go backend preset, so the path exists even offline.
func (e *env) onboard(name string) int64 {
	e.t.Helper()
	uid := e.login(name)
	p := learn.Profile{UserID: uid, Goal: learn.Goal{Kind: learn.GoalRole, Text: "Go backend developer"},
		Skills: []learn.UserSkill{{SkillID: 26, Name: "TypeScript", Level: 3}}}
	if _, err := e.svc.SaveProfile(context.Background(), p); err != nil {
		e.t.Fatal(err)
	}
	return uid
}

func TestRemoveGapSkillShowsBanner(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.onboard("Ana")
	gap, _ := e.svc.GapView(context.Background(), uid)
	rec := e.do("POST", "/gap/remove/"+strconv.Itoa(gap[0].SkillID), uid, url.Values{}, true)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "Your path changed") || !strings.Contains(body, "−") {
		t.Errorf("got %d: %s", rec.Code, body)
	}
	if strings.Contains(body, "<html") {
		t.Error("htmx request should get a fragment, not a page")
	}
	rec = e.do("POST", "/gap/remove/"+strconv.Itoa(gap[1].SkillID), uid, url.Values{}, false)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/gap" {
		t.Errorf("non-htmx = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = e.do("POST", "/gap/add", uid, url.Values{"skill": {"Kubernetes"}}, true)
	if !strings.Contains(rec.Body.String(), "+") || !strings.Contains(rec.Body.String(), "Kubernetes") {
		t.Errorf("add: %s", rec.Body.String())
	}
}

func TestGapPageShowsSkills(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.onboard("Ana")
	body := e.do("GET", "/gap", uid, nil, false).Body.String()
	if !strings.Contains(body, "Golang") || !strings.Contains(body, "/gap/remove/") {
		t.Errorf("gap page: %s", body)
	}
}

func TestPathPageShowsEstimateAndStates(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.onboard("Ana")
	today, _ := e.svc.Today(context.Background(), uid)
	e.svc.AcceptDone(context.Background(), uid, today.Step.ID)
	rec := e.do("GET", "/path", uid, nil, false)
	body := rec.Body.String()
	for _, want := range []string{"sessions a week", "done", "profile updated", today.Step.Title} {
		if !strings.Contains(body, want) {
			t.Errorf("path page missing %q", want)
		}
	}
}

func TestGapRejectsBadSkillID(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.onboard("Ana")
	if rec := e.do("POST", "/gap/remove/abc", uid, url.Values{}, true); rec.Code != http.StatusBadRequest {
		t.Errorf("remove abc = %d", rec.Code)
	}
	if rec := e.do("POST", "/gap/add", uid, url.Values{"skill": {"Not a skill"}}, true); rec.Code != http.StatusBadRequest {
		t.Errorf("add unknown = %d", rec.Code)
	}
}
