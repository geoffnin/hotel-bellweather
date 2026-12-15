// Package clientupdate builds and signs the manifest a desktop client release
// publishes next to its resource packs (see proto/bellweather/client/v1).
package clientupdate

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"google.golang.org/protobuf/encoding/prototext"

	"hotel-bellweather/internal/clientupdate/updatepb"
)

var buildPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)

// HashedName is the name a pack is published under: its base name with the
// first 12 hex digits of its SHA-256 before the extension
// ("app.pck" -> "app-1a2b3c4d5e6f.pck"). A pack that didn't change between
// releases keeps its name, so clients that have it skip the download.
func HashedName(name, sum string) string {
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext) + "-" + sum[:12] + ext
}

// Publish copies each pack into outDir under its hashed name and returns the
// manifest naming them, in the order given.
func Publish(build, engine string, notes, packs []string, outDir string) (*updatepb.Manifest, error) {
	if !buildPattern.MatchString(build) {
		return nil, fmt.Errorf("build %q is not dot-separated numbers", build)
	}
	if !buildPattern.MatchString(engine) {
		return nil, fmt.Errorf("engine %q is not dot-separated numbers", engine)
	}
	if len(packs) == 0 {
		return nil, errors.New("no packs")
	}
	for _, p := range packs {
		// Clients refuse hidden file names (see UpdateClient.parse_manifest).
		if strings.HasPrefix(filepath.Base(p), ".") {
			return nil, fmt.Errorf("pack %q starts with a dot, which clients refuse", p)
		}
	}
	m := &updatepb.Manifest{Build: build, Engine: engine, Notes: notes}
	for _, p := range packs {
		sum, size, err := copyHashed(p, outDir)
		if err != nil {
			return nil, err
		}
		m.Packs = append(m.Packs, &updatepb.Pack{File: HashedName(filepath.Base(p), sum), Sha256: sum, Size: size})
	}
	return m, nil
}

var platformPattern = regexp.MustCompile(`^[a-z0-9]+-[a-z0-9_]+$`)

// AddServer copies a platform's game server zip into outDir under its hashed
// name and lists it in m.
func AddServer(m *updatepb.Manifest, platform, zip, outDir string) error {
	if !platformPattern.MatchString(platform) {
		return fmt.Errorf("platform %q is not os-cpu, such as linux-x86_64", platform)
	}
	for _, s := range m.Servers {
		if s.Platform == platform {
			return fmt.Errorf("two servers for %s", platform)
		}
	}
	if strings.HasPrefix(filepath.Base(zip), ".") {
		return fmt.Errorf("server %q starts with a dot, which clients refuse", zip)
	}
	sum, size, err := copyHashed(zip, outDir)
	if err != nil {
		return err
	}
	m.Servers = append(m.Servers, &updatepb.ServerBundle{Platform: platform, File: HashedName(filepath.Base(zip), sum), Sha256: sum, Size: size})
	return nil
}

func copyHashed(src, outDir string) (string, int64, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return "", 0, err
	}
	h := sha256.Sum256(data)
	sum := hex.EncodeToString(h[:])
	dst := filepath.Join(outDir, HashedName(filepath.Base(src), sum))
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return "", 0, err
	}
	return sum, int64(len(data)), nil
}

// Marshal writes the manifest as protobuf text format with a header comment.
func Marshal(m *updatepb.Manifest) ([]byte, error) {
	body, err := prototext.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(m)
	if err != nil {
		return nil, err
	}
	header := "# proto-file: proto/bellweather/client/v1/updates.proto\n# proto-message: bellweather.client.v1.Manifest\n\n"
	return append([]byte(header), body...), nil
}

// LoadKey reads an RSA private key in PEM (PKCS #1 or PKCS #8).
func LoadKey(pemData []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemData)
	if block == nil {
		return nil, errors.New("signing key is not PEM")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("signing key: %w", err)
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("signing key is not RSA")
	}
	return rk, nil
}

// Sign returns the RSA PKCS #1 v1.5 SHA-256 signature of data, the scheme
// Godot's Crypto.verify checks.
func Sign(key *rsa.PrivateKey, data []byte) ([]byte, error) {
	h := sha256.Sum256(data)
	return rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
}

// ReadNotes reads release notes, one per non-empty line; a "- " or "* "
// bullet is dropped, a leading minus sign in "-5% load time" is kept.
func ReadNotes(r io.Reader) ([]string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var notes []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		for _, bullet := range []string{"- ", "* ", "-\t", "*\t"} {
			if strings.HasPrefix(line, bullet) {
				line = strings.TrimSpace(line[len(bullet):])
				break
			}
		}
		if line != "" {
			notes = append(notes, line)
		}
	}
	return notes, nil
}
