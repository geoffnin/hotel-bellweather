# LLM playtests

`make playtest` runs groups of LLM-driven players through a world and records what they read, plan, type and notice. It is for learning how a world plays, not for grading it. Runs only start by hand. They never run in CI, and nothing calls a model except this command, the Playtest workflow and the world editor's Bots tab.

```sh
echo 'GEMINI_API_KEY=...' >> .env               # once; .env is git-ignored
echo 'GROQ_API_KEY=...' >> .env                 # optional second provider
make playtest                                     # playtest/runs/quick.textproto
make playtest RUN=playtest/runs/quick.textproto ARGS="-groups 4 -budget 2 -speed 10"
```

The command prints the report's path and the run's cost. Results go to `playtest-results/<time>-<name>/`:

| File | What it holds |
| --- | --- |
| `report.md` | One row per bot (persona, model, turns, commands, refusals, interrupts, notes, cost, why it stopped), token totals, and every note the bots made |
| `group-NN/<bot>.md` | A bot's transcript: what it read each turn, its goal and want, its plan, the commands it typed, interrupts and notes |
| `group-NN/events/` | The group's event log, `bellweather.telemetry.v1.Event` records from the server (dialogue turns) and the harness (`BotRun`, `BotTurn`, `BotCommand`, `BotInterrupt`, `ModelCall`) |
| `run.textproto` | The run config as it ran, with defaults filled in and the seed, so `-seed` can repeat its groups |

## Running from the world editor

The world editor's Playtest workspace has a **Bots** tab beside **You**. It lists the run files in `playtest/runs/`, lets you override groups, budget and speed, and shows which providers have a key. **Run bots** plays the world as it is in the editor, unsaved edits included, in the editor's own process. While the bots play, a table shows each bot's turns, commands, refusals, notes and cost, and a feed shows their plans, commands and notes as they happen; click a bot to see only its lines. When the run ends, the Report tab shows `report.md`. Results go to the same `playtest-results/` folder as `make playtest`.

The editor reads keys from its environment, or from `.env` in the repository root, the same file `make playtest` uses. Manage them in **Settings** (the gear at the top right of the editor) under **AI providers**: **Set key** takes a pasted key and saves it to `.env` (private to you, git-ignored), **Remove key** takes it out again, and **Get a key** links to the provider's key page. Keys stay in the editor process; the page only learns whether each one is set. The Bots tab lists which providers have a key, with a link to Settings. Models without a key are skipped, and **Run bots** stays off until the chosen run has a model to play with. **Connect** beside `openrouter` signs in without copying a key: the editor opens OpenRouter's approval page in your browser (OAuth with PKCE), OpenRouter sends the browser back to the editor at `localhost`, and the editor swaps the code for a key and writes it to `.env` as `OPENROUTER_API_KEY`. One OpenRouter key reaches many providers' models; the sample personas use the free `openai/gpt-oss-120b:free` (about 50 requests a day, or 1,000 once the account has bought $10 of credits). **Disconnect** removes the key from `.env`; revoke it on openrouter.ai to end it there too. Gemini, Groq and Anthropic have no such flow for apps, so use Set key for them.

A run whose personas only follow scripts (`provider: "script"`) needs no key. Only one bot run goes at a time, and **Stop** ends it early, still writing the report.

![Bots tab during a scripted run](../editor/docs/screenshots/playtest-bots.png)

## Running on GitHub

The Playtest workflow runs the same `make playtest` on a GitHub runner. Start it from the Actions tab with **Run workflow**, pick the branch (usually main), and optionally set the run file, groups, budget, speed and seed. The run summary shows `report.md`, and the whole results folder is attached as an artifact for 30 days. Only one playtest runs at a time.

One-time setup: add the keys for the providers you use as Actions secrets: `GEMINI_API_KEY`, `GROQ_API_KEY`, `OPENROUTER_API_KEY`, `CEREBRAS_API_KEY` or `ANTHROPIC_API_KEY`. The safest place is an environment named `playtest` (Settings > Environments), which only this workflow uses; add yourself as its required reviewer if every run should wait for your approval. Only people with write access can start the workflow, and fork pull requests never see the keys.

The repository is public, so the run's logs and artifact are public too. Transcripts can give away a world's secrets.

## How a run works

Each group gets its own in-process server and world, so groups never see each other. The first bot starts the game and the rest join it, so groups have 1 to 4 players. Every bot has its own WebSocket connection through `tests/client`, the same protocol the Godot client uses.

A bot's turn:

1. It reads everything that arrived since its last turn, and the harness waits that persona's reading time.
2. Its mind gets the brief, its persona and its recent history, and replies with a plan: up to five commands, the triggers that should interrupt them, a short goal and want, and an optional note when something felt confusing, broken, delightful or boring.
3. The harness types the commands with a pause before each. If an event matches one of the chosen triggers (speech, name, movement, npc, room, action, world, failure), the rest of the plan is dropped and a new turn starts. The harness checks triggers in code, so they cost nothing.

`clock_speed` scales everything together: the server's game clock, reading time, typing pauses and waits. At 5, a 30-minute session takes 6 minutes and feels the same to the bots.

## Config

Run configs, personas and the price table are text protos with schemas in [`proto/bellweather/playtest/v1`](../proto/bellweather/playtest/v1/playtest.proto). The samples are in [`playtest/`](../playtest). A persona says who the player is, how experienced they are with text games, how fast and patiently they read, how much they talk, and which models it may run on, by weight. Groups are formed at random from the persona pool and `group_mix`, using a seed that the run records.

## Spend

- `limits.budget_usd` limits the whole run. Before each model call the harness reserves an estimate of the call's worst case (the whole prompt uncached, every output token used) and stops a bot once a call would no longer fit. The prompt size is estimated from its length, generously, but a call can still cost more than its reservation, so treat the limit as close rather than exact. Spend is recorded from the usage the API reports, priced from `playtest/prices.textproto`; keep that table's `checked` date current. A call that fails outright reports no usage and records no cost.
- Other limits cap turns per bot, game minutes per group, wall minutes per run, prompt size, output tokens and concurrent calls. Every limit has a hard ceiling in `tests/playtest/config.go` that no config can exceed.
- Prompts are ordered so they cache: the persona and brief first, then history that only grows at the end. History is trimmed by half at a time when it passes `max_context_tokens`, which by default keeps Haiku under its 100K long-prompt price and free tiers under their token limits.
- As a backstop, create the API key in its own Claude Console workspace with a monthly spend limit.

## Providers

Minds sit behind the `Mind` interface in `tests/playtest/mind.go`, and a persona lists the models it may run on by weight.

- Any API that speaks the OpenAI chat completions format is a provider in [`playtest/providers.textproto`](../playtest/providers.textproto): a name, base URL, the environment variable holding its key, and a requests-per-minute limit shared by every bot using it. Rate-limited (429) and failed (5xx) calls are retried with backoff. Plans come back as structured output against the plan schema; set `response_format: "json_object"` for an API that rejects the schema.
- The samples use free tiers: Gemini Flash-Lite (free key from Google AI Studio; free-tier prompts may be used to improve Google's products) and Groq's gpt-oss-120b (free key from console.groq.com; about 50 bot turns a day). Free models are marked `free: true` in the price table, so their calls are counted at $0.
- `anthropic` uses the official Go SDK and structured outputs, priced from the table.
- `script` types a persona's `script` commands one per turn with no model, which the tests use.

A model whose key isn't set is skipped with a log line, so one run file works with whichever keys you have.

## Not built yet

The attention model (what a bot skims), the DM debrief, computed discovery profiles and S3 upload come in later changes.
