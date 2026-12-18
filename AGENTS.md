# Agent instructions

Hotel Bellweather is a multiplayer text adventure: a Go server (`cmd/`, `internal/`), a Godot client (`client/`), a world editor (`editor/`, `internal/editor`) and world data (`worlds/`). See [README.md](README.md) for the architecture and [docs/authoring-worlds.md](docs/authoring-worlds.md) for the world format.

## Writing prose

[docs/review-guidelines.md](docs/review-guidelines.md) is the standard for all text that players read: descriptions, action messages, world-stream effects and NPC dialogue. Follow it when you write or change world text, and use its checklist when you review a change to `worlds/`.

## Conventions

- Every configuration or data file on disk is text protobuf (`.textproto`) with a schema under `proto/`. Don't add YAML, JSON or ad hoc formats.
- Builds and tests run in Docker through `make` (each target in the Makefile has a `##` description). Run `make test`, `make lint` and `make check WORLD=worlds/hotel` before you push.
- After editing `worlds/hotel/world.textproto` by hand, keep its field order the same as the world editor writes it. `TestSaveRewritesTheFileByteForByte` fails otherwise.
