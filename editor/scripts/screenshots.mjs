// Saves a PNG of each world editor workspace, for reviews and PR
// descriptions. Start the editor first (see AGENTS.md), then:
//
//   node editor/scripts/screenshots.mjs [--url http://127.0.0.1:4100] \
//     [--out /tmp/editor-shots] [--scale 1] [--only Story,Dialogue]
//
// It needs Playwright with Chromium. If loading it fails, run
// `npm i --no-save playwright && npx playwright install chromium` in a
// scratch directory and set NODE_PATH to its node_modules.
import { mkdirSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";

const args = Object.fromEntries(
  process.argv.slice(2).reduce((out, a, i, all) => (a.startsWith("--") ? [...out, [a.slice(2), all[i + 1]]] : out), []),
);
const url = args.url ?? "http://127.0.0.1:4100";
const out = args.out ?? "/tmp/editor-shots";
const scale = Number(args.scale ?? 1);
const all = ["Story", "Data", "Map", "Logic", "Dialogue", "Characters", "Playtest"];
const only = args.only ? args.only.split(",") : all;

let chromium;
try {
  // require, not import, so NODE_PATH and global installs count.
  ({ chromium } = createRequire(import.meta.url)("playwright"));
} catch {
  console.error("Playwright isn't installed: see the comment at the top of this script.");
  process.exit(1);
}

mkdirSync(out, { recursive: true });
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: scale });
const errors = [];
page.on("pageerror", (e) => errors.push(String(e)));
try {
  await page.goto(url);
} catch (e) {
  console.error(`The editor isn't answering at ${url}; start it first (see AGENTS.md).\n${e.message}`);
  await browser.close();
  process.exit(1);
}
await page.waitForSelector("nav.ws");
await page.waitForTimeout(1000);
for (const ws of only) {
  await page.locator(`nav.ws button:has-text("${ws}")`).first().click();
  await page.waitForTimeout(800);
  const file = join(out, `${ws.toLowerCase()}.png`);
  await page.screenshot({ path: file });
  console.log("saved", file);
}
await browser.close();
if (errors.length) {
  console.error("page errors:\n" + errors.join("\n"));
  process.exit(1);
}
