package playtest

import (
	"context"
	"errors"
	"fmt"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/telemetry/telemetrypb"
	"hotel-bellweather/tests/client"
	"hotel-bellweather/tests/playtest/playtestpb"
	"log"
	"slices"
	"strings"
	"time"
)

// Bot is one player: a persona, a mind and a connection to its group's game.
type Bot struct {
	Name    string
	Persona *playtestpb.Persona
	Choice  *playtestpb.ModelChoice
	Mind    Mind
	Host    bool

	group    *group
	conn     *client.Client
	playerID string
	system   string
	history  []Exchange
	inbox    []string

	Stats      Stats
	transcript strings.Builder
}

// Stats summarises one bot's session for the run report.
type Stats struct {
	Turns, Commands, Failed, Interrupts, Notes int
	CostUSD                                    float64
	Input, CacheWrite, CacheRead, Output       int64
	Stopped                                    string
	NoteLines                                  []string
}

const (
	maxConsecutiveErrors = 3
	minReading           = time.Second
	maxReading           = 90 * time.Second
	defaultWait          = 30 * time.Second
	// Real-time polling interval while waiting for events.
	poll = 50 * time.Millisecond
)

// readingTime is how long a persona takes to read a text, in game time.
func readingTime(text string, wpm int32) time.Duration {
	words := len(strings.Fields(text))
	d := time.Duration(float64(words) / float64(wpm) * float64(time.Minute))
	return min(max(d, minReading), maxReading)
}

// typingTime is the pause before a command: a moment to decide, then typing.
func typingTime(command string) time.Duration {
	return 1500*time.Millisecond + time.Duration(len(command))*250*time.Millisecond
}

func (b *Bot) gameMS() int64 { return b.group.clock.Now().Sub(b.group.started).Milliseconds() }

func (b *Bot) record(payload func(*telemetrypb.Event)) {
	e := &telemetrypb.Event{TimeMs: time.Now().UnixMilli(), Game: b.group.code, Player: b.playerID,
		WorldFingerprint: b.group.run.fingerprint, Run: b.group.run.id}
	payload(e)
	if err := b.group.events.Write(e); err != nil {
		log.Printf("%s: event log: %v", b.Name, err)
	}
	if line := progressLine(e); line != "" {
		b.progress(line, false)
	}
}

// progress tells the run's Progress callback, if any, what just happened.
func (b *Bot) progress(line string, done bool) {
	report := b.group.run.opts.Progress
	if report == nil {
		return
	}
	stats := b.Stats
	stats.NoteLines = slices.Clone(stats.NoteLines)
	report(Progress{Group: b.group.index, Bot: b.Name, Persona: b.Persona.GetId(),
		Model: strings.TrimSuffix(b.Choice.GetProvider()+"/"+b.Choice.GetModel(), "/"), Line: line, Stats: stats, Done: done})
}

// progressLine says in a few words what a bot event shows.
func progressLine(e *telemetrypb.Event) string {
	switch p := e.Payload.(type) {
	case *telemetrypb.Event_BotRun:
		return "joined the game"
	case *telemetrypb.Event_BotTurn:
		t := p.BotTurn
		line := fmt.Sprintf("turn %d: %s", t.Turn, t.Goal)
		if len(t.Plan) > 0 {
			line += " → " + strings.Join(t.Plan, "; ")
		} else {
			line += fmt.Sprintf(" (waits %ds)", t.WaitSeconds)
		}
		if t.Note != "" {
			line += fmt.Sprintf(" [%s: %s]", strings.ToLower(strings.TrimPrefix(t.NoteKind.String(), "NOTE_KIND_")), t.Note)
		}
		return line
	case *telemetrypb.Event_BotCommand:
		if p.BotCommand.Error != "" {
			return "> " + p.BotCommand.Text + " (refused: " + p.BotCommand.Error + ")"
		}
		return "> " + p.BotCommand.Text
	case *telemetrypb.Event_BotInterrupt:
		return fmt.Sprintf("interrupted (%s), dropped %d command(s)",
			strings.ToLower(strings.TrimPrefix(p.BotInterrupt.Trigger.String(), "TRIGGER_")), len(p.BotInterrupt.Dropped))
	case *telemetrypb.Event_ModelCall:
		if p.ModelCall.Error != "" {
			return "model error: " + oneLine(p.ModelCall.Error, 300)
		}
	}
	return ""
}

