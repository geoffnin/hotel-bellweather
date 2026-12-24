# World editor

The world editor is being rebuilt on the engine core. Its old server (`cmd/world-editor`, `internal/editor`) and desktop app (`cmd/world-editor-app`) read the old engine's world format and were deleted with the old engine, so for now there is no editor to run: edit `world.textproto` and the component packages by hand, and check them with `make check WORLD=path/to/world` (see [authoring-worlds.md](authoring-worlds.md)).

The React UI in [editor/](../editor) stays as the starting point for the rebuild. Its workspaces (Story, Map, Data, Dialogue, Playtest) and their screenshots in [editor/docs/screenshots](../editor/docs/screenshots) show where it was; it calls an API that no server answers now. `make editor-test` type checks, unit tests and builds it in Docker, as CI does, and `npm run build` in `editor/` writes the build to `editor/dist/`.

The old editor's code and docs are in the repository's history, up to the commit before the old engine was deleted.
