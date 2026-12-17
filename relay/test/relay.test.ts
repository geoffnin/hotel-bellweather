import { SELF, env, evictDurableObject, runDurableObjectAlarm } from "cloudflare:test";
import { describe, expect, it } from "vitest";
import { MAX_GUESTS, normalizeCode } from "../src/codes";
import * as entry from "../src/index";
import type { Env } from "../src/index";

const GAMES = (env as unknown as Env).GAMES;

const BASE = "https://relay.test";

// A client WebSocket with its received messages and close, for tests.
class Socket {
  messages: string[] = [];
  closed: { code: number; reason: string } | null = null;
  private waiters: (() => void)[] = [];

  constructor(readonly ws: WebSocket) {
    ws.accept();
    ws.addEventListener("message", (e) => {
      this.messages.push(typeof e.data === "string" ? e.data : new TextDecoder().decode(e.data as ArrayBuffer));
      this.wake();
    });
    ws.addEventListener("close", (e) => {
      this.closed = { code: e.code, reason: e.reason };
      this.wake();
    });
  }

  send(text: string): void {
    this.ws.send(text);
  }

  async next(): Promise<string> {
    await this.until(() => this.messages.length > 0);
    return this.messages.shift()!;
  }

  async waitClosed(): Promise<{ code: number; reason: string }> {
    await this.until(() => this.closed !== null);
    return this.closed!;
  }

  private wake(): void {
    for (const w of this.waiters.splice(0)) w();
  }

  private async until(ok: () => boolean): Promise<void> {
    const deadline = Date.now() + 3000;
    while (!ok()) {
      if (Date.now() > deadline) throw new Error("timed out");
      await new Promise<void>((r) => {
        this.waiters.push(r);
        setTimeout(r, 50);
      });
    }
  }
}

async function open(path: string, token = ""): Promise<Response> {
  const headers: Record<string, string> = { Upgrade: "websocket" };
  if (token) headers.Authorization = `Bearer ${token}`;
  return SELF.fetch(BASE + path, { headers });
}

async function connect(path: string, token = ""): Promise<Socket> {
  const res = await open(path, token);
  expect(res.status).toBe(101);
  return new Socket(res.webSocket!);
}

async function host(): Promise<{ code: string; token: string; control: Socket }> {
  const res = await SELF.fetch(`${BASE}/v1/games`, { method: "POST" });
  expect(res.status).toBe(201);
  const { code, token } = (await res.json()) as { code: string; token: string };
  return { code, token, control: await connect(`/v1/host/${code}`, token) };
}

// A guest joins: returns the guest's socket and the host's pipe for it.
async function join(code: string, token: string, control: Socket): Promise<{ guest: Socket; pipe: Socket }> {
  const guest = await connect(`/v1/play/${code}`);
  const open = JSON.parse(await control.next()) as { type: string; id: string };
  expect(open.type).toBe("open");
  const pipe = await connect(`/v1/host/${code}/pipe/${open.id}`, token);
  return { guest, pipe };
}

