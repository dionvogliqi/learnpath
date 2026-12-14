package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dionvogliqi/learnpath/internal/app"
	"github.com/dionvogliqi/learnpath/internal/coach"
	"github.com/dionvogliqi/learnpath/internal/learn"
)

const (
	maxCoachMessage = 500
	runKeep         = 10 * time.Minute // how long a finished run can still be read
)

// coachRun is one message being carried out in the background. The page polls it.
type coachRun struct {
	id     string
	uid    int64
	cancel context.CancelFunc

	mu       sync.Mutex
	events   []coach.Event
	result   coach.RunResult
	readErr  bool // the path could not be read, so nothing ran
	done     bool
	stopping bool
	ended    time.Time
}

func (r *coachRun) report(e coach.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

func (r *coachRun) finish(res coach.RunResult, readErr bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.result, r.readErr, r.done, r.ended = res, readErr, true, time.Now()
}

func (r *coachRun) stop() {
	r.mu.Lock()
	r.stopping = !r.done
	r.mu.Unlock()
	r.cancel()
}

// coachRuns holds the runs in memory: at most one working run per learner.
type coachRuns struct {
	mu     sync.Mutex
	byID   map[string]*coachRun
	active map[int64]*coachRun
}

func newCoachRuns() *coachRuns {
	return &coachRuns{byID: map[string]*coachRun{}, active: map[int64]*coachRun{}}
}

// start begins a run for uid, or returns the learner's run that is still working.
func (rs *coachRuns) start(svc *app.Service, log *slog.Logger, uid int64, message string) (*coachRun, error) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.prune(time.Now())
	if r := rs.active[uid]; r != nil {
		return r, nil
	}
	id, err := newRunID()
	if err != nil {
		return nil, err
	}
	// The run outlives the request that started it; Stop or the coach's own deadline ends it.
	ctx, cancel := context.WithCancel(context.Background())
	r := &coachRun{id: id, uid: uid, cancel: cancel}
	rs.byID[id], rs.active[uid] = r, r

	go func() {
		defer cancel()
		defer func() {
			if p := recover(); p != nil {
				log.Error("coach run panicked", "panic", fmt.Sprint(p))
				r.finish(coach.RunResult{Outcome: coach.OutcomeCrashed}, false)
			}
			rs.mu.Lock()
			if rs.active[uid] == r {
				delete(rs.active, uid)
			}
			rs.mu.Unlock()
		}()
		res, err := svc.Coach(ctx, uid, message, r.report)
		if err != nil {
			log.Error("coach: reading the path failed", "err", err)
		}
		r.finish(res, err != nil)
	}()
	return r, nil
}

// get returns uid's run with this ID, or nil.
func (rs *coachRuns) get(id string, uid int64) *coachRun {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if r := rs.byID[id]; r != nil && r.uid == uid {
		return r
	}
	return nil
}

// prune forgets finished runs older than runKeep. The caller holds rs.mu.
func (rs *coachRuns) prune(now time.Time) {
	for id, r := range rs.byID {
		r.mu.Lock()
		old := r.done && now.Sub(r.ended) > runKeep
		r.mu.Unlock()
		if old {
			delete(rs.byID, id)
		}
	}
}

func newRunID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("web: run id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// coachFormData is the message box.
type coachFormData struct {
	Message string
	Error   string
}

// coachRunData is a run as the page shows it.
type coachRunData struct {
	ID       string
	Working  bool
	Stopping bool
	Events   []coach.Event
	Reply    string
	Outcome  string // what happened, when it was not a plain answer
	Manual   bool   // point to doing it by hand
	Changed  bool
}

func (r *coachRun) view() coachRunData {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := coachRunData{ID: r.id, Working: !r.done, Stopping: r.stopping, Events: append([]coach.Event(nil), r.events...)}
	if !r.done {
		return d
	}
	d.Reply, d.Changed = r.result.Reply, r.result.Changed
	d.Outcome, d.Manual = outcomeText(r.result, r.readErr)
	return d
}

// outcomeText says how a run ended, unless Claude simply answered.
func outcomeText(res coach.RunResult, readErr bool) (string, bool) {
	kept := " Nothing changed."
	if res.Changed {
		kept = " What it did above is kept."
	}
	switch {
	case readErr:
		return "The coach couldn't read your path, so nothing changed.", true
	case res.Outcome == coach.OutcomeDone:
		return "", false
	case res.Outcome == coach.OutcomeUnavailable:
		return "The coach can't reach Claude right now, so nothing changed.", true
	case res.Outcome == coach.OutcomeFailed:
		return "Claude stopped answering partway." + kept, !res.Changed
	case res.Outcome == coach.OutcomeRefused:
		return "Claude declined that request." + kept, false
	case res.Outcome == coach.OutcomeCutOff:
		return "Claude's reply was cut off." + kept, false
	case res.Outcome == coach.OutcomeTurnLimit:
		return fmt.Sprintf("The coach used all %d of its turns and stopped.", coach.MaxTurns) + kept, false
	case res.Outcome == coach.OutcomeStopped:
		return "Stopped." + kept, false
	case res.Outcome == coach.OutcomeTimedOut:
		return "The coach ran out of time and stopped." + kept, false
	default:
		return "The coach stopped unexpectedly. Your path is safe." + kept, false
	}
}

func (s *Server) coachForm(w http.ResponseWriter, r *http.Request, uid int64, _ learn.Profile) {
	s.fragment(w, "coach", coachFormData{})
}

func (s *Server) coachStart(w http.ResponseWriter, r *http.Request, uid int64, _ learn.Profile) {
	msg := strings.TrimSpace(r.FormValue("message"))
	switch {
	case msg == "":
		s.fragment(w, "coach", coachFormData{Error: "Tell the coach what you'd like to change."})
		return
	case utf8.RuneCountInString(msg) > maxCoachMessage:
		s.fragment(w, "coach", coachFormData{Message: msg, Error: fmt.Sprintf("Keep it under %d characters.", maxCoachMessage)})
		return
	}
	run, err := s.runs.start(s.svc, s.log, uid, msg)
	if err != nil {
		s.serverError(w, err)
		return
	}
	s.fragment(w, "coachrun", run.view())
}

func (s *Server) coachRunState(w http.ResponseWriter, r *http.Request, uid int64, _ learn.Profile) {
	run := s.runs.get(r.PathValue("id"), uid)
	if run == nil {
		http.Error(w, "That coach run isn't yours or has ended.", http.StatusNotFound)
		return
	}
	d := run.view()
	if !d.Working && d.Changed {
		w.Header().Set("HX-Trigger", "path-changed") // the card and progress line reload
	}
	s.fragment(w, "coachrun", d)
}

func (s *Server) coachStop(w http.ResponseWriter, r *http.Request, uid int64, _ learn.Profile) {
	run := s.runs.get(r.PathValue("id"), uid)
	if run == nil {
		http.Error(w, "That coach run isn't yours or has ended.", http.StatusNotFound)
		return
	}
	run.stop()
	s.fragment(w, "coachrun", run.view())
}
