class_name DefaultStyle
extends RefCounted
## The built-in style sheet both sides agree on. It covers every core kind,
## and the game reads fully with nothing else.

const BACKGROUND := Color("#100e0b")
const FOREGROUND := Color("#d6ccb4")
const ACCENT := Color("#f0c95e")
const FRAME := Color("#5d5546")

const RULES := {
	"base": {"font": "mono", "size": 1.0, "color": "#d6ccb4"},
	"room": {"color": "#e6dcc4"},
	"room.title": {"color": "#f3d48b", "bold": true},
	"exit": {"color": "#9cc4e4"},
	"scenery": {"color": "#a39a86", "italic": true},
	"observe": {"color": "#c9bfa6"},
	"speech": {"color": "#8fd0c0"},
	"speech.words": {"color": "#c3f0e4"},
	"chime": {"color": "#e0b85a"},
	"chime.near": {"color": "#ffd76a", "bold": true, "effect": "pulse", "intensity": 0.5},
	"chime.distant": {"color": "#8a7f68", "italic": true, "dim": true, "effect": "faint", "intensity": 0.6},
	"event": {"color": "#e8a0a0", "bold": true, "effect": "tremble", "intensity": 0.4},
	"result": {"color": "#d6ccb4"},
	"help": {"color": "#a8b48a"},
	"error": {"color": "#e98a78"},
	"npc": {"color": "#d7a6c8"},
	"echo": {"color": "#9a907c"},
	"echo.pending": {"dim": true},
	"system": {"color": "#8a8170", "italic": true},
	"prompt": {"color": "#f0c95e", "bold": true},
	"verb": {"color": "#f0c95e", "bold": true},
	"verb.social": {"color": "#8fd0c0", "bold": true},
	"name.player": {"color": "#9cc4e4", "bold": true},
	"name.npc": {"color": "#d7a6c8", "bold": true},
	"topic": {"color": "#f0c95e", "underline": true},
	"item": {"color": "#e3b27a"},
	"item.usable": {"color": "#a9d6f2"},
	"panel.heading": {"color": "#f0c95e", "bold": true},
	"system.plain": {"color": "#857c68"},
	"gutter.room": {"color": "#f3d48b73"},
	"gutter.speech": {"color": "#8fd0c073"},
	"gutter.event": {"color": "#e8a0a073"},
	"gutter.chime": {"color": "#e0b85a73"},
}

## Player speech is styled speaker.<seat> (and speaker.<seat>.name for the
## speaker's name), the seat counting from 1 in the order players joined.
## Each seat gets a voice of its own from this list, which repeats past its
## end. None of them is the plain narration colour, so speech stands out
## from what happens around it.
const VOICES := [
	"#7fd6c2", # teal
	"#c4a8f7", # lavender
	"#a6d96a", # leaf
	"#f59a76", # coral
	"#72b8f2", # sky
	"#e8d468", # straw
	"#e38fd6", # orchid
	"#9fe3e8", # ice
]


## The default rule for a speaker style, or {} for any other name.
static func voice(name: String) -> Dictionary:
	var parts := name.split(".")
	if parts.size() < 2 or parts.size() > 3 or parts[0] != "speaker" or not parts[1].is_valid_int():
		return {}
	if parts.size() == 3 and parts[2] != "name":
		return {}
	var seat := int(parts[1])
	var color: String = VOICES[posmod(seat - 1, VOICES.size())] if seat > 0 else RULES.speech.color
	# A name is only bold: it takes the colour of its line, the seat's,
	# which a sheet may have changed.
	return {"bold": true} if parts.size() == 3 else {"color": color}