// render turns a game event into the line a player would see.
func render(m protocol.Message) string {
	text := strings.TrimSpace(m.Text)
	if m.Stream == "world" {
		return "[around you] " + text
	}
	return text
}

// fired reports which of the bot's chosen triggers an event matches.
func (b *Bot) fired(m protocol.Message, triggers []string) (telemetrypb.Trigger, bool) {
	data, _ := m.Data.(map[string]any)
	self := data != nil && data["speaker"] == b.playerID
	for _, name := range triggers {
		t := triggerNames[name]
		var hit bool
		switch t {
		case telemetrypb.Trigger_TRIGGER_SPEECH:
			hit = m.Kind == "speech" && !self
		case telemetrypb.Trigger_TRIGGER_NAME:
			hit = !self && strings.Contains(strings.ToLower(m.Text), strings.ToLower(b.Name))
		case telemetrypb.Trigger_TRIGGER_MOVEMENT:
			hit = m.Kind == "movement" || m.Kind == "joined"
		case telemetrypb.Trigger_TRIGGER_NPC:
			hit = data != nil && data["npc"] != nil
		case telemetrypb.Trigger_TRIGGER_ROOM:
			hit = m.Kind == "room"
		case telemetrypb.Trigger_TRIGGER_ACTION:
			hit = m.Kind == "interaction"
		case telemetrypb.Trigger_TRIGGER_WORLD:
			hit = m.Kind == "effect" || m.Kind == "chime" || m.Kind == "travel" || m.Kind == "draining"
		}
		if hit {
			return t, true
		}
	}
	return 0, false
}

// collect moves newly arrived events into the inbox and returns them.
func (b *Bot) collect() []protocol.Message {
	events := b.conn.DrainEvents()
	for _, m := range events {
		if line := render(m); line != "" && line != "[around you]" {
			b.inbox = append(b.inbox, line)
		}
	}
	return events
}

// watch waits for a game duration, collecting events. It returns early when an
// event matches one of the triggers; with anyEvent, when any event arrives.
func (b *Bot) watch(ctx context.Context, d time.Duration, triggers []string, anyEvent bool) (telemetrypb.Trigger, string, error) {
	deadline := time.Now().Add(b.group.clock.Real(d))
	for {
		for _, m := range b.collect() {
			if t, ok := b.fired(m, triggers); ok {
				return t, m.Text, nil
			}
			if anyEvent {
				return 0, m.Text, nil
			}
		}
		left := time.Until(deadline)
		if left <= 0 {
			return 0, "", nil
		}
		t := time.NewTimer(min(left, poll))
		select {
		case <-ctx.Done():
			t.Stop()
			return 0, "", ctx.Err()
		case <-t.C:
		}
	}
}

// send types one command. It returns the server's error code, if any.
func (b *Bot) send(ctx context.Context, turn int, command string) string {
	b.inbox = append(b.inbox, "> "+command)
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, err := b.conn.Command(reqCtx, command)
	cancel()
	code := ""
	if err != nil {
		var perr *protocol.Error
		if errors.As(err, &perr) {
			code = perr.Code
			b.inbox = append(b.inbox, perr.Message)
		} else {
			code = "TRANSPORT"
		}
		b.Stats.Failed++
	}
	b.Stats.Commands++
	b.record(func(e *telemetrypb.Event) {
		e.Payload = &telemetrypb.Event_BotCommand{BotCommand: &telemetrypb.BotCommand{Turn: int32(turn), GameMs: b.gameMS(), Text: command, Error: code}}
	})
	fmt.Fprintf(&b.transcript, "- `%s`", command)
	if code != "" {
		fmt.Fprintf(&b.transcript, " → refused (%s)", code)
	}
	b.transcript.WriteString("\n")
	return code
}