describe("relay", () => {
  it("copies frames both ways between a guest and its pipe", async () => {
    const { code, token, control } = await host();
    expect(code).toMatch(/^[2-9A-HJ-NP-Z]{8}$/);
    const { guest, pipe } = await join(code, token, control);
    guest.send('{"op":"login"}');
    expect(await pipe.next()).toBe('{"op":"login"}');
    pipe.send('{"type":"result"}');
    expect(await guest.next()).toBe('{"type":"result"}');
  });

  it("holds what a guest sends before the host dials its pipe", async () => {
    const { code, token, control } = await host();
    const guest = await connect(`/v1/play/${code}`);
    guest.send("first");
    guest.send("second");
    const { id } = JSON.parse(await control.next()) as { id: string };
    await new Promise((r) => setTimeout(r, 50));
    const pipe = await connect(`/v1/host/${code}/pipe/${id}`, token);
    expect(await pipe.next()).toBe("first");
    expect(await pipe.next()).toBe("second");
  });

  it("keeps each guest on its own pipe", async () => {
    const { code, token, control } = await host();
    const a = await join(code, token, control);
    const b = await join(code, token, control);
    a.guest.send("from a");
    b.guest.send("from b");
    expect(await a.pipe.next()).toBe("from a");
    expect(await b.pipe.next()).toBe("from b");
  });

  it("closes the guest when its pipe closes, and the pipe when the guest leaves", async () => {
    const { code, token, control } = await host();
    const one = await join(code, token, control);
    one.pipe.ws.close(1000, "server stopped");
    expect((await one.guest.waitClosed()).code).toBe(4001);
    const two = await join(code, token, control);
    two.guest.ws.close(1000, "bye");
    await two.pipe.waitClosed();
  });

  it("keeps pipes up while the host's control socket reconnects", async () => {
    const { code, token, control } = await host();
    const { guest, pipe } = await join(code, token, control);
    control.ws.close(1000, "network change");
    await new Promise((r) => setTimeout(r, 50));
    guest.send("still here");
    expect(await pipe.next()).toBe("still here");
    const again = await connect(`/v1/host/${code}`, token);
    const g2 = await connect(`/v1/play/${code}`);
    expect(JSON.parse(await again.next()).type).toBe("open");
    g2.ws.close();
  });

  it("works after the game's object is evicted from memory", async () => {
    const { code, token, control } = await host();
    const { guest, pipe } = await join(code, token, control);
    await evictDurableObject(GAMES.get(GAMES.idFromName(code)));
    guest.send("after sleep");
    expect(await pipe.next()).toBe("after sleep");
  });

  it("refuses guests while the host is offline, and strangers as the host", async () => {
    const { code, token, control } = await host();
    expect((await open(`/v1/host/${code}`, "wrong")).status).toBe(403);
    expect((await open(`/v1/host/${code}`)).status).toBe(403);
    expect((await open(`/v1/host/${code}/pipe/00000000-0000-0000-0000-000000000000`, token)).status).toBe(404);
    control.ws.close();
    await new Promise((r) => setTimeout(r, 50));
    expect((await open(`/v1/play/${code}`)).status).toBe(503);
    expect((await open("/v1/play/ZZZZZZZZ")).status).toBe(404);
    expect((await open("/v1/play/nope")).status).toBe(404);
  });

  it("caps the guests in one game", async () => {
    const { code, control } = await host();
    for (let i = 0; i < MAX_GUESTS; i++) {
      await connect(`/v1/play/${code}`);
      await control.next();
    }
    expect((await open(`/v1/play/${code}`)).status).toBe(503);
  });

  it("forgets a game whose host stays away", async () => {
    const { code, control } = await host();
    control.ws.close();
    await new Promise((r) => setTimeout(r, 50));
    const game = GAMES.get(GAMES.idFromName(code));
    expect(await runDurableObjectAlarm(game)).toBe(true);
    expect((await open(`/v1/play/${code}`)).status).toBe(404);
  });

  it("lets the host close the game", async () => {
    const { code, token, control } = await host();
    const { guest } = await join(code, token, control);
    expect((await SELF.fetch(`${BASE}/v1/games/${code}`, { method: "DELETE" })).status).toBe(403);
    const res = await SELF.fetch(`${BASE}/v1/games/${code}`, { method: "DELETE", headers: { Authorization: `Bearer ${token}` } });
    expect(res.status).toBe(200);
    expect((await guest.waitClosed()).code).toBe(4004);
    expect((await open(`/v1/play/${code}`)).status).toBe(404);
  });

  it("reads codes the way people type them", () => {
    expect(normalizeCode("bell-7kq9")).toBe("BELL7KQ9");
    expect(normalizeCode("BELL 7KQ9")).toBe("BELL7KQ9");
    expect(normalizeCode("BELL7KQ0")).toBe("");
    expect(normalizeCode("short")).toBe("");
  });
});

describe("entry module", () => {
  it("exports only the Worker and its Durable Object", () => {
    // workerd refuses to start a Worker whose entry module exports anything
    // else, though these tests would still pass.
    expect(Object.keys(entry).sort()).toEqual(["Game", "default"]);
  });
});
