package editor

import (
	"errors"
	"net/http"

	"hotel-bellweather/internal/dialogue"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
)

// A talk is the Dialogue workspace's chat: the author sets up what is true
// (flags, things carried, rapport, topics already heard), then types what a
// player would type beside the NPC. Each request replays the whole chat on
// a fresh game of the working copy, unsaved edits included, so a change to
// a line shows on the next message and the same chat always answers the
// same way.
type talkRequest struct {
	NPC      string   `json:"npc"`
	Flags    []string `json:"flags"`
	Carrying []string `json:"carrying"`
	Rapport  int      `json:"rapport"`
	Topics   []string `json:"topics"`
	// Typed is every command of the chat so far, in order.
	Typed []string `json:"typed"`
}

type talkTurn struct {
	Typed string `json:"typed"`
	// Said is what the game sent the player for the command.
	Said []talkEvent `json:"said"`
	// Error is why the game refused the command.
	Error *protocol.Error `json:"error,omitempty"`
	// Heard is how a question-style NPC matched what was said.
	Heard *talkHeard `json:"heard,omitempty"`
}

type talkEvent struct {
	Stream string         `json:"stream"`
	Kind   string         `json:"kind"`
	Text   string         `json:"text"`
	Runs   []protocol.Run `json:"runs,omitempty"`
	Data   any            `json:"data,omitempty"`
}

type talkHeard struct {
	Outcome    string          `json:"outcome"`
	Question   string          `json:"question,omitempty"`
	Choices    []string        `json:"choices,omitempty"`
	Candidates []talkCandidate `json:"candidates,omitempty"`
}

type talkCandidate struct {
	Question string  `json:"question"`
	Score    float32 `json:"score"`
}

type talkState struct {
	Rapport  int      `json:"rapport"`
	Topics   []string `json:"topics"`
	Flags    []string `json:"flags"`
	Carrying []string `json:"carrying"`
}

type talkResponse struct {
	Turns []talkTurn `json:"turns"`
	State talkState  `json:"state"`
}

// maxTalk caps the commands replayed for one chat.
const maxTalk = 200

var outcomes = map[dialogue.Outcome]string{dialogue.NotUnderstood: "not understood", dialogue.Answer: "answer", dialogue.Clarify: "clarify"}

// Chat replays a dialogue chat from its setup and reports what was said.
func (w *Workspace) Chat(req talkRequest) (talkResponse, error) {
	if len(req.Typed) > maxTalk {
		return talkResponse{}, errors.New("this chat is too long to replay; clear it and start again")
	}
	pw, _, err := w.Playable()
	if err != nil {
		return talkResponse{}, err
	}
	return chatOn(pw, req)
}

// chatOn replays a chat on a loaded world.
func chatOn(pw *world.World, req talkRequest) (talkResponse, error) {
	s, err := game.Compile(pw).Rehearse(game.Rehearsal{NPC: req.NPC, Flags: req.Flags, Carrying: req.Carrying, Rapport: req.Rapport, Topics: req.Topics})
	if err != nil {
		return talkResponse{}, err
	}
	me := game.RehearsalPlayer
	res := talkResponse{Turns: []talkTurn{}}
	for _, typed := range req.Typed {
		turn := talkTurn{Typed: typed, Said: []talkEvent{}}
		hook := func(_, _ string, t world.Turn) {
			h := &talkHeard{Outcome: outcomes[t.Outcome], Question: t.Question, Choices: t.Choices}
			for _, c := range t.Candidates {
				h.Candidates = append(h.Candidates, talkCandidate{c.Question, c.Score})
			}
			turn.Heard = h
		}
		// A refused command changes nothing, as in a real game.
		next := s.Clone()
		out, err := next.Apply(me, typed, 0, hook)
		var refused *protocol.Error
		switch {
		case errors.As(err, &refused):
			turn.Error = refused
		case err != nil:
			turn.Error = &protocol.Error{Code: "ERROR", Message: err.Error()}
		default:
			s = next
		}
		for _, d := range out {
			m := d.Message
			if m.Type != "event" || m.Pane != nil {
				continue
			}
			for _, r := range d.Recipients {
				if r == me {
					turn.Said = append(turn.Said, talkEvent{m.Stream, m.Kind, m.Text, m.Runs, m.Data})
					break
				}
			}
		}
		res.Turns = append(res.Turns, turn)
	}
	res.State = talkState{Rapport: s.Rapport(req.NPC), Topics: nonNil(s.KnownTopics()), Flags: nonNil(s.SetFlags()), Carrying: nonNil(s.Carried(me))}
	return res, nil
}

func talkRoutes(mux *http.ServeMux, w *Workspace) {
	mux.HandleFunc("POST /api/talk", func(rw http.ResponseWriter, r *http.Request) {
		var req talkRequest
		if !decode(rw, r, &req) {
			return
		}
		res, err := w.Chat(req)
		if err != nil {
			fail(rw, http.StatusUnprocessableEntity, err)
			return
		}
		writeJSON(rw, http.StatusOK, res)
	})
}