func (b *Bot) stop(reason string) {
	b.Stats.Stopped = reason
	fmt.Fprintf(&b.transcript, "\n**Stopped:** %s\n", reason)
	b.progress("stopped: "+reason, true)
}

func quote(text string) string {
	if text == "" {
		return "> (nothing)\n"
	}
	return "> " + strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n> ") + "\n"
}

// play runs the bot until it is done or a limit ends it.
func (b *Bot) play(ctx context.Context) {
	limits := b.group.run.cfg.Run.Limits
	errorsInRow := 0
	var lastWait time.Duration
	var lastTriggers []string
	for turn := 1; ; turn++ {
		if turn > int(limits.MaxTurnsPerBot) {
			b.stop("turn limit")
			return
		}
		// Let anything already on its way arrive before reading.
		if _, _, err := b.watch(ctx, time.Second, nil, false); err != nil {
			b.stopForContext(ctx)
			return
		}
		if len(b.inbox) == 0 && lastWait > 0 {
			if _, _, err := b.watch(ctx, lastWait, lastTriggers, len(lastTriggers) == 0); err != nil {
				b.stopForContext(ctx)
				return
			}
		}
		read := strings.Join(b.inbox, "\n")
		b.inbox = nil
		if read == "" {
			read = "(Nothing new happens.)"
		}
		if err := b.group.clock.Sleep(ctx, readingTime(read, b.Persona.ReadingWpm)); err != nil {
			b.stopForContext(ctx)
			return
		}
		prompt := Prompt{System: b.system, Read: read, Turn: turn,
			History: trimHistory(b.system, b.history, read, int64(limits.MaxContextTokens))}
		b.history = prompt.History
		worst := b.Mind.WorstCase(prompt)
		if !b.group.run.budget.Reserve(worst) {
			b.stop("run budget reached")
			return
		}
		plan, reply, usage, err := b.Mind.Think(ctx, prompt)
		b.group.run.budget.Settle(worst, usage.CostUSD)
		b.account(turn, usage, err)
		if err != nil {
			if ctx.Err() != nil {
				b.stopForContext(ctx)
				return
			}
			errorsInRow++
			fmt.Fprintf(&b.transcript, "\n## Turn %d\n\nModel error: %v\n", turn, err)
			log.Printf("%s: model error: %v", b.Name, err)
			if errorsInRow >= maxConsecutiveErrors {
				b.stop(fmt.Sprintf("%d model errors in a row, last: %s", errorsInRow, oneLine(err.Error(), 300)))
				return
			}
			b.inbox = append([]string{read}, b.inbox...)
			continue
		}
		errorsInRow = 0
		b.history = append(b.history, Exchange{Read: read, Reply: reply})
		b.Stats.Turns++
		b.logTurn(turn, read, plan)
		if plan.Done {
			b.stop("chose to stop playing")
			return
		}
		lastWait, lastTriggers = 0, plan.InterruptOn
		if len(plan.Commands) == 0 {
			lastWait = time.Duration(plan.WaitSeconds) * time.Second
			if lastWait == 0 {
				lastWait = defaultWait
			}
			continue
		}
		for i, command := range plan.Commands {
			t, text, err := b.watch(ctx, typingTime(command), plan.InterruptOn, false)
			if err != nil {
				b.stopForContext(ctx)
				return
			}
			if t != 0 {
				b.interrupt(turn, t, text, plan.Commands[i:])
				break
			}
			if code := b.send(ctx, turn, command); code != "" && contains(plan.InterruptOn, "failure") && i+1 < len(plan.Commands) {
				b.interrupt(turn, telemetrypb.Trigger_TRIGGER_FAILURE, code, plan.Commands[i+1:])
				break
			}
		}
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (b *Bot) stopForContext(ctx context.Context) {
	switch {
	case b.group.run.wallDone():
		b.stop("run time limit")
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		b.stop("game time limit")
	default:
		b.stop("cancelled")
	}
}

func (b *Bot) account(turn int, u Usage, err error) {
	b.Stats.CostUSD += u.CostUSD
	b.Stats.Input += u.Input
	b.Stats.CacheWrite += u.CacheWrite
	b.Stats.CacheRead += u.CacheRead
	b.Stats.Output += u.Output
	if b.Choice.Provider == ProviderScript {
		return
	}
	call := &telemetrypb.ModelCall{Turn: int32(turn), Provider: b.Choice.Provider, Model: b.Choice.Model,
		InputTokens: u.Input, CacheWriteTokens: u.CacheWrite, CacheReadTokens: u.CacheRead, OutputTokens: u.Output,
		CostUsd: u.CostUSD, LatencyMs: u.Latency.Milliseconds(), StopReason: u.StopReason}
	if err != nil {
		call.Error = err.Error()
	}
	b.record(func(e *telemetrypb.Event) { e.Payload = &telemetrypb.Event_ModelCall{ModelCall: call} })
}

func (b *Bot) logTurn(turn int, read string, plan Plan) {
	var triggers []telemetrypb.Trigger
	for _, t := range plan.InterruptOn {
		triggers = append(triggers, triggerNames[t])
	}
	b.record(func(e *telemetrypb.Event) {
		e.Payload = &telemetrypb.Event_BotTurn{BotTurn: &telemetrypb.BotTurn{
			Turn: int32(turn), GameMs: b.gameMS(), Read: read, Plan: plan.Commands, InterruptOn: triggers,
			WaitSeconds: int32(plan.WaitSeconds), Goal: plan.Goal, Want: plan.Want,
			NoteKind: noteKinds[plan.NoteKind], Note: plan.Note, Done: plan.Done,
		}}
	})
	elapsed := time.Duration(b.gameMS()) * time.Millisecond
	fmt.Fprintf(&b.transcript, "\n## Turn %d · %s game time\n\n%s\n", turn, elapsed.Truncate(time.Second), quote(read))
	fmt.Fprintf(&b.transcript, "**Goal:** %s · **Want:** %s\n\n", plan.Goal, plan.Want)
	if plan.Note != "" {
		b.Stats.Notes++
		b.Stats.NoteLines = append(b.Stats.NoteLines, fmt.Sprintf("%s (turn %d, %s): %s", b.Name, turn, plan.NoteKind, plan.Note))
		fmt.Fprintf(&b.transcript, "**Note (%s):** %s\n\n", plan.NoteKind, plan.Note)
	}
	if len(plan.Commands) == 0 && !plan.Done {
		fmt.Fprintf(&b.transcript, "Waits up to %ds", max(plan.WaitSeconds, int(defaultWait/time.Second)))
		if len(plan.InterruptOn) > 0 {
			fmt.Fprintf(&b.transcript, " for: %s", strings.Join(plan.InterruptOn, ", "))
		}
		b.transcript.WriteString(".\n")
	} else if len(plan.Commands) > 0 {
		fmt.Fprintf(&b.transcript, "**Plan:** `%s`", strings.Join(plan.Commands, "`, `"))
		if len(plan.InterruptOn) > 0 {
			fmt.Fprintf(&b.transcript, " (interrupt on: %s)", strings.Join(plan.InterruptOn, ", "))
		}
		b.transcript.WriteString("\n\n")
	}
}

func (b *Bot) interrupt(turn int, t telemetrypb.Trigger, text string, dropped []string) {
	b.Stats.Interrupts++
	b.record(func(e *telemetrypb.Event) {
		e.Payload = &telemetrypb.Event_BotInterrupt{BotInterrupt: &telemetrypb.BotInterrupt{
			Turn: int32(turn), GameMs: b.gameMS(), Trigger: t, Text: text, Dropped: dropped}}
	})
	fmt.Fprintf(&b.transcript, "- interrupted by %s (%q), dropped `%s`\n",
		strings.ToLower(strings.TrimPrefix(t.String(), "TRIGGER_")), firstLine(text), strings.Join(dropped, "`, `"))
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	if len(line) > 80 {
		line = line[:80] + "…"
	}
	return line
}

// oneLine flattens text for a Markdown table cell and cuts it to n bytes.
func oneLine(text string, n int) string {
	text = strings.Join(strings.Fields(text), " ")
	text = strings.ReplaceAll(text, "|", "/")
	if len(text) > n {
		text = text[:n] + "…"
	}
	return text
}
