# Relay

Connects friends to a game hosted on a player's computer. It is a Cloudflare
Worker with one Durable Object per hosted game, on the Workers Free plan.
The host's game server and the guests' clients both dial out to it, so nobody
opens a port. The design is in
[docs/player-hosted-multiplayer.md](../docs/player-hosted-multiplayer.md).

| Endpoint | Who | Does |
| --- | --- | --- |
| `POST /v1/games` | host's server | Registers a game: `{"code": "7KQ9M2XP", "token": "…"}` |
| `GET /v1/host/CODE` (WebSocket, `Authorization: Bearer TOKEN`) | host's server | Control socket: receives `{"type":"open","id":"…"}` per arriving guest; answers the text `ping` with `pong` |
| `GET /v1/host/CODE/pipe/ID` (WebSocket, bearer token) | host's server | The pipe for guest `ID`; frames are copied both ways |
| `GET /v1/play/CODE` (WebSocket) | guest's client | Joins: the normal game protocol, through the host's pipe |
| `DELETE /v1/games/CODE` (bearer token) | host's server | Closes the game and forgets it |

Codes are 8 characters without 0, O, 1 or I; dashes and spaces are ignored
and case doesn't matter. A game holds at most 8 guests. A guest's messages
wait (up to 64) until the host dials its pipe. If the host's control socket
drops, pipes stay up; a game whose host stays away for 6 hours is forgotten.
Past the Free plan's daily limits new connections fail until the next UTC
day; nothing is billed.

## Develop

```sh
make relay-test          # type check and test in Docker
cd relay && npm ci && npx wrangler dev   # run it on http://localhost:8787
```

## Deploy

The [Relay workflow](../.github/workflows/relay.yml) deploys on every push to
`main` that changes `relay/`, once it is set up:

1. Make a free Cloudflare account and put its account ID (on the Workers &
   Pages overview page) in `account_id` in `wrangler.jsonc`.
2. Create an API token (My Profile → API Tokens → Create Token → "Edit
   Cloudflare Workers" template).
3. In the repository's **Settings → Secrets and variables → Actions**, add
   the secret `CLOUDFLARE_API_TOKEN`.
4. Run **Actions → Relay → Run workflow** on `main` (or push a change). The
   log ends with the relay's address,
   `https://bellweather-relay.<your-subdomain>.workers.dev`.
5. Put that address in `DEFAULT_RELAY` in
   `client/src/core/launch_options.gd`, so released clients use it. It is
   `https://bellweather-relay.geoff-nin.workers.dev` now.

The entry module (`src/index.ts`) may export only the Worker and its
Durable Object class: workerd refuses to start one that exports anything
else, so limits and code parsing live in `src/codes.ts`.
