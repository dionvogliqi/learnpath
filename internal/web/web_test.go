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

	"github.com/dionvogliqi/learnpath/internal/app"
	"github.com/dionvogliqi/learnpath/internal/coach"
	"github.com/dionvogliqi/learnpath/internal/graph"
	"github.com/dionvogliqi/learnpath/internal/learn"
	"github.com/dionvogliqi/learnpath/internal/llm"
	"github.com/dionvogliqi/learnpath/internal/store"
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

// liveFake answers content and grading jobs; everything else falls back.
func liveFake(verdict string) func(llm.Request) ([]byte, error) {
	return func(r llm.Request) ([]byte, error) {
		switch {
		case strings.Contains(r.System, "[job:content]"):
			return []byte(`{"body":"You know try/catch. In Go, errors are values.","task":"Return an error.","docs_url":"https://go.dev/doc/","question":"What do you check first?"}`), nil
		case strings.Contains(r.System, "[job:grade]"):
			return []byte(`{"verdict":"` + verdict + `","feedback":"Nice."}`), nil
		}
		return nil, llm.ErrUnavailable
	}
}

func (e *env) today(uid int64) app.Today {
	e.t.Helper()
	t, err := e.svc.Today(context.Background(), uid)
	if err != nil || t.Step == nil {
		e.t.Fatalf("Today = %+v, %v", t, err)
	}
	return t
}

func stepURL(id int64, action string) string { return "/steps/" + itoa(id) + "/" + action }

func TestTodayCardLoadsContentLazily(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.onboard("Ana")
	id := e.today(uid).Step.ID
	body := e.do("GET", "/", uid, nil, false).Body.String()
	if !strings.Contains(body, `hx-get="`+stepURL(id, "content")+`"`) {
		t.Errorf("today page: %s", body)
	}
	content := e.do("GET", stepURL(id, "content"), uid, nil, true).Body.String()
	if !strings.Contains(content, "Done") || !strings.Contains(content, "Too easy, skip") || !strings.Contains(content, "Offline mode") {
		t.Errorf("content fragment: %s", content)
	}
}

func TestCheckFlowRight(t *testing.T) {
	fake := &llm.Fake{}
	e := newEnv(t, fake, false)
	uid := e.onboard("Ana")
	fake.Respond = liveFake("right")
	id := e.today(uid).Step.ID
	e.do("GET", stepURL(id, "content"), uid, nil, true)

	check := e.do("POST", stepURL(id, "done"), uid, url.Values{}, true).Body.String()
	if !strings.Contains(check, "What do you check first?") || !strings.Contains(check, "Skip check") {
		t.Fatalf("check form: %s", check)
	}
	res := e.do("POST", stepURL(id, "check"), uid, url.Values{"answer": {"the error"}}, true).Body.String()
	if !strings.Contains(res, "Next up") || !strings.Contains(res, "Nice.") {
		t.Errorf("result: %s", res)
	}
}

func TestCheckFlowCloseOffersMarkDone(t *testing.T) {
	fake := &llm.Fake{}
	e := newEnv(t, fake, false)
	uid := e.onboard("Ana")
	fake.Respond = liveFake("close")
	id := e.today(uid).Step.ID
	res := e.do("POST", stepURL(id, "check"), uid, url.Values{"answer": {"hmm"}}, true).Body.String()
	if !strings.Contains(res, "Mark done anyway") || !strings.Contains(res, "Try again") {
		t.Errorf("close result: %s", res)
	}
	acc := e.do("POST", stepURL(id, "accept"), uid, url.Values{}, true).Body.String()
	if !strings.Contains(acc, "Marked as done") {
		t.Errorf("accept: %s", acc)
	}
}

func TestCheckFlowLLMDown(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.onboard("Ana")
	id := e.today(uid).Step.ID
	res := e.do("POST", stepURL(id, "done"), uid, url.Values{}, true).Body.String()
	if strings.Contains(res, "<textarea") || !strings.Contains(res, "Marked as done") || !strings.Contains(res, "Next up") {
		t.Errorf("offline done: %s", res)
	}
}

