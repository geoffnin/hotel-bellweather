# Roadside hotel MUD — first playable release

**Status:** Sandbox scope approved. The decisions at the end of this document still need answers. The title is a working description.

## Goal and scope

Demonstrate the feel of a multiplayer text adventure in one explorable hotel. Players meet in a car, travel together to the hotel, explore, interact with items and NPCs, observe a shared clock, and trigger one unusual event. The build should make it possible to evaluate whether typing commands, reading two streams, and noticing what other players perceive makes an interesting shared experience.

The sandbox is a free exploration build. Its clock supplies atmosphere. Authored scenarios, random selection, duties, puzzle gates, threats, victory and defeat, and a 20–40 minute playthrough target belong to the later game.

## Entry and travel

| State | Behavior |
| --- | --- |
| Main menu | A pretend terminal: log in with a temporary display name, then `ls` lists the server's worlds as programs, `run WORLD` (or `start WORLD`) starts one and `join CODE` joins a friend's game. There is no list of games to browse. |
| Start Game | Create a game, seat the host in the car, and issue an invite code the host can share. |
| Join Game | Enter an invite code to take the next seat in that game's car. |
| In the car | The host begins in the driver’s seat. Other players appear in seat order: front passenger, then the two rear seats. Four players is the maximum. “Wake up” is a candidate arrival line for passengers. Give the car a handful of incidental interactions, such as opening the glove compartment. Other players can observe those interactions. Passing scenery appears in their world streams. |
| Departure | The host issues a typed start command. Use the same basic transition on each departure: worsening precipitation, a last-exit sign advertising lodging, food and gas, winding roads, and the illuminated hotel sign. Command spelling, exact narration, weather, start minimum, and join or reconnect rules remain open. |
| Hotel | Players can move between rooms, examine and interact with objects, view a map, ask for command help, and talk to NPCs. The five-minute clock and the player-triggered event exercise the world stream. |

## Desktop client

Build a standalone desktop app with a custom-rendered, terminal-like interface. Caves of Qud is a reference for how freely a game can lay out and style a text-first interface. Develop an original interface for this game.

Keep two distinct text streams and a keyboard-driven command input. The layout should let a player watch their surroundings while issuing commands. Preserve readable scrollback. The exact pane arrangement, command grammar, map representation, target operating systems, and desktop framework remain open.

| Input or observation | Destination |
| --- | --- |
| Typed command, direct result, error, or help | Command stream. If you examine the glove compartment, the requested details appear here. |
| Room description | World stream. When movement reveals a room, the description appears here. An explicit examination still returns in the command stream. |
| Another player enters, leaves, or visibly acts | World stream for players able to perceive it. |
| Passing scenery, ambient activity, chimes, and event effects | World stream for players able to perceive them. |
| Player speech | World stream for players who can hear it. |
| NPC dialogue | Presentation is a playtest decision. See the options below. |

Test text color and size as ways to make a chime feel present or distant. The wording should carry that distinction by itself so it survives default styling and remains understandable in scrollback. A foyer line might read “The grandfather clock chimes.” A distant line might read “A faint chime carries through the walls.” The exact style and room-based presentation are part of the visual exploration.

## Hotel clock and triggerable event

- The grandfather clock chimes every five real minutes. Chimes appear in the world stream and cause no change to objectives, threats, or outcomes. The first chime’s reference point remains open. Confirm whether to count from hotel arrival, the start command, or another moment.
- The sandbox has one event caused by player action. It should visibly affect the shared hotel or what nearby players perceive. A suggested interaction is an ordinary object that makes a door appear in the hallway, with the change conveyed by the room description and an observation where appropriate. The exact trigger, effect, scope, repeatability, and reset rules need approval. Keep the event independent of the clock.

## Player speech

Players can speak to others in their room and shout to players one room away through connections that carry sound. Example commands are `say Anyone else hear that?` and `shout Meet me in the foyer!`. Render received speech in the world stream with the speaker’s name. Document the listening range in command help.

The server determines who can hear a shout from the speaker’s room and the sound rule on each directly connected exit. Sound stops after one connection. Author a hotel connection that passes shouts and one that blocks them, such as a vault or exterior boundary. Treat any intermediate effect, such as muffled or partial speech, as a playtest option. Decide whether `shout` also reaches the speaker’s room and how the client echoes the speaker’s own line.

## NPC dialogue experiments

Use the same NPC, a short conversation, and the same clue across variants. Start each variant with a command such as `talk clerk` and keep the world log live throughout.

| Candidate | What to compare |
| --- | --- |
| Authored topics inline | Show the NPC’s reply and keyboard-selectable topics in the command stream. See whether the conversation feels like part of normal MUD play. |
| Authored topics in a dedicated view | Show the same reply and topics in a focused in-client view. See whether the options are easier to scan and whether players still notice world events. |
| Typed question with visible topics | If approved for the experiment, let players type questions alongside suggested topics and match them to authored replies. See whether typing makes conversation feel freer and how often players have to rephrase. |

