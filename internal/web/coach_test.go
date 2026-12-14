package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dionvogliqi/learnpath/internal/llm"
)

// chatter is an llm.Client and llm.Chatter whose turns get their context, so a test can hold a run
// open and see Stop arrive. JSON is always unavailable, so the rest of the app runs on fallbacks.
type chatter struct {
	turn func(ctx context.Context, n int) (llm.Reply, error)
}

func (c *chatter) JSON(context.Context, llm.Request) ([]byte, error) { return nil, llm.ErrUnavailable }
func (c *chatter) NewChat(string, []llm.Tool) llm.Chat               { return &chat{c: c} }

type chat struct {
	c *chatter
	n int
}

func (ch *chat) Send(ctx context.Context, _ string) (llm.Reply, error) { return ch.next(ctx) }
func (ch *chat) SendResults(ctx context.Context, _ []llm.ToolResult) (llm.Reply, error) {
	return ch.next(ctx)
}
func (ch *chat) next(ctx context.Context) (llm.Reply, error) {
	n := ch.n
	ch.n++
	return ch.c.turn(ctx, n)
}

// blocking answers nothing until the run's context ends, like a Claude call still in flight.
func blocking() *chatter {
	return &chatter{turn: func(ctx context.Context, _ int) (llm.Reply, error) {
		<-ctx.Done()
		return llm.Reply{}, errors.Join(llm.ErrUnavailable, ctx.Err())
	}}
}

var runURL = regexp.MustCompile(`hx-get="(/coach/runs/[0-9a-f]+)"`)

// startCoach sends a message and returns the run's URL.
func (e *env) startCoach(uid int64, message string) string {
	e.t.Helper()
	rec := e.do("POST", "/coach", uid, url.Values{"message": {message}}, true)
	m := runURL.FindStringSubmatch(rec.Body.String())
	if rec.Code != http.StatusOK || m == nil {
		e.t.Fatalf("POST /coach: %d %s", rec.Code, rec.Body)
	}
	return m[1]
}

// waitRun polls a run until it stops asking to be polled, and returns the last response.
func (e *env) waitRun(uid int64, path string) (string, http.Header) {
	e.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		rec := e.do("GET", path, uid, nil, true)
		if rec.Code != http.StatusOK {
			e.t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
		}
		if body := rec.Body.String(); !strings.Contains(body, `hx-trigger="every 1s"`) {
			return body, rec.Header()
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("run %s still working", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTodayHasCoachAndReloadsOnChange(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.onboard("Ana")
	body := e.do("GET", "/", uid, nil, false).Body.String()
	for _, want := range []string{`hx-post="/coach"`, "Tell your coach", `hx-trigger="path-changed from:body"`} {
		if !strings.Contains(body, want) {
			t.Errorf("Today is missing %q", want)
		}
	}
}

func TestCoachEmptyMessage(t *testing.T) {
	e := newEnv(t, blocking(), false)
	uid := e.onboard("Ana")
	body := e.do("POST", "/coach", uid, url.Values{"message": {"   "}}, true).Body.String()
	if !strings.Contains(body, "Tell the coach what you&#39;d like to change.") || runURL.MatchString(body) {
		t.Errorf("empty message: %s", body)
	}
}

func TestCoachRunActsAndReloadsTheCard(t *testing.T) {
	var stepID int64
	c := &chatter{turn: func(_ context.Context, n int) (llm.Reply, error) {
		if n == 0 {
			return llm.Reply{Stop: llm.StopTools, Calls: []llm.ToolCall{
				{ID: "a", Name: "skip_step", Input: json.RawMessage(fmt.Sprintf(`{"step_id":%d}`, stepID))},
			}}, nil
		}
		return llm.Reply{Stop: llm.StopDone, Text: "Skipped today's step."}, nil
	}}
	e := newEnv(t, c, false)
	uid := e.onboard("Ana")
	today := e.today(uid).Step
	stepID = today.ID

	run := e.startCoach(uid, "skip this one")
	body, h := e.waitRun(uid, run)
	if !strings.Contains(body, "Skipped today&#39;s step.") || !strings.Contains(body, "Skipped") || !strings.Contains(body, today.Title) {
		t.Errorf("finished run: %s", body)
	}
	if h.Get("HX-Trigger") != "path-changed" {
		t.Errorf("HX-Trigger = %q; the card should reload after a change", h.Get("HX-Trigger"))
	}
	if next := e.today(uid).Step; next.ID == today.ID {
		t.Error("today's step was not skipped")
	}
	if !strings.Contains(body, `hx-get="/coach"`) {
		t.Error("a finished run should offer to tell the coach something else")
	}
}

func TestCoachStop(t *testing.T) {
	e := newEnv(t, blocking(), false)
	uid := e.onboard("Ana")
	run := e.startCoach(uid, "do Go first")
	if body := e.do("GET", run, uid, nil, true).Body.String(); !strings.Contains(body, "/stop") {
		t.Fatalf("a working run should offer Stop: %s", body)
	}
	e.do("POST", run+"/stop", uid, nil, true)
	body, h := e.waitRun(uid, run)
	if !strings.Contains(body, "Stopped.") || h.Get("HX-Trigger") != "" {
		t.Errorf("stopped run: %s (HX-Trigger %q)", body, h.Get("HX-Trigger"))
	}
}

func TestCoachOffline(t *testing.T) {
	e := newEnv(t, llm.Off{}, false)
	uid := e.onboard("Ana")
	body, h := e.waitRun(uid, e.startCoach(uid, "slow down"))
	for _, want := range []string{"can&#39;t reach Claude", "nothing changed", `href="/profile"`, `href="/gap"`} {
		if !strings.Contains(body, want) {
			t.Errorf("offline run is missing %q: %s", want, body)
		}
	}
	if h.Get("HX-Trigger") != "" {
		t.Error("nothing changed, so nothing should reload")
	}
}

func TestCoachRunIsPrivate(t *testing.T) {
	e := newEnv(t, blocking(), false)
	ana, bo := e.onboard("Ana"), e.onboard("Bo")
	run := e.startCoach(ana, "skip")
	if rec := e.do("GET", run, bo, nil, true); rec.Code != http.StatusNotFound {
		t.Errorf("another learner's run: %d", rec.Code)
	}
	if rec := e.do("POST", run+"/stop", bo, nil, true); rec.Code != http.StatusNotFound {
		t.Errorf("stopping another learner's run: %d", rec.Code)
	}
	if rec := e.do("GET", "/coach/runs/nope", ana, nil, true); rec.Code != http.StatusNotFound {
		t.Errorf("unknown run: %d", rec.Code)
	}
	e.do("POST", run+"/stop", ana, nil, true)
	e.waitRun(ana, run)
}

func TestCoachOneRunAtATime(t *testing.T) {
	e := newEnv(t, blocking(), false)
	uid := e.onboard("Ana")
	first := e.startCoach(uid, "skip")
	if second := e.startCoach(uid, "slow down"); second != first {
		t.Errorf("a second message started run %s while %s was working", second, first)
	}
	e.do("POST", first+"/stop", uid, nil, true)
	e.waitRun(uid, first)
}
