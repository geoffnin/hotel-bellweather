// Saves a PNG of the editor for reviews and PR descriptions: one per
// entity named, with its component cards, and one of the tree filtered.
// Name an entity as id:Card to scroll its inspector to that card.
// --cards id/Card,... also saves each of those cards alone, as the page
// shows it at #/card/id/Card.
// Start the editor on a copy of a world first, so nothing you click
// changes worlds/ (see AGENTS.md), then:
//
//   node editor/scripts/screenshots.mjs [--url http://127.0.0.1:4000] \
//     [--out /tmp/editor-shots] [--scale 1] [--entities foyer,clerk:Speaker] \
//     [--filter has:Speaker] [--cards clerk/StateMachine]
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
const url = args.url ?? "http://127.0.0.1:4000";
const out = args.out ?? "/tmp/editor-shots";
const scale = Number(args.scale ?? 2);
const entities = (args.entities ?? "foyer,clerk:Speaker,landing-west:Exit").split(",").filter(Boolean);
const filter = args.filter ?? "has:Speaker";
const cards = (args.cards ?? "clerk/StateMachine").split(",").filter(Boolean);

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
const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: scale });
const errors = [];
page.on("pageerror", (e) => errors.push(String(e)));
page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
const shot = async (name) => {
  const file = join(out, `${name}.png`);
  await page.screenshot({ path: file });
  console.log("saved", file);
};
try {
  await page.goto(url);
  await page.waitForSelector(".tree", { timeout: 10000 });
} catch (e) {
  console.error(`The editor isn't answering at ${url}; start it first (see AGENTS.md).\n${e.message}`);
  await browser.close();
  process.exit(1);
}
for (const spec of entities) {
  const [id, card] = spec.split(":");
  await page.goto(`${url}/#/entity/${encodeURIComponent(id)}`);
  await page.reload();
  await page.waitForSelector(".inspector h2");
  if (card) {
    await page.locator(`.inspector section.card[aria-label="${card}"]`).evaluate((el) => {
      const box = el.closest(".inspector");
      box.scrollTop += el.getBoundingClientRect().top - box.querySelector(".ihead").getBoundingClientRect().bottom - 12;
    });
  }
  await page.waitForTimeout(300);
  await shot(`entity-${id}`);
}
if (filter) {
  await page.fill('input[aria-label="Filter entities"]', filter);
  await page.waitForTimeout(300);
  await shot("filter");
}
for (const spec of cards) {
  const [id, type] = spec.split("/");
  await page.goto(`${url}/#/card/${encodeURIComponent(id)}/${type}`);
  await page.reload();
  await page.waitForSelector(".solo .card");
  await page.waitForTimeout(500);
  const file = join(out, `card-${id}-${type}.png`);
  await page.screenshot({ path: file, fullPage: true });
  console.log("saved", file);
}
await browser.close();
if (errors.length) {
  console.error("page errors:\n" + errors.join("\n"));
  process.exit(1);
}
