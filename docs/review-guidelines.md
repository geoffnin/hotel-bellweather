# Review guidelines for game prose

This is the standard for any text a player reads: room and thing descriptions, summaries, details and additions, action results and observations, world-stream effects, dock arrival and departure lines, intro and waiting lines, and NPC dialogue. Follow it when you write world text, and check against it when you review a change to `worlds/`.

The rules come from MUD builder guides, interactive fiction craft writing and forum discussion. The research is in [Writing rules for our game text](https://claude.ai/artifact/FcCyHgPc6MEf2L8RZAa3XG).

## Rules

1. **Prose never names commands or syntax.** Don't write `USE PHONE`, "Try LOOK DESK" or "Use the pardon to free the prisoner". Location hints such as "east of the hallway" are fine. A character can tell someone what to do in natural words ("for the picture show, knock twice"), but never in game syntax. Signs and notes in capitals are fine when they say what the place says, not what to type.
2. **Never tell players what they do, feel, think or decide.** A result line can report the action the player chose ("You press B."). It must not add a reaction, or a verdict from the designer like "Nothing you need."
3. **Text that everyone in a room reads speaks to everyone.** Room text, additions, effects and dock lines reach every player present, so nothing in them "slips you" a note. "You" for the whole party is fine ("Grooms wait to take your horses"). The actor's line is second person. The observer's line is third person and starts with a lowercase verb, because the engine puts the actor's name in front ("presses B.").
4. **Room prose leaves out things that can be carried and people who can be talked to.** The engine lists them, and they can leave. Fixed scenery and passing crowds are fine.
5. **Anything named can be looked at,** as a detail, a thing or an exit. A row of similar things can share one detail.
6. **A room description gets across one to three essentials,** in about 20 to 60 words. A summary is one line of up to 15 words. Extra depth goes in details.
7. **Use the present tense and complete sentences.** A thing's description may open with a noun phrase, as MUD and IF descriptions traditionally do ("A worn ivory toggle under a little moon."), but a room's description and everything after that opening are full sentences. Don't hedge with "seems to", "appears to" or "looks like". Prefer specific nouns: "the cry of a distant hawk", not "the sounds of birds". Exclamation marks go only inside dialogue.
8. **Text has to hold up on every visit, from every direction, in every state.** "Back", "again" and "still" assume where the player came from or what they did. Anything that changes goes in an addition with conditions.
9. **Exits are woven into the prose where they're interesting, and the engine always lists them.** A compass direction named in the prose must be a real exit. Stairs are walked in compass directions, and lead back the opposite way.
10. **Things that change state say their state when looked at:** switches, lids, doors, lamps. An action with `undo` or `state` needs an addition with a condition on that state.
11. **NPCs stay in character.** They hint at topics by mentioning them ("I can tell you about the key, the bell, or the hotel") and never quote the question to type. Directions come in speech, not interface notation like "(north, then north again)". Vary or summarise repeated answers, and never scold a player for asking twice.
12. **Each thing has one name, used everywhere.** Words in prose and dialogue should resolve to the thing's name or one of its aliases.

These rules don't apply to the engine's own interface text, such as `help`, the exits line or error messages, where naming commands is the point.

## Review checklist

When a change touches world text, check each new or changed line:

- [ ] No command words or game syntax (rule 1).
- [ ] No feelings, thoughts or verdicts put on the player (rule 2).
- [ ] Shared text has no singular "you", and observations start with a lowercase verb (rule 3).
- [ ] Room prose names no portable things or NPCs (rule 4).
- [ ] Every noun the player might try to look at has a detail, thing or exit (rule 5).
- [ ] Room text is 60 words or fewer, and summaries are 15 or fewer (rule 6).
- [ ] Present tense, full sentences (a thing may open with a noun phrase), no hedging, no "!" outside quotation marks (rule 7).
- [ ] Nothing assumes the direction of arrival or an earlier action (rule 8).
- [ ] Directions in the prose match real exits (rule 9).
- [ ] New toggles and state actions have additions that show their state (rule 10).
- [ ] Dialogue stays in character and hints at topics without quoting questions (rule 11).
- [ ] Names match across prose, dialogue and aliases (rule 12).

When you change a puzzle's text, playtest it afterwards. Removing a spelled-out command can make a step hard to find, so make sure the things in the world still carry the clue.
