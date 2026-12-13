package embed

import (
	"os"
	"path/filepath"
)

// DefaultDir is where scripts/fetch-model.sh puts the model, relative to the
// repository root.
const DefaultDir = "models/potion-base-8M"

// ImageDir is where the server image keeps the model.
const ImageDir = "/opt/bellweather/models/potion-base-8M"

// Locate finds a model directory: $BELLWEATHER_MODEL if set, else DefaultDir
// in the working directory or any parent, else ImageDir. It returns "" when
// there is none.
func Locate() string {
	if dir := os.Getenv("BELLWEATHER_MODEL"); dir != "" {
		return dir
	}
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		dir := filepath.Join(wd, DefaultDir)
		if _, err := os.Stat(filepath.Join(dir, "model.safetensors")); err == nil {
			return dir
		}
		parent := filepath.Dir(wd)
		if parent == wd {
			break
		}
		wd = parent
	}
	if _, err := os.Stat(filepath.Join(ImageDir, "model.safetensors")); err == nil {
		return ImageDir
	}
	return ""
}
