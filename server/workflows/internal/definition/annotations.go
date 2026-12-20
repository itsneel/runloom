package definition

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func validateAnnotations(l *model.CanvasLayout) error {
	if len(l.Notes) > 100 || len(l.Sections) > 50 {
		return fmt.Errorf("a canvas supports up to 100 notes and 50 sections")
	}
	ids := map[string]bool{}
	valid := func(id, title, color string) bool {
		if ids[id] || !idPattern.MatchString(id) || strings.TrimSpace(title) == "" ||
			utf8.RuneCountInString(title) > 100 {
			return false
		}
		ids[id] = true
		switch color {
		case "amber", "violet", "mint", "blue", "rose", "slate":
			return true
		}
		return false
	}
	node := func(id string) bool {
		return id == "@trigger" || idPattern.MatchString(strings.TrimPrefix(id, "@handler:"))
	}
	for _, n := range l.Notes {
		if !valid(n.ID, n.Title, n.Color) || utf8.RuneCountInString(n.Body) > 4000 ||
			n.Position == nil ||
			!(math.Abs(n.Position.X) <= 100000 && math.Abs(n.Position.Y) <= 100000) ||
			n.Width < 180 ||
			n.Width > 720 ||
			n.Height < 96 ||
			n.Height > 640 ||
			n.Pin != "" && !node(n.Pin) {
			return fmt.Errorf(
				"invalid layout note: check unique ID, title, color, size, position and pin",
			)
		}
	}
	grouped := map[string]bool{}
	for _, s := range l.Sections {
		if !valid(s.ID, s.Title, s.Color) || len(s.Members) == 0 || len(s.Members) > 521 {
			return fmt.Errorf(
				"invalid layout section: check unique ID, title, color and membership",
			)
		}
		for _, id := range s.Members {
			if !node(id) || grouped[id] {
				return fmt.Errorf("layout member %q must be a node ID in only one section", id)
			}
			grouped[id] = true
		}
	}
	return nil
}

// A node removal by Studio, MCP or Lumi should not destroy its notes or
// leave a hidden section that captures a future node with the same ID.
func reconcileAnnotations(d *model.Definition) {
	l := d.Layout
	if l == nil || len(l.Notes)+len(l.Sections) == 0 {
		return
	}
	keys := map[string]bool{"@trigger": true}
	var walk func([]model.Step)
	walk = func(steps []model.Step) {
		for _, s := range steps {
			keys[s.ID] = true
			walk(s.Then)
			walk(s.Else)
			for _, b := range s.Branches {
				walk(b.Steps)
			}
		}
	}
	walk(d.Steps)
	for _, h := range d.SignalHandlers {
		keys["@handler:"+h.ID] = true
		walk(h.Steps)
	}
	clean := *l
	clean.Notes = nil
	clean.Sections = nil
	for _, n := range l.Notes {
		if n.Pin != "" && !keys[n.Pin] {
			p := l.Positions[n.Pin]
			n.Position = &model.CanvasPoint{
				X: max(-100000, min(100000, p.X+n.Position.X)),
				Y: max(-100000, min(100000, p.Y+n.Position.Y)),
			}
			n.Pin = ""
		}
		clean.Notes = append(clean.Notes, n)
	}
	for _, s := range l.Sections {
		var members []string
		for _, id := range s.Members {
			if keys[id] {
				members = append(members, id)
			}
		}
		if len(members) > 0 {
			s.Members = members
			clean.Sections = append(clean.Sections, s)
		}
	}
	d.Layout = &clean
}
