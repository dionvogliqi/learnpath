package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/dionvogliqi/learnpath/internal/app"
	"github.com/dionvogliqi/learnpath/internal/coach"
	"github.com/dionvogliqi/learnpath/internal/learn"
	"github.com/dionvogliqi/learnpath/internal/store"
)

type todayData struct {
	app.Today
	Segments []string      // one per step: "done", "now" or ""
	Coach    coachFormData // the empty message box under the card
}

// todayPage is the daily card. The step's content loads separately, so a slow LLM never delays the page.
func (s *Server) todayPage(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	t, err := s.svc.Today(r.Context(), uid)
	if err != nil {
		s.fail(w, err)
		return
	}
	d := todayData{Today: t, Segments: make([]string, t.Total)}
	for i := range d.Segments {
		switch {
		case i < t.Done:
			d.Segments[i] = "done"
		case i == t.Done:
			d.Segments[i] = "now"
		}
	}
	title := "Today"
	if t.GoalReached {
		title = "Goal reached"
	}
	s.render(w, http.StatusOK, "today", view{Title: title, Nav: "today", User: p.Name, Data: d})
}

type contentData struct {
	Step    learn.Step
	Content learn.Content
	Offline bool
}

func (s *Server) stepContent(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	id, ok := pathID(r, "id")
	if !ok {
		http.Error(w, "Unknown step.", http.StatusBadRequest)
		return
	}
	st, c, src, err := s.stepAndContent(r, uid, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.fragment(w, "content", contentData{Step: st, Content: c, Offline: offline(src)})
}

func (s *Server) stepAndContent(r *http.Request, uid, id int64) (learn.Step, learn.Content, coach.Source, error) {
	c, src, err := s.svc.Content(r.Context(), uid, id)
	if err != nil {
		return learn.Step{}, c, src, err
	}
	pv, err := s.svc.Path(r.Context(), uid)
	if err != nil {
		return learn.Step{}, c, src, err
	}
	for _, st := range pv.Steps {
		if st.ID == id {
			return st, c, src, nil
		}
	}
	return learn.Step{}, c, src, store.ErrNotFound
}

type checkData struct {
	Step     learn.Step
	Question string
	Answer   string
	Error    string
}

type resultData struct {
	Step      learn.Step
	Verdict   learn.Verdict // "" when the step was accepted without a check
	Feedback  string
	Accepted  bool
	Review    bool // a review step was added
	Diff      learn.Diff
	OfferID   int // offer to skip the rest of this skill
	OfferName string
	Next      *learn.Step
}

// done starts the check, or marks the step done when there is no question to ask.
func (s *Server) done(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	id, ok := pathID(r, "id")
	if !ok {
		http.Error(w, "Unknown step.", http.StatusBadRequest)
		return
	}
	st, q, err := s.svc.Question(r.Context(), uid, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if q != "" {
		s.fragment(w, "check", checkData{Step: st, Question: q})
		return
	}
	s.accept(w, r, uid, p)
}

func (s *Server) check(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	id, ok := pathID(r, "id")
	if !ok {
		http.Error(w, "Unknown step.", http.StatusBadRequest)
		return
	}
	answer := r.FormValue("answer")
	res, err := s.svc.SubmitAnswer(r.Context(), uid, id, answer)
	if errors.Is(err, app.ErrEmptyAnswer) {
		st, q, err := s.svc.Question(r.Context(), uid, id)
		if err != nil {
			s.fail(w, err)
			return
		}
		s.fragment(w, "check", checkData{Step: st, Question: q, Error: "Write a short answer first, or skip the check."})
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	d := resultData{
		Step: res.Step, Verdict: res.Grade.Verdict, Feedback: res.Grade.Feedback,
		Accepted: res.Accepted, Next: res.Next,
	}
	if res.Diff != nil {
		d.Review, d.Diff = true, *res.Diff
	}
	if res.Followup == learn.FollowupOfferSkipSkill {
		d.OfferID, d.OfferName = res.Step.SkillID, res.Step.SkillName
	}
	s.fragment(w, "result", d)
}

// accept marks the step done without a check ("Skip check" and "Mark done anyway").
func (s *Server) accept(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	id, ok := pathID(r, "id")
	if !ok {
		http.Error(w, "Unknown step.", http.StatusBadRequest)
		return
	}
	next, err := s.svc.AcceptDone(r.Context(), uid, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.fragment(w, "result", resultData{Accepted: true, Next: next})
}

func (s *Server) skip(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	id, ok := pathID(r, "id")
	if !ok {
		http.Error(w, "Unknown step.", http.StatusBadRequest)
		return
	}
	res, err := s.svc.SkipStep(r.Context(), uid, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.fragment(w, "result", resultData{Diff: res.Diff, OfferID: res.OfferSkillID, OfferName: res.OfferSkillName, Next: res.Next})
}

func (s *Server) skipRest(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	skill, err := strconv.Atoi(r.PathValue("skill"))
	if err != nil {
		http.Error(w, "Unknown skill.", http.StatusBadRequest)
		return
	}
	diff, err := s.svc.SkipRestOfSkill(r.Context(), uid, skill)
	if err != nil {
		s.fail(w, err)
		return
	}
	t, err := s.svc.Today(r.Context(), uid)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.fragment(w, "result", resultData{Diff: diff, Next: t.Step})
}

func (s *Server) later(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	s.render(w, http.StatusOK, "later", view{Title: "See you tomorrow", Nav: "today", User: p.Name})
}

func (s *Server) advanceDay(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.AdvanceDay(r.Context()); err != nil {
		s.serverError(w, err)
		return
	}
	redirect(w, r, "/")
}

type recapData struct {
	Bullets []string
	Offline bool
}

// recap is loaded into the daily card after the page renders, so a slow LLM never delays the page.
func (s *Server) recap(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	bullets, src, err := s.svc.Recap(r.Context(), uid)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.fragment(w, "recap", recapData{Bullets: bullets, Offline: offline(src)})
}
