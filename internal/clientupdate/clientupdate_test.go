package clientupdate

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	"hotel-bellweather/internal/clientupdate/updatepb"
)

func TestPublishHashesAndKeepsOrder(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	fonts := filepath.Join(src, "fonts.pck")
	app := filepath.Join(src, "app.pck")
	if err := os.WriteFile(fonts, []byte("fonts"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app, []byte("app"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Publish("0.4.2", "4.7.2", []string{"Lift calls"}, []string{fonts, app}, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Packs) != 2 || !strings.HasPrefix(m.Packs[0].File, "fonts-") || !strings.HasPrefix(m.Packs[1].File, "app-") {
		t.Fatalf("packs = %v", m.Packs)
	}
	if m.Packs[1].Sha256 != fmt.Sprintf("%x", sha256.Sum256([]byte("app"))) || m.Packs[1].Size != 3 {
		t.Fatalf("app pack = %v", m.Packs[1])
	}
	got, err := os.ReadFile(filepath.Join(out, m.Packs[1].File))
	if err != nil || string(got) != "app" {
		t.Fatalf("copied pack = %q, %v", got, err)
	}
	data, err := Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	back := &updatepb.Manifest{}
	if err := prototext.Unmarshal(data, back); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(m, back) {
		t.Fatalf("round trip: %v != %v", back, m)
	}
}

func TestPublishRejectsBadVersions(t *testing.T) {
	pack := filepath.Join(t.TempDir(), "app.pck")
	if err := os.WriteFile(pack, []byte("pack"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Publish("1.2", "4.7.2", nil, []string{pack}, t.TempDir()); err != nil {
		t.Fatalf("good versions refused: %v", err)
	}
	for _, b := range []string{"", "v1", "1.x"} {
		if _, err := Publish(b, "4.7.2", nil, []string{pack}, t.TempDir()); err == nil {
			t.Errorf("build %q accepted", b)
		}
		if _, err := Publish("1.2", b, nil, []string{pack}, t.TempDir()); err == nil {
			t.Errorf("engine %q accepted", b)
		}
	}
}

func TestPublishRejectsHiddenPackNames(t *testing.T) {
	pack := filepath.Join(t.TempDir(), ".app.pck")
	if err := os.WriteFile(pack, []byte("pack"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if _, err := Publish("1.2", "4.7.2", nil, []string{pack}, out); err == nil {
		t.Fatal("hidden pack name accepted")
	}
	if files, _ := os.ReadDir(out); len(files) != 0 {
		t.Fatalf("copied %d files before refusing", len(files))
	}
}

func TestSignVerifies(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemData := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	loaded, err := LoadKey(pemData)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := Sign(loaded, []byte("manifest"))
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte("manifest"))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, h[:], sig); err != nil {
		t.Fatal(err)
	}
}

func TestReadNotes(t *testing.T) {
	notes, err := ReadNotes(strings.NewReader("- Inventory panel\n\n* Lift calls  \nFaster map\n-5% load time\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(notes, "|") != "Inventory panel|Lift calls|Faster map|-5% load time" {
		t.Fatalf("notes = %q", notes)
	}
}

func TestAddServer(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	zip := filepath.Join(src, "server.zip")
	if err := os.WriteFile(zip, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &updatepb.Manifest{}
	if err := AddServer(m, "linux-x86_64", zip, out); err != nil {
		t.Fatal(err)
	}
	s := m.Servers[0]
	if s.Platform != "linux-x86_64" || !strings.HasPrefix(s.File, "server-") || s.Size != 3 || s.Sha256 != fmt.Sprintf("%x", sha256.Sum256([]byte("zip"))) {
		t.Fatalf("server = %v", s)
	}
	if _, err := os.Stat(filepath.Join(out, s.File)); err != nil {
		t.Fatal(err)
	}
	if err := AddServer(m, "linux-x86_64", zip, out); err == nil {
		t.Fatal("a second server for one platform was accepted")
	}
	if err := AddServer(m, "Linux x86", zip, out); err == nil {
		t.Fatal("a bad platform name was accepted")
	}
}
