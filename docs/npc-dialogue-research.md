# NPC dialogue research

The [implementation plan](npc-dialogue-plan.md#what-players-can-ask) records the current direction for scripted questions. The exact-topic variant below was an earlier proposal.

**Proposal for playtesting.** Let players phrase a question in their own words. Match it to an authored topic, then let the clerk answer from what they plausibly know about this playthrough. Both steps run in Go. An optional offline LLM can help maintain the phrase list and draft revisions between playtests.

## What existing systems show

These are observations from primary documentation and source code. They establish how the techniques work. Their effect on Hotel Bellweather players is a playtest question.

| System | Technique | What to borrow |
| --- | --- | --- |
| RiveScript | Authored patterns can match alternatives and wildcards and pick among authored replies. | Map a few word sequences to each topic. Favor specific phrases over broad wildcard rules. [Example script](https://github.com/aichaos/rivescript-js/blob/master/eg/brain/eliza.rive) |
| Rasa | Its fallback classifier can abstain when the highest intent score is low or the top candidates are close. | Make both no match and ambiguity explicit outcomes. Use deterministic rules for the clerk's small vocabulary. [Fallback classifier](https://github.com/RasaHQ/rasa/blob/3.6.x/rasa/nlu/classifiers/fallback_classifier.py#L99) |
| Valve Source SDK | The response system scores applicable rules against current criteria and selects a response from the winning rule. | Resolve what the player meant first, then use world facts to choose what the NPC says. A default and one conditional reply are enough for the initial example. [Response selection](https://github.com/ValveSoftware/source-sdk-2013/blob/master/src/game/server/AI_ResponseSystem.cpp#L1685) |
| ink | Earlier choices can be labeled and tested in conditions so they affect later passages. | Keep a usable memory of earlier interaction if testing shows a need. A player's last resolved topic would support a few explicit follow-up phrases. [Tracking a weave](https://github.com/inkle/ink/blob/master/Documentation/WritingWithInk.md#3-tracking-a-weave) |
| Yarn Spinner | One selection strategy filters out content with failed conditions and then considers how often the remaining choices have been seen. | If repetition becomes noticeable, rotate eligible flavor lines while keeping clue facts consistent. [Content selection](https://github.com/YarnSpinnerTool/YarnSpinner/blob/main/YarnSpinner/Saliency/BestLeastRecentlyViewedSaliencyStrategy.cs#L61) |

## First experiment with the clerk

Use the current foyer clerk, brass key clue, and reception bell. The bell already sets the shared `door-revealed` flag. Give it one new topic with two replies. The clerk can hear the bell from the desk and describe that impression. The player in the hallway still has firsthand evidence of what happened. This gives two players something to compare when they meet again. [Current commands](../internal/game/commands.go#L113) · [Hotel content](../worlds/hotel/hotel.json#L9)

| Player input | Proposed result |
| --- | --- |
| `talk clerk` | Greeting with suggested topics **key**, **hotel**, and **bell**. |
| `ask clerk key` or `ask clerk where did you leave the brass key?` | The existing key clue. |
| `ask clerk what does the reception bell do?` before it rings | “It calls me to the desk. That's what it's supposed to do.” |
| The same question after any player rings it in this hotel | “It rang here. Something answered from the hallway.” |
| `ask clerk about the key and the bell` | “Did you mean the key or the bell?” Both exact commands are available. |
| `ask clerk can i get a refund?` | “I can tell you about the key, the hotel, or the bell.” Include the exact topic commands. Count this as a content question to review if it recurs. |

Keep the room check and private command-stream replies. Normalize the question to lowercase word tokens. Try an exact topic ID, then an exact authored phrase, then distinctive whole-word or multiword cues. If cues point to several topics, ask which one. If they point to none, offer the topic commands. Keep ambiguous and unknown inputs free of gameplay effects. Review broad cues carefully because a wrong answer delivered confidently can send players in the wrong direction.

Keep authoring in the existing world JSON for this experiment. Each new topic entry needs a stable ID, curated phrases, and an authored default reply. The bell topic additionally needs a reply gated by the existing flag. The Go session already owns room and flag checks. One later experiment would let a player type “what did you hear?” after asking about the bell, with context scoped to that player and clerk. The first pass can use only explicit questions.

## Offline review

After an opt-in playtest, review NPC-directed inputs that missed, were ambiguous, or triggered a quick switch to another topic. Keep only the minimum examples needed: NPC, normalized or redacted question, matched topic or fallback, relevant state, and correction if the player supplied one. Record aggregate counts separately. Review locally first and send only de-identified excerpts approved for external processing if using a hosted model. Ordinary party chat is outside this sample.

Give the model the allowed topics, authored facts, and redacted examples. Ask it to produce a review queue with the proposed topic, candidate phrase, ambiguous or negative example, and a short rationale. Let it suggest a new topic where an existing reply would answer the wrong question. If it proposes a different line, require it to identify the existing world fact that supports it. A writer approves changes. Replay a set of examples from a different session before shipping them, including mixed-topic questions and a question with no supported answer. This keeps inference cost at zero during play. Authoring, review, and any optional offline model use still take time or money.

## Playtest

Start with a small round of two-player sessions. Compare exact commands with exact commands plus typed phrases. Both variants show the same suggestions and use the same replies and clue. Give each pair one variant so they discover the clue fresh. Ask them to learn where the clerk left the key. Have one player stay in the hallway while the other rings the bell, then see whether the player at the desk asks the clerk again and whether the pair connects what each saw.

Track clue completion, attempts to reach the intended topic, confidently wrong replies, and recovery after a clarification. Ask players what they thought the clerk had noticed. Check that the bell reply changes only in the hotel where it rang and reaches only the asker. A small round can reveal wording and recovery problems. It cannot establish a population-level preference. [Existing experiment brief](mud-game-spec.md#npc-dialogue-experiments)
