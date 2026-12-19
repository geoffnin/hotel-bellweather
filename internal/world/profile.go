package world

import (
	"fmt"
	"strings"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// A profile is the author's notes on a character: who they are, how they
// talk, and a tone matrix of sample lines. The engine never reads it; the
// loader only checks that the matrix is well formed, so the editor can
// trust it.

// MaxToneAxes caps a profile's tone dimensions. Five steps on each of four
// axes is already 625 points per topic.
const MaxToneAxes = 4

// ToneSteps is how far a sample can sit from neutral on an axis: -2 to 2.
const ToneSteps = 2

// MaxMoods caps a profile's mood dials. Mood doesn't multiply the matrix,
// so there can be more of them than line axes.
const MaxMoods = 8

func checkProfile(p *worldpb.Profile, exists func(string) bool) error {
	if len(p.GetAxes()) > MaxToneAxes {
		return fmt.Errorf("has %d tone axes; at most %d", len(p.GetAxes()), MaxToneAxes)
	}
	seen := map[string]bool{}
	for _, a := range p.GetAxes() {
		if !identifier.MatchString(a.GetId()) {
			return fmt.Errorf("has a tone axis with invalid id %q", a.GetId())
		}
		if seen[a.GetId()] {
			return fmt.Errorf("has two tone axes called %s", a.GetId())
		}
		seen[a.GetId()] = true
		if strings.TrimSpace(a.GetLow()) == "" || strings.TrimSpace(a.GetHigh()) == "" {
			return fmt.Errorf("tone axis %s needs words for both ends", a.GetId())
		}
		if a.GetRest() < -ToneSteps || a.GetRest() > ToneSteps {
			return fmt.Errorf("tone axis %s rests at step %d; steps run from %d to %d", a.GetId(), a.GetRest(), -ToneSteps, ToneSteps)
		}
	}
	if err := checkMood(p, seen); err != nil {
		return err
	}
	points := map[string]bool{}
	for i, s := range p.GetSamples() {
		where := fmt.Sprintf("sample %d", i+1)
		if len(p.GetAxes()) == 0 {
			return fmt.Errorf("has samples but no tone axes")
		}
		if len(s.GetAt()) != len(p.GetAxes()) {
			return fmt.Errorf("%s has %d steps; the profile has %d tone axes", where, len(s.GetAt()), len(p.GetAxes()))
		}
		for _, step := range s.GetAt() {
			if step < -ToneSteps || step > ToneSteps {
				return fmt.Errorf("%s has step %d; steps run from %d to %d", where, step, -ToneSteps, ToneSteps)
			}
		}
		if _, known := worldpb.LineOn_name[int32(s.GetOn())]; !known {
			return fmt.Errorf("%s has line kind %d; use a defined kind", where, s.GetOn())
		}
		if s.GetOn() != worldpb.LineOn_LINE_ON_UNSPECIFIED && s.GetTopic() != "" {
			return fmt.Errorf("%s is a greeting or fallback, which has no topic", where)
		}
		if s.GetOn() == worldpb.LineOn_LINE_ON_UNSPECIFIED && !exists(s.GetTopic()) {
			return fmt.Errorf("%s is about %q, which isn't an entity", where, s.GetTopic())
		}
		if s.GetVariants() < 0 || s.GetVariants() > 10 {
			return fmt.Errorf("%s asks for %d variants; 0 to 10", where, s.GetVariants())
		}
		key := fmt.Sprint(s.GetOn(), s.GetTopic(), s.GetAt())
		if points[key] {
			return fmt.Errorf("%s is a second sample at the same point; a point holds one", where)
		}
		points[key] = true
	}
	if t := p.GetTopicThreshold(); !(t >= 0 && t <= 1) {
		return fmt.Errorf("has topic_threshold %g; it runs from 0 to 1", t)
	}
	asked := map[string]bool{}
	for _, a := range p.GetAsks() {
		if !exists(a.GetTopic()) {
			return fmt.Errorf("has asks about %q, which isn't an entity", a.GetTopic())
		}
		if asked[a.GetTopic()] {
			return fmt.Errorf("has two lists of asks about %s", a.GetTopic())
		}
		asked[a.GetTopic()] = true
		for _, t := range a.GetSays() {
			if strings.TrimSpace(t.GetValue()) == "" {
				return fmt.Errorf("has an empty ask about %s", a.GetTopic())
			}
		}
		for _, t := range a.GetNot() {
			if strings.TrimSpace(t.GetValue()) == "" {
				return fmt.Errorf("has an empty counter-example for %s", a.GetTopic())
			}
		}
	}
	for _, t := range p.GetOffTopic() {
		if strings.TrimSpace(t.GetValue()) == "" {
			return fmt.Errorf("has an empty off-topic line")
		}
	}
	if m := p.GetTopicMargin(); !(m >= 0 && m <= 0.5) {
		return fmt.Errorf("has topic_margin %g; it runs from 0 to 0.5", m)
	}
	return nil
}

// checkMood checks a profile's mood dials and the influences that turn
// them into line tone. axes holds the line axis ids.
func checkMood(p *worldpb.Profile, axes map[string]bool) error {
	if len(p.GetMoods()) > MaxMoods {
		return fmt.Errorf("has %d mood dials; at most %d", len(p.GetMoods()), MaxMoods)
	}
	moods := map[string]bool{}
	for _, m := range p.GetMoods() {
		if !identifier.MatchString(m.GetId()) {
			return fmt.Errorf("has a mood dial with invalid id %q", m.GetId())
		}
		if moods[m.GetId()] {
			return fmt.Errorf("has two mood dials called %s", m.GetId())
		}
		moods[m.GetId()] = true
		if strings.TrimSpace(m.GetLow()) == "" || strings.TrimSpace(m.GetHigh()) == "" {
			return fmt.Errorf("mood dial %s needs words for both ends", m.GetId())
		}
		if m.GetRest() < -ToneSteps || m.GetRest() > ToneSteps {
			return fmt.Errorf("mood dial %s rests at step %d; steps run from %d to %d", m.GetId(), m.GetRest(), -ToneSteps, ToneSteps)
		}
	}
	pairs := map[string]bool{}
	for _, in := range p.GetInfluences() {
		if !axes[in.GetAxis()] {
			return fmt.Errorf("has an influence on %q, which isn't a tone axis", in.GetAxis())
		}
		source := ""
		switch {
		case in.GetMood() != "" && in.GetPlayer() != "":
			return fmt.Errorf("an influence on %s has two sources; give a mood or a player axis", in.GetAxis())
		case in.GetMood() != "":
			if !moods[in.GetMood()] {
				return fmt.Errorf("an influence on %s comes from %q, which isn't a mood dial", in.GetAxis(), in.GetMood())
			}
			source = "mood " + in.GetMood()
		case in.GetPlayer() != "":
			if !axes[in.GetPlayer()] {
				return fmt.Errorf("an influence on %s reads the player on %q, which isn't a tone axis", in.GetAxis(), in.GetPlayer())
			}
			source = "player " + in.GetPlayer()
		default:
			return fmt.Errorf("an influence on %s has no source; give a mood or a player axis", in.GetAxis())
		}
		if in.GetWeight() < -ToneSteps || in.GetWeight() > ToneSteps {
			return fmt.Errorf("an influence on %s has weight %d; -2 to 2", in.GetAxis(), in.GetWeight())
		}
		key := in.GetAxis() + "<" + source
		if pairs[key] {
			return fmt.Errorf("%s is pushed twice by %s", in.GetAxis(), source)
		}
		pairs[key] = true
	}
	return nil
}
