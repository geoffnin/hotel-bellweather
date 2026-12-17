// Empties the Go embed folder before a build, keeping the .gitkeep that lets
// a checkout without a built UI compile.
import { readdirSync, rmSync } from "node:fs";
const out = new URL("../../internal/editor/dist/", import.meta.url);
for (const name of readdirSync(out)) {
  if (name !== ".gitkeep") rmSync(new URL(name, out), { recursive: true, force: true });
}
