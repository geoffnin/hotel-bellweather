# DigitalOcean Droplet setup

Build the server for the Droplet's Linux architecture. It needs no C compiler.

```sh
CGO_ENABLED=0 go build -o bin/hotel-server ./cmd/server
```

Install the binary at `/opt/bellweather/hotel-server` and copy `worlds/hotel` to `/opt/bellweather/worlds/hotel`. Create a dedicated `bellweather` service user. Install the example systemd unit and enable it with `sudo systemctl enable --now bellweather.service`. Games live in Firestore: set `GOOGLE_CLOUD_PROJECT` in the unit, and give the host credentials for a service account that can use Firestore.

Point a DNS name at the Droplet. Replace `hotel.example.com` in the example Caddy configuration and load it into Caddy. Allow ports 80 and 443 for TLS and keep the game process on loopback. Connect clients using `wss://YOUR_DOMAIN/ws`.

Check `https://YOUR_DOMAIN/health`, then use the headless playtest from the repository README. The server keeps its games under `deployments/production` (its `-deployment` name) in Firestore and holds a lease on that document. A second server started with the same name waits up to `-lease-wait` (default 3.5 minutes) for the first to stop, then exits instead of sharing the games. A server that stops cleanly releases the lease at once; one that crashes blocks the name for at most 3 minutes. Firestore also keeps a copy of each world version that a saved game still uses, so a deploy that changes world content lets existing games finish on their original content while new games use the new content. Saved games from the earlier SQLite releases are not migrated.
