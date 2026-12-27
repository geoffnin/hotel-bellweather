// Package components carries the standard component packages, so a
// server binary has them without the source tree beside it.
package components

import (
	"embed"
	"io/fs"
)

//go:embed std
var std embed.FS

// Std is the standard packages, one directory each.
func Std() fs.FS {
	sub, err := fs.Sub(std, "std")
	if err != nil {
		panic(err) // the directory is embedded, so this can't happen
	}
	return sub
}

// API is the TypeScript declarations of the "bellweather" module that
// scripts import.
//
//go:embed bellweather.d.ts
var API string

// RNG is the JavaScript of the "bellweather/rng" module: a function the
// engine calls with the game's generator.
//
//go:embed rng.js
var RNG string
