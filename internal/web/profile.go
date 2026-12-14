package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/dionvogliqi/learnpath/internal/coach"
	"github.com/dionvogliqi/learnpath/internal/graph"
	"github.com/dionvogliqi/learnpath/internal/learn"
)

func (s *Server) intro(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	s.render(w, http.StatusOK, "intro", view{Title: "Tell it about yourself", User: p.Name})
}

func (s *Server) parseIntro(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	text := strings.TrimSpace(r.FormValue("text"))
	if text == "" {
		s.render(w, http.StatusBadRequest, "intro", view{Title: "Tell it about yourself", User: p.Name})
		return
	}
	parsed, src := s.svc.ParseIntro(r.Context(), text)
	parsed.UserID, parsed.Name, parsed.PacePerWeek = uid, p.Name, p.PacePerWeek
	notice := "Here's what I understood. Fix anything that's off, then save."
	if src == coach.SourceFallback {
		notice = "Couldn't read that automatically, so pick your skills below. Your goal is filled in from what you wrote."
	}
	s.render(w, http.StatusOK, "profile", view{
		Title: "Your profile", Nav: "profile", User: p.Name, Offline: offline(src),
		Data: s.profileForm(parsed, notice),
	})
}

func (s *Server) profilePage(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	s.render(w, http.StatusOK, "profile", view{Title: "Your profile", Nav: "profile", User: p.Name, Data: s.profileForm(p, "")})
}

func (s *Server) saveProfile(w http.ResponseWriter, r *http.Request, uid int64, p learn.Profile) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Couldn't read the form.", http.StatusBadRequest)
		return
	}
	next := learn.Profile{
		UserID:      uid,
		Name:        p.Name,
		Years:       intIn(r.FormValue("years"), 0, 50, 0),
		PacePerWeek: intIn(r.FormValue("pace"), 1, 14, 5),
		Goal:        learn.Goal{Kind: goalKind(r.FormValue("goal_kind")), Text: strings.TrimSpace(r.FormValue("goal_text"))},
	}
	names, levels := r.Form["skill"], r.Form["level"]
	seen := make(map[string]bool)
	for i, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		level := learn.LevelBasics
		if i < len(levels) {
			level = learn.Level(intIn(levels[i], 0, 3, 1))
		}
		us := learn.UserSkill{Name: name, Level: level}
		if sk, ok := s.graph.Find(name); ok {
			us.SkillID, us.Name = sk.ID, sk.Name
		}
		key := strings.ToLower(us.Name)
		if seen[key] {
			continue
		}
		seen[key] = true
		next.Skills = append(next.Skills, us)
	}
	if next.Goal.Text == "" {
		s.render(w, http.StatusBadRequest, "profile", view{
			Title: "Your profile", Nav: "profile", User: p.Name,
			Data: s.profileForm(next, "Add a goal so I know where you're heading."),
		})
		return
	}
	if _, err := s.svc.SaveProfile(r.Context(), next); err != nil {
		s.fail(w, err)
		return
	}
	redirect(w, r, "/gap")
}

type skillRow struct {
	Name  string
	Level learn.Level
}

type profileForm struct {
	Profile learn.Profile
	Notice  string
	Rows    []skillRow
	Skills  []graph.Skill // for the name suggestions
	Levels  []learn.Level
	Kinds   []learn.GoalKind
}

func (s *Server) profileForm(p learn.Profile, notice string) profileForm {
	f := profileForm{
		Profile: p, Notice: notice, Skills: s.graph.All(),
		Levels: []learn.Level{learn.LevelNone, learn.LevelBasics, learn.LevelWorking, learn.LevelStrong},
		Kinds:  []learn.GoalKind{learn.GoalRole, learn.GoalProject, learn.GoalStack},
	}
	for _, us := range p.Skills {
		f.Rows = append(f.Rows, skillRow{Name: us.Name, Level: us.Level})
	}
	for range 3 {
		f.Rows = append(f.Rows, skillRow{Level: learn.LevelWorking})
	}
	if f.Profile.PacePerWeek == 0 {
		f.Profile.PacePerWeek = 5
	}
	return f
}

func intIn(v string, lo, hi, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return max(lo, min(hi, n))
}

func goalKind(v string) learn.GoalKind {
	switch k := learn.GoalKind(v); k {
	case learn.GoalRole, learn.GoalProject, learn.GoalStack:
		return k
	}
	return learn.GoalRole
}
