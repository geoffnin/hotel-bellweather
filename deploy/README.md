# DigitalOcean Droplet setup

Build the server for the Droplet's Linux architecture with CGO enabled. Building on the Droplet is one option if the toolchain is installed there.

```sh
CGO_ENABLED=1 go build -o bin/hotel-server ./cmd/server
```

Install the binary at `/opt/bellweather/hotel-server` and copy `worlds/hotel` to `/opt/bellweather/worlds/hotel`. Create a dedicated `bellweather` service user. Install the example systemd unit and enable it with `sudo systemctl enable --now bellweather.service`. The unit manages the writable SQLite directory under `/var/lib/bellweather`.

Point a DNS name at the Droplet. Replace `hotel.example.com` in the example Caddy configuration and load it into Caddy. Allow ports 80 and 443 for TLS and keep the game process on loopback. Connect clients using `wss://YOUR_DOMAIN/ws`.

Check `https://YOUR_DOMAIN/health`, then use the headless playtest from the repository README. For backups, use SQLite's `.backup` command or the SQLite backup API so the copy includes committed changes in WAL mode. Both work while the server is running. The server holds a lock on `hotel.sqlite.lock` beside the database, so a second server started on the same database exits instead of sharing it. Don't back up or restore that lock file. The database also keeps a copy of each world version that a saved game still uses, so a deploy that changes world content lets existing games finish on their original content while new games use the new content. When upgrading from a release without this feature, start the new release once on the unchanged world first, so it can archive the content of existing saved games; edit the world only after that start succeeds.
