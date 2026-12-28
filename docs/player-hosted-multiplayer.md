# Player-hosted games

Games run on the players' own computers. The desktop client carries the Go
server and starts it on 127.0.0.1; friends reach a hosted game through a
small Cloudflare relay. There are no game servers to run. Decided 2026-12-15
(see [decisions.md](decisions.md)); the full evaluation, with costs and
risks, is in the owner's planning doc.

## Steps

1. **Solo play on a local server** (done). A release bundles
   `server/bellweather-server`, `server/worlds/` and the dialogue model
   next to the client. `LocalServer` (client/src/model/local_server.gd)
   starts it with `-addr 127.0.0.1:0 -exit-with-stdin`, reads the port from
   its `ready` line and connects as to any server. The server exits when its
   standard input closes, so it never outlives the client, even after a
   crash. `--server=local` is the default when the server is bundled.
2. **Updates carry the server** (done). The signed update manifest lists a
   zip per platform with the server and worlds; the client runs the
   downloaded copy for its build instead of the bundled one, so everyone
   plays the same version (see [client-updates.md](client-updates.md)).
3. **The relay, hosting and joining by code** (done). A Cloudflare Worker with one
   Durable Object per hosted game, named by its invite code:
    - The host's server registers the game (getting the code and a secret
      host token) and keeps a control WebSocket open to the object.
    - A guest connects to the object with the code, using the normal game
      protocol. The object tells the host, whose server dials one WebSocket
      back per guest; the object copies frames between the two.
    - Dialed-back connections go straight into the server's peer code,
      marked remote. A remote player may only log in, join the shared game
      and resume; the server enforces this, not the client.
    - Free plan: past its daily limits new joins fail until the next UTC
      day; nothing is billed.
    - The server's `-relay URL` turns it on (the client passes its
      `--relay`, default `LaunchOptions.DEFAULT_RELAY`, the deployed
      relay at `https://bellweather-relay.geoff-nin.workers.dev`). The host types
      `share` in a game and gets the online code; `internal/relay` registers
      the game and keeps the control socket. A friend types `join CODE` on
      their title screen, and their client connects to the relay instead of
      their own server. A code the relay doesn't know, or a host who is
      offline, puts them back on their own server.
    - Test it end to end with `cd relay && npx wrangler dev`, then
      `HOTEL_RELAY_URL=http://127.0.0.1:8787 go test ./tests/e2e -run TestRelay`,
      or the client's `host` and `guest` screenshot scenarios.
      `make e2e-networks` (tests/networks/) plays those two scenarios in
      containers on two networks that reach only the relay, the guest with
      no server of its own; CI runs it (networks.yml).
4. **Switch off the VMs.** The `deploy/` scripts, the Deploy workflow and the
   drain reconnect path (only the blue/green proxy used it) are removed.

## Limits

- A game lives on the host's computer and ends when the host quits.
- The host can read and change the world files. Fine for friends.
- TLS ends at Cloudflare, so the relay could read game traffic.