func TestEmptyAnswerShowsInlineError(t *testing.T) {
	fake := &llm.Fake{}
	e := newEnv(t, fake, false)
	uid := e.onboard("Ana")
	fake.Respond = liveFake("right")
	id := e.today(uid).Step.ID
	rec := e.do("POST", stepURL(id, "check"), uid, url.Values{"answer": {"  "}}, true)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Write a short answer") || !strings.Contains(rec.Body.String(), "<textarea") {
		t.Errorf("got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestSkipShowsOffer(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.onboard("Ana")
	st := e.today(uid).Step
	body := e.do("POST", stepURL(st.ID, "skip"), uid, url.Values{}, true).Body.String()
	if !strings.Contains(body, "Skip the rest of") || !strings.Contains(body, "/skills/"+strconv.Itoa(st.SkillID)+"/skip-rest") {
		t.Errorf("skip: %s", body)
	}
	rest := e.do("POST", "/skills/"+strconv.Itoa(st.SkillID)+"/skip-rest", uid, url.Values{}, true).Body.String()
	if !strings.Contains(rest, "Your path changed") {
		t.Errorf("skip-rest: %s", rest)
	}
}

func TestForeignStepIs404(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	a := e.onboard("A")
	b := e.onboard("B")
	id := e.today(a).Step.ID
	for _, action := range []string{"done", "check", "accept", "skip"} {
		if rec := e.do("POST", stepURL(id, action), b, url.Values{"answer": {"x"}}, true); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d", action, rec.Code)
		}
	}
	if rec := e.do("GET", stepURL(id, "content"), b, nil, true); rec.Code != http.StatusNotFound {
		t.Errorf("content = %d", rec.Code)
	}
	if rec := e.do("POST", "/steps/abc/done", b, url.Values{}, true); rec.Code != http.StatusBadRequest {
		t.Errorf("bad id = %d", rec.Code)
	}
}

func TestGoalReachedPage(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.onboard("Ana")
	gap, _ := e.svc.GapView(context.Background(), uid)
	for _, g := range gap {
		e.svc.RemoveGapSkill(context.Background(), uid, g.SkillID)
	}
	if body := e.do("GET", "/", uid, nil, false).Body.String(); !strings.Contains(body, "reached your goal") {
		t.Errorf("goal page: %s", body)
	}
}

func TestDemoRouteOnlyWithDemoFlag(t *testing.T) {
	off := newEnv(t, llm.Off{}, false)
	uid := off.onboard("Ana")
	if rec := off.do("POST", "/demo/advance", uid, url.Values{}, false); rec.Code == http.StatusSeeOther {
		t.Error("demo route should not exist without DEMO=1")
	}

	e := newEnv(t, llm.Off{}, true)
	uid = e.onboard("Ana")
	e.svc.AcceptDone(context.Background(), uid, e.today(uid).Step.ID)
	for range 3 {
		if rec := e.do("POST", "/demo/advance", uid, url.Values{}, false); rec.Code != http.StatusSeeOther {
			t.Fatalf("advance = %d", rec.Code)
		}
	}
	if body := e.do("GET", "/", uid, nil, false).Body.String(); !strings.Contains(body, `hx-get="/recap"`) {
		t.Errorf("no recap after 3 days: %s", body)
	}
	if recap := e.do("GET", "/recap", uid, nil, true).Body.String(); !strings.Contains(recap, "Welcome back") || !strings.Contains(recap, "Offline mode") {
		t.Errorf("recap fragment: %s", recap)
	}
}

// When no skills could be worked out for the goal, Today must say so instead of "goal reached".
func TestTodayWithoutTargetsAsksForSkills(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.login("Ana")
	p := learn.Profile{UserID: uid, Goal: learn.Goal{Kind: learn.GoalRole, Text: "become a pastry chef"}}
	if _, err := e.svc.SaveProfile(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	body := e.do("GET", "/", uid, nil, false).Body.String()
	if strings.Contains(body, "reached your goal") || !strings.Contains(body, "couldn't work out which skills") {
		t.Errorf("today: %s", body)
	}
	if gap := e.do("GET", "/gap", uid, nil, false).Body.String(); strings.Contains(gap, "already have what this goal needs") {
		t.Errorf("gap page claims the goal is met: %s", gap)
	}
}

// Done asks only the question the user saw. When the card showed fallback content, nothing was
// cached, and Done must not call the LLM again: it marks the step done.
func TestDoneDoesNotRegenerateContent(t *testing.T) {
	fake := &llm.Fake{}
	e := newEnv(t, fake, false)
	uid := e.onboard("Ana")
	id := e.today(uid).Step.ID
	e.do("GET", stepURL(id, "content"), uid, nil, true) // LLM down: fallback content, not cached
	fake.Respond = liveFake("right")                    // LLM comes back before the click
	before := len(fake.Calls)
	res := e.do("POST", stepURL(id, "done"), uid, url.Values{}, true).Body.String()
	if n := len(fake.Calls) - before; n != 0 || !strings.Contains(res, "Marked as done") {
		t.Errorf("Done made %d LLM calls: %s", n, res)
	}
}
