// Package sounds checks the client's sound library against its record of
// sources (client/sounds/sources.textproto).
package sounds

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"

	"hotel-bellweather/internal/sounds/soundspb"
)

const dir = "../../client/sounds"

// Every sound has a record of where it came from and under what licence,
// and every record has its sound.
func TestEverySoundHasASource(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(dir, "sources.textproto"))
	if err != nil {
		t.Fatal(err)
	}
	var src soundspb.Sources
	if err := prototext.Unmarshal(b, &src); err != nil {
		t.Fatal(err)
	}
	recorded := map[string]bool{}
	for _, s := range src.GetSounds() {
		if recorded[s.GetName()] {
			t.Errorf("%s is recorded twice", s.GetName())
		}
		recorded[s.GetName()] = true
		if len(s.GetFrom()) == 0 {
			t.Errorf("%s: say where it came from", s.GetName())
		}
		for _, o := range s.GetFrom() {
			if o.GetUrl() == "" || o.GetLicense() == "" || o.GetLicenseUrl() == "" || o.GetAuthor() == "" {
				t.Errorf("%s: each source needs its url, author, license and license_url", s.GetName())
			}
		}
		if _, err := os.Stat(filepath.Join(dir, s.GetName()+".ogg")); err != nil {
			t.Errorf("%s is recorded, but %s.ogg isn't there", s.GetName(), s.GetName())
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.ogg"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no sounds found")
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".ogg")
		if !recorded[name] {
			t.Errorf("%s has no record in sources.textproto", filepath.Base(f))
		}
	}
}

// playRE finds the sounds a world's std.sound Sound and Ambient components play.
var playRE = regexp.MustCompile(`\[std\.sound\.(?:Sound|Ambient)\][^}]*?\bplay:\s*"([^"]+)"`)

// Every sound a world plays is in the library.
func TestWorldsPlayKnownSounds(t *testing.T) {
	files, err := filepath.Glob("../../worlds/*/world.textproto")
	if err != nil || len(files) == 0 {
		t.Fatalf("no worlds found: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range playRE.FindAllStringSubmatch(string(b), -1) {
			if _, err := os.Stat(filepath.Join(dir, m[1]+".ogg")); err != nil {
				t.Errorf("%s plays %q, which isn't in client/sounds", f, m[1])
			}
		}
	}
}
