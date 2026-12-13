package playtest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/protobuf/encoding/prototext"
)

func transcriptFile(b *Bot) string {
	return safeName(b.Name) + ".md"
}

func writeTranscripts(dir string, bots []*Bot) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, b := range bots {
		if err := os.WriteFile(filepath.Join(dir, transcriptFile(b)), []byte(b.transcript.String()), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// writeReport writes report.md, the run's summary, and run.textproto, the
// config as it ran (defaults filled in, seed recorded).
func writeReport(r *run, res *Result) error {
	var b strings.Builder
	run := r.cfg.Run
	fmt.Fprintf(&b, "# Playtest: %s\n\n", run.Name)
	fmt.Fprintf(&b, "World `%s` · %d groups · clock ×%g · seed %d · prompt %s\n\n", run.World, len(res.Groups), run.ClockSpeed, res.Seed, PromptVersion)
	fmt.Fprintf(&b, "**Cost:** $%.4f of a $%.2f budget\n\n", res.CostUSD, run.Limits.BudgetUsd)
	b.WriteString("| Group | Bot | Persona | Model | Turns | Commands | Refused | Interrupts | Notes | Cost | Stopped |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	var notes []string
	var in, cw, cr, out int64
	for i, bots := range res.Groups {
		for _, bot := range bots {
			s := bot.Stats
			fmt.Fprintf(&b, "| %d | [%s](group-%02d/%s) | %s | %s/%s | %d | %d | %d | %d | %d | $%.4f | %s |\n",
				i+1, bot.Name, i+1, transcriptFile(bot), bot.Persona.Id, bot.Choice.Provider, bot.Choice.Model,
				s.Turns, s.Commands, s.Failed, s.Interrupts, s.Notes, s.CostUSD, s.Stopped)
			for _, n := range s.NoteLines {
				notes = append(notes, fmt.Sprintf("- Group %d, %s", i+1, n))
			}
			in, cw, cr, out = in+s.Input, cw+s.CacheWrite, cr+s.CacheRead, out+s.Output
		}
	}
	fmt.Fprintf(&b, "\nTokens: %d input, %d cache writes, %d cache reads, %d output.\n", in, cw, cr, out)
	if len(notes) > 0 {
		b.WriteString("\n## Notes the bots made while playing\n\n")
		b.WriteString(strings.Join(notes, "\n"))
		b.WriteString("\n")
	}
	b.WriteString("\nEach group folder has a transcript per bot and an `events/` folder with the server's and the bots' event log.\n")
	if err := os.WriteFile(filepath.Join(res.Dir, "report.md"), []byte(b.String()), 0o644); err != nil {
		return err
	}
	effective := prototext.MarshalOptions{Multiline: true}
	run.Seed = res.Seed
	data, err := effective.Marshal(run)
	if err != nil {
		return err
	}
	header := "# proto-message: " + string(run.ProtoReflect().Descriptor().FullName()) + "\n\n"
	return os.WriteFile(filepath.Join(res.Dir, "run.textproto"), append([]byte(header), data...), 0o644)
}