Propose which variants to prototype with the owner. Give players the same goal in each approved variant, such as finding where the clerk left a key. Note whether players discover how to start talking, find the clue, and notice activity in the world log during the conversation. Try a changed reply after helping the NPC if the owner wants to test responsiveness. Prompted dialogue audience and longer-term rapport remain open.

## Runtime and content

Each started game leads to a separate hotel playthrough. The server should own room membership, seating, start authority, room and object state, the clock, and the recipients of observable events. The desktop app sends intent and renders authorized state and messages.

Put the shared car and opening content in a clear location. Give the sandbox hotel a content entry point that owns its rooms, exits, NPCs, descriptions, and triggerable event. Load the hotel through that entry point so a later scenario can select a different starting state or add its own behaviors. The agent should propose a minimal source layout and data format for the sandbox. A versioned scenario language or runtime plugin architecture can wait until there is more than one content shape to support.

## Acceptance checks

1. Use two separate desktop clients with temporary display names. Host from one, then join the same car by code from the other. Verify seat order and capacity. An extra client cannot take a fifth seat.
2. Examine and interact with a car object. The direct response appears for the actor in the command stream, and the relevant observation reaches the other player’s world stream. The host can start the travel sequence through a command. Other players lack start authority.
3. Both players enter the same hotel. Each can move, view room descriptions, inspect and interact with an object, read the map, and get command help. Verify that ordinary speech stays in its room, a shout reaches an adjacent room through a sound-carrying connection, and a blocked connection and a room two steps away receive no shout. Playtest the approved NPC dialogue variants with the same clue.
4. With the hotel idle, verify successive five-minute chimes. Verify presentation from the foyer and a distant room, including readable cues with default styling. The hotel stays playable without escalation or a time limit. A controllable test clock can verify spacing without relying on long manual waits.
5. Trigger the approved event from one client and verify its effect from the actor’s view and another client’s view. Clients in an unrelated hotel playthrough receive no observations or state changes from that event.
6. Launch the desktop client and server using the delivered setup instructions and reproduce the two-player playtest without a developer entering commands on either player’s behalf.

## Repository decision log

Keep a version-controlled decision log in the implementation repository. Use the repository’s existing decision-record location or `docs/decisions.md`. Seed it with the decisions already made in this spec, including sandbox scope, the desktop client, temporary names and code-based entry, the two text streams, speech range, and the atmospheric clock.

Record the date, status, what was decided, why, and any alternatives that materially affected the choice. Link to the relevant spec section, playtest evidence, or code when available. Mark experiments and pending owner decisions explicitly. When a decision changes, link to the replacement and preserve the original entry. Update the log alongside the change it explains.

## Automated test coverage

Ship runnable tests at all three levels. Use the project’s test tooling and document how to run each suite from a fresh checkout.

| Level | What to exercise |
| --- | --- |
| Unit | Command parsing, seat assignment and capacity, speech recipient rules for local and adjacent rooms, blocked room connections, and five-minute chime scheduling. Use a controllable clock for timing tests. |
| Component | Exercise the server’s start, invite-join, and departure, hotel content loading, event delivery, and isolation between playthroughs through the normal component interfaces. Exercise the client’s command and world stream routing and rendering with representative events, including NPC replies for the dialogue variants that are implemented. |
| End-to-end | Use two desktop clients connected to a running server. Enter temporary names, host and join by code, issue the host’s start command, and explore the hotel. Verify direct and observed results in the correct streams, shout delivery across an open connection and blocking across another, and the approved event from both players’ views. Advance a test clock to verify that a chime reaches the client without waiting five wall-clock minutes. |

Report which acceptance checks each suite covers and which still need a manual playtest. Use manual playtests to compare NPC dialogue variants and judge text readability and atmosphere.

## Later game direction

The full game introduces self-contained runs targeting 20–40 minutes. Select a horror scenario at random behind the shared drive. One scenario could begin with a proprietor offering free servants’ quarters in exchange for help before midnight. Another could open on an apparently empty hotel. Preserve common commands and let the opening hotel state, who is present, and how the situation escalates diverge early.

Later scenarios can use the clock to schedule world changes, optional duties to provide clues, items, or rapport, and hidden NPC motivations or identities to vary a replay. Progression can require something found, learned, noticed, or done. Threats should make evasion worthwhile. Scenario-specific endings might involve escape or a confrontation the group has earned the means to attempt.

## Decisions to bring back to the owner

| Decision | What it affects |
| --- | --- |
| Minimum party size, joining after departure, host disconnect, and returning to an active hotel | Admission and lifecycle rules. |
| Shout delivery in the source room, speaker echo, and whether to test partial audio through a connection | Speech presentation and sound rules. |
| NPC dialogue variants, prompted dialogue audience, and whether to test a reply that changes after helping | Conversation playtest. |
| Event concept and how it repeats or resets | The first shared world behavior. |
| What starts the clock | The timing of the first chime. |
| Target desktop OS, repository, stack constraints, and how the owner wants to run multiplayer playtests | Project setup and packaging. |
