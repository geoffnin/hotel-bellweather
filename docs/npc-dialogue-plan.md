# RiveScript NPC dialogue implementation plan

**Scope.** Add typed NPC questions to the existing `ask` command. RiveScript recognizes phrasing and returns a topic ID. Go selects an authored reply using the current playthrough. The world archive retains the dialogue files for saved games. Playtest data collection is deferred.

## World files

Keep one directory per scripted NPC under its world. The existing area file still places the NPC in a room and identifies their dialogue directory. A second NPC can use the same topic IDs without sharing a matcher, a greeting, or a reply.

```text
worlds/hotel/
  world.json
  hotel.json
  shared/car.json
  dialogue/
    clerk/
      input.rive
      replies.json
    porter/              # Example of a later NPC
      input.rive
      replies.json
```

In `hotel.json`, the clerk entry becomes:

```json
"clerk": {
  "name": "The clerk",
  "room": "foyer",
  "dialogue": "dialogue/clerk"
}
```

Resolve `dialogue` relative to the directory passed to `-world`. Load only the two named files from each referenced directory. Existing inline `greeting` and `topics` entries remain valid for simple NPCs and existing worlds. For a given NPC, use either the inline fields or the dialogue directory. Start with separate directories even for NPCs with similar roles. If common phrases become burdensome to maintain, introduce explicit reuse after real examples make its scope clear.

`input.rive` maps natural phrases to IDs local to that NPC. Scripted NPCs take their input rules from this file.

```text
! version = 2.0

+ (where did you leave the brass key|where is the staff key)
- topic:key

+ (what does the bell do|what does the reception bell do)
- topic:bell

+ (about the key and the bell|the key and the bell)
- clarify:key,bell

+ *
- unmatched
```

`replies.json` holds the greeting, fallback, and topics. Each topic has an authored default and can have one override gated by an existing world flag. The clerk's `key` topic retains the current lounge clue. The `bell` topic demonstrates the override:

```json
"bell": {
  "reply": "It calls me to the desk. That's what it's supposed to do.",
  "variant": {
    "whenFlag": "door-revealed",
    "reply": "It rang here. Something answered from the hallway."
  }
}
```

Keep phrasing and narrative text separate so a writer can tune either without changing the other. An offline review can propose a change to one NPC's `input.rive` alongside a regression case. Changes to facts and flag conditions are visible in `replies.json`.

## What players can ask

Use the NPC's role and the scene to set expectations. The clerk standing at reception is a plausible person to ask for directions. Their greeting brings up the brass key so the player has a reason to ask where it is. The bell is already visible and its effect gives the party a reason to ask about it again. The fallback gives example questions if a player gets stuck.

For each topic, write down the question it answers and how a player might come to ask it. Group phrasings that request the same fact. “Have you seen the brass key?” can share the location reply. “What does the key open?” calls for its own authored answer if the clerk plausibly knows. Keep a few nearby misses in the playtest cases so broad triggers don't turn one question into the other.

If the greeting and fallback leave players guessing, a later interface can suggest one or two full questions based on the current scene. Test whether players can discover a useful question before they need that help.

## Load and run

1. **Load the world.** Extend `internal/world` to read dialogue bundles with the same root containment checks as area files, including symlinks. Use a bounded read for both files. Validate the JSON, compile the script with a pinned version of [RiveScript Go](https://github.com/aichaos/rivescript-go), and check that every reply and clarification names a topic in the same bundle. Check flag references against the loaded world. Startup errors identify the NPC and file, with a line number for script errors where available. Include the referenced file contents in a deterministic world revision for identifying which scripts produced a playtest record.
2. **Keep a small RiveScript subset.** Accept comments, version declarations, triggers with alternatives, optionals and wildcards, literal routing results, and redirects to locally defined triggers. Validate redirects and reject cycles. Reject macros, interpolation, user variables, and previous-reply rules for this first version. RiveScript is for input routing. Go owns permissions, reply selection, and world state.
3. **Run the existing commands.** Keep `talk <npc>` and the same-room check. For `ask <npc> <question>`, pass the question to that NPC's script. RiveScript picks the first winning trigger, so ambiguous phrases that the author anticipates get explicit clarification rules. A miss on a scripted NPC returns its authored fallback with example questions. Inline NPCs use exact topic IDs. Continue delivering replies privately through the command stream.
4. **Isolate each playthrough.** Load one matcher per scripted NPC. Serialize calls to its interpreter and clear input history after each match. The matcher shares phrase rules across parties and receives only the question. Go picks the bell reply using the current party's `door-revealed` flag.

## Deferred playtest feedback

For a later release, consider an optional local sample writer for consented playtest runs. When enabled, a bounded background queue would write one JSON object per line to a private directory outside the checkout. Keep an opaque playtest ID, world/script revision, NPC ID, a length-limited question excerpt, match outcome, reply ID, and only the flags relevant to that reply. Prioritize misses, clarifications, and quick rephrases after a match.

Start with a cap of 25 excerpts per party, a 10 MiB directory budget across runs, and 14-day expiry. If the writer falls behind, drop samples and count drops while dialogue continues. Cloud logs can carry writer health and drop counts. Use a local export for manual redaction and review before giving selected excerpts to a model. Keep reviewed phrase tests in the repository and let the raw sample files expire.

## Implementation order and checks

1. Add the bundle format, loader validation, and RiveScript adapter. Verify a malformed script, an unknown topic, an unknown flag, and a path escaping the world root all fail at startup.
2. Wire the adapter into the command path and migrate the hotel clerk. Confirm that different questions yield the same clue and that a bare `key` gets the fallback. Check clarification and the bell reply before and after another player rings it.
3. Add a second scripted NPC in the test world with an overlapping topic ID and a different answer. Exercise both NPCs over WebSocket, including room checks and reply privacy. Run two parties in parallel and verify a bell event cannot affect the other party. Run the Go suite and race checks for the dialogue path.
4. Document how to add an NPC and package its dialogue directory with the world.

Related reading: [world authoring](authoring-worlds.md), [current command handling](../internal/game/commands.go#L113), and [dialogue research](npc-dialogue-research.md).
