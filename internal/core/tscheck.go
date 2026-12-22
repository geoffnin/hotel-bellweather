package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"

	"hotel-bellweather/components"
)

// CheckScripts type-checks a world's scripts with tsc, TypeScript 7's
// compiler, against components/bellweather.d.ts and the declarations
// generated for the world. It returns tsc's report, which names each
// problem's file, line and column.
func CheckScripts(ctx context.Context, tsc string, std fs.FS, world string) (string, error) {
	w, _, err := Compile(std, os.DirFS(world))
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "bellweather-tsc-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	write := func(name, text string) error { return os.WriteFile(filepath.Join(tmp, name), []byte(text), 0o644) }
	if err := write("bellweather.d.ts", components.API); err != nil {
		return "", err
	}
	if err := write("components.d.ts", w.TypeScript()); err != nil {
		return "", err
	}
	files := []string{filepath.Join(tmp, "bellweather.d.ts"), filepath.Join(tmp, "components.d.ts")}
	abs, err := filepath.Abs(world)
	if err != nil {
		return "", err
	}
	// Standard packages' scripts are copied out; the world's are checked
	// where they are, so tsc names them by their real paths.
	for _, s := range w.reg.scripts {
		if dir, file := path.Split(s.file); path.Clean(dir) == path.Join("std", s.pkg) {
			b, err := fs.ReadFile(std, path.Join(s.pkg, file))
			if err != nil {
				return "", err
			}
			name := filepath.Join(tmp, "std", s.pkg, file)
			if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
				return "", err
			}
			if err := os.WriteFile(name, b, 0o644); err != nil {
				return "", err
			}
			files = append(files, name)
			continue
		}
		files = append(files, filepath.Join(abs, filepath.FromSlash(s.file)))
	}
	if len(files) == 2 {
		return "", nil
	}
	config, err := json.MarshalIndent(map[string]any{
		"compilerOptions": map[string]any{
			"strict": true, "noEmit": true, "noUnusedLocals": true, "noFallthroughCasesInSwitch": true,
			"target": "es2024", "lib": []string{"es2025"}, "module": "preserve", "types": []string{},
		},
		"files": files,
	}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := write("tsconfig.json", string(config)); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, tsc, "-p", filepath.Join(tmp, "tsconfig.json"), "--pretty", "false")
	cmd.Dir = abs
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("tsc found problems in %s's scripts: %w", world, err)
	}
	return string(out), nil
}
