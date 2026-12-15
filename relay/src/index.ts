// The relay that connects friends to a game hosted on a player's computer
// (docs/player-hosted-multiplayer.md). Everyone dials out to it, so nobody
// opens a port:
//
//   1. The host's game server registers a game (POST /v1/games) and gets an
//      invite code and a secret host token.
//   2. It keeps a control WebSocket open (/v1/host/CODE).
//   3. A guest connects to /v1/play/CODE with the normal game protocol. The
//      game's Durable Object tells the host "open ID" on the control socket.
//   4. The host's server dials /v1/host/CODE/pipe/ID, and the object copies
//      frames between the guest and that pipe, one pipe per guest.
//
// One Durable Object per game, named by its code. It sleeps between messages
// (the WebSocket hibernation API), so a quiet game costs nothing.

import { DurableObject } from "cloudflare:workers";

export interface Env {
  GAMES: DurableObjectNamespace<Game>;
}

// Invite codes: 8 characters with no 0/O or 1/I, about 40 bits.
const ALPHABET = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ";
const CODE_LENGTH = 8;
const CODE = /^[2-9A-HJ-NP-Z]{8}$/;
const PIPE_ID = /^[0-9a-f-]{36}$/;
// Guests at once in one game (a party is four; spare seats for reconnects).
export const MAX_GUESTS = 8;
// Guest messages held while the host dials the guest's pipe.
export const MAX_QUEUED = 64;
// A game whose host has been away this long is forgotten.
export const IDLE_MS = 6 * 60 * 60 * 1000;

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const url = new URL(request.url);
    const parts = url.pathname.split("/").filter((p) => p !== "");
    if (parts.length === 0) {
      return new Response("Hotel Bellweather relay\n");
    }
    if (parts[0] !== "v1") {
      return new Response("Not found\n", { status: 404 });
    }
    if (parts.length === 2 && parts[1] === "games" && request.method === "POST") {
      return register(env);
    }
    const code = normalizeCode(parts[2] ?? "");
    if (code === "") {
      return new Response("Not found\n", { status: 404 });
    }
    const game = env.GAMES.get(env.GAMES.idFromName(code));
    const inner = (path: string) => game.fetch(new Request(`https://game${path}`, request));
    if (parts[1] === "games" && parts.length === 3 && request.method === "DELETE") {
      return inner("/close");
    }
    if (parts[1] === "play" && parts.length === 3) {
      return inner("/play");
    }
    if (parts[1] === "host" && parts.length === 3) {
      return inner("/control");
    }
    if (parts[1] === "host" && parts.length === 5 && parts[3] === "pipe" && PIPE_ID.test(parts[4])) {
      return inner(`/pipe/${parts[4]}`);
    }
    return new Response("Not found\n", { status: 404 });
  },
};

// "bell-7kq9 m2xp" -> "BELL7KQ9" style: upper case, spaces and dashes dropped.
export function normalizeCode(raw: string): string {
  const code = decodeURIComponent(raw).toUpperCase().replace(/[\s-]/g, "");
  return CODE.test(code) ? code : "";
}

async function register(env: Env): Promise<Response> {
  const token = randomToken();
  const hash = await sha256(token);
  for (let i = 0; i < 5; i++) {
    const code = randomCode();
    const game = env.GAMES.get(env.GAMES.idFromName(code));
    const res = await game.fetch("https://game/register", { method: "POST", headers: { "x-token-hash": hash } });
    if (res.status === 201) {
      return Response.json({ code, token }, { status: 201 });
    }
  }
  return new Response("Couldn't find a free invite code\n", { status: 503 });
}

function randomCode(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(CODE_LENGTH));
  return Array.from(bytes, (b) => ALPHABET[b % ALPHABET.length]).join("");
}

function randomToken(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(32));
  return btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

async function sha256(text: string): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, "0")).join("");
}

type Attachment = { role: "control" } | { role: "guest"; id: string } | { role: "pipe"; id: string };

export class Game extends DurableObject<Env> {
  constructor(ctx: DurableObjectState, env: Env) {
    super(ctx, env);
    // The host's keepalive, answered without waking the object.
    ctx.setWebSocketAutoResponse(new WebSocketRequestResponsePair("ping", "pong"));
  }

