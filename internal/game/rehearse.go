package game

import (
	"fmt"
	"maps"
	"slices"

	"hotel-bellweather/internal/protocol"
)

// A Rehearsal is the setup for trying one NPC's dialogue without playing up
// to them: a started one-player game with the player standing beside the
// NPC, and whatever flags, things, rapport and topics the author wants
// already true. The world editor's dialogue chat uses it.
type Rehearsal struct {
	// NPC is the speaker's world id.
	NPC string
	// Flags are set before the first line.
	Flags []string
	// Carrying are portable things' world ids, put in the player's hands.
	Carrying []string
	// Rapport is the party's standing with the NPC.
	Rapport int
	// Topics are topics the party has already heard of.
	Topics []string
}

// RehearsalPlayer is the client id of the player in a rehearsal.
const RehearsalPlayer = "author"

// Rehearse starts a game set up as r describes. The opening is skipped, so
// the next command the player types is the first thing the NPC hears.
func (d *Definitions) Rehearse(r Rehearsal) (*State, error) {
	npc := entity(r.NPC)
	if _, ok := d.speech[npc]; !ok {
		return nil, protocol.Fail("NOT_AN_NPC", fmt.Sprintf("%q has no Speech component.", r.NPC))
	}
	s, err := d.New("REHEARSAL", RehearsalPlayer, "You", 0)
	if err != nil {
		return nil, err
	}
	if _, err := s.Apply(RehearsalPlayer, "start", 0, nil); err != nil {
		return nil, err
	}
	// Play the whole opening, however slow its pace, so it can't move the
	// party after the setup is in place.
	now := int64(10 * 60_000)
	for s.openingNext >= 0 {
		now = max(now, s.openingAt)
		s.Advance(now)
	}
	s.Advance(now)
	me := playerID(RehearsalPlayer)
	// Stand beside the NPC. One who starts offstage is brought to the
	// player instead.
	if room := s.roomOf(npc); room != "" {
		if err := s.move(me, room); err != nil {
			return nil, err
		}
		// One held in a container comes out, so the player can reach them.
		if s.parent(npc) != room {
			if err := s.move(npc, room); err != nil {
				return nil, err
			}
		}
	} else if err := s.move(npc, s.roomOf(me)); err != nil {
		return nil, err
	}
	for _, f := range r.Flags {
		s.Flags[f] = true
	}
	for _, id := range r.Carrying {
		thing := d.authored[id]
		if !d.portable[thing] {
			return nil, protocol.Fail("NOT_PORTABLE", fmt.Sprintf("%q can't be carried.", id))
		}
		if err := s.move(thing, me); err != nil {
			return nil, err
		}
	}
	s.rapport[npc] = r.Rapport
	for _, id := range r.Topics {
		s.topics[entity(id)] = true
	}
	return s, nil
}

// Rapport is the party's standing with an NPC, by world id.
func (s *State) Rapport(npc string) int { return s.rapport[entity(npc)] }

// KnownTopics are the world ids of the topics the party has heard of.
func (s *State) KnownTopics() []string {
	var ids []string
	for e := range s.topics {
		ids = append(ids, e.clientID())
	}
	slices.Sort(ids)
	return ids
}

// SetFlags lists the flags that are set, in order.
func (s *State) SetFlags() []string {
	var flags []string
	for f, on := range s.Flags {
		if on {
			flags = append(flags, f)
		}
	}
	slices.Sort(flags)
	return flags
}

// Carried lists the world ids of what a player holds, in order.
func (s *State) Carried(id string) []string {
	me := playerID(id)
	var ids []string
	for _, e := range slices.Sorted(maps.Keys(s.locations)) {
		if s.locations[e].parent == me {
			ids = append(ids, e.clientID())
		}
	}
	return ids
}