  async fetch(request: Request): Promise<Response> {
    const path = new URL(request.url).pathname;
    if (path === "/register") {
      if (await this.ctx.storage.get("token")) {
        return new Response("Taken\n", { status: 409 });
      }
      await this.ctx.storage.put("token", request.headers.get("x-token-hash") ?? "");
      await this.ctx.storage.setAlarm(Date.now() + IDLE_MS);
      return new Response("Registered\n", { status: 201 });
    }
    if (!(await this.ctx.storage.get("token"))) {
      return new Response("No such game\n", { status: 404 });
    }
    if (path === "/play") {
      return this.play(request);
    }
    if (!(await this.isHost(request))) {
      return new Response("Not the host\n", { status: 403 });
    }
    if (path === "/close") {
      for (const ws of this.ctx.getWebSockets()) {
        safeClose(ws, 4004, "The host closed the game");
      }
      await this.ctx.storage.deleteAll();
      await this.ctx.storage.deleteAlarm();
      return new Response("Closed\n");
    }
    if (request.headers.get("Upgrade")?.toLowerCase() !== "websocket") {
      return new Response("Expected a WebSocket\n", { status: 426 });
    }
    if (path === "/control") {
      // A host that reconnects replaces its old control socket.
      for (const old of this.ctx.getWebSockets("control")) {
        safeClose(old, 4000, "Replaced by a new connection");
      }
      const pair = new WebSocketPair();
      this.accept(pair[1], ["control"], { role: "control" });
      await this.ctx.storage.deleteAlarm();
      return new Response(null, { status: 101, webSocket: pair[0] });
    }
    const id = path.startsWith("/pipe/") ? path.slice("/pipe/".length) : "";
    if (id === "" || this.ctx.getWebSockets(`guest:${id}`).length === 0) {
      return new Response("No such guest\n", { status: 404 });
    }
    if (this.ctx.getWebSockets(`pipe:${id}`).length > 0) {
      return new Response("Already connected\n", { status: 409 });
    }
    const pair = new WebSocketPair();
    this.accept(pair[1], [`pipe:${id}`], { role: "pipe", id });
    const queued = (await this.ctx.storage.get<(string | ArrayBuffer)[]>(`q:${id}`)) ?? [];
    for (const m of queued) {
      pair[1].send(m);
    }
    await this.ctx.storage.delete(`q:${id}`);
    return new Response(null, { status: 101, webSocket: pair[0] });
  }

  private async play(request: Request): Promise<Response> {
    if (request.headers.get("Upgrade")?.toLowerCase() !== "websocket") {
      return new Response("Expected a WebSocket\n", { status: 426 });
    }
    const control = this.ctx.getWebSockets("control")[0];
    if (!control) {
      return new Response("The host is offline\n", { status: 503 });
    }
    if (this.ctx.getWebSockets("guest").length >= MAX_GUESTS) {
      return new Response("The game is full\n", { status: 503 });
    }
    const id = crypto.randomUUID();
    const pair = new WebSocketPair();
    this.accept(pair[1], ["guest", `guest:${id}`], { role: "guest", id });
    control.send(JSON.stringify({ type: "open", id }));
    return new Response(null, { status: 101, webSocket: pair[0] });
  }

  async webSocketMessage(ws: WebSocket, message: string | ArrayBuffer): Promise<void> {
    const a = ws.deserializeAttachment() as Attachment;
    if (a.role === "pipe") {
      this.ctx.getWebSockets(`guest:${a.id}`)[0]?.send(message);
    } else if (a.role === "guest") {
      const pipe = this.ctx.getWebSockets(`pipe:${a.id}`)[0];
      if (pipe) {
        pipe.send(message);
        return;
      }
      // The host hasn't dialed this guest's pipe yet: hold the message.
      const queued = (await this.ctx.storage.get<(string | ArrayBuffer)[]>(`q:${a.id}`)) ?? [];
      if (queued.length >= MAX_QUEUED) {
        safeClose(ws, 4013, "The host isn't answering");
        return;
      }
      queued.push(message);
      await this.ctx.storage.put(`q:${a.id}`, queued);
    }
  }

  async webSocketClose(ws: WebSocket, code: number, reason: string): Promise<void> {
    await this.closed(ws);
  }

  async webSocketError(ws: WebSocket): Promise<void> {
    await this.closed(ws);
  }

  async alarm(): Promise<void> {
    if (this.ctx.getWebSockets("control").length > 0) {
      return;
    }
    for (const ws of this.ctx.getWebSockets()) {
      safeClose(ws, 4004, "The game is over");
    }
    await this.ctx.storage.deleteAll();
  }

  private async closed(ws: WebSocket): Promise<void> {
    const a = ws.deserializeAttachment() as Attachment | null;
    safeClose(ws, 1000, "");
    if (!a) {
      return;
    }
    if (a.role === "guest") {
      for (const p of this.ctx.getWebSockets(`pipe:${a.id}`)) {
        safeClose(p, 1000, "The guest left");
      }
      await this.ctx.storage.delete(`q:${a.id}`);
    } else if (a.role === "pipe") {
      // The guest's client reconnects and resumes its seat over a new pipe.
      for (const g of this.ctx.getWebSockets(`guest:${a.id}`)) {
        safeClose(g, 4001, "Lost the host's game");
      }
    } else if (this.ctx.getWebSockets("control").every((c) => c === ws)) {
      // Pipes stay up while the host's control socket reconnects; forget the
      // game only if the host stays away.
      if (await this.ctx.storage.get("token")) {
        await this.ctx.storage.setAlarm(Date.now() + IDLE_MS);
      }
    }
  }

  private accept(ws: WebSocket, tags: string[], attachment: Attachment): void {
    this.ctx.acceptWebSocket(ws, tags);
    ws.serializeAttachment(attachment);
  }

  private async isHost(request: Request): Promise<boolean> {
    const auth = request.headers.get("Authorization") ?? "";
    if (!auth.startsWith("Bearer ")) {
      return false;
    }
    const want = await this.ctx.storage.get<string>("token");
    return want !== undefined && want === (await sha256(auth.slice("Bearer ".length)));
  }
}

function safeClose(ws: WebSocket, code: number, reason: string): void {
  try {
    ws.close(code, reason);
  } catch {
    // Already closed.
  }
}
