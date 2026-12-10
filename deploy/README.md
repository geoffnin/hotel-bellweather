# DigitalOcean Droplet setup

Build the server for the Droplet's Linux architecture. It needs no C compiler.

```sh
CGO_ENABLED=0 go build -o bin/hotel-server ./cmd/server
```

Install the binary at `/opt/bellweather/hotel-server` and copy `worlds/hotel` to `/opt/bellweather/worlds/hotel`. Create a dedicated `bellweather` service user. Install the example systemd unit and enable it with `sudo systemctl enable --now bellweather.service`. The server keeps nothing on disk: games and reconnect tokens live in memory, so a restart ends every game.

Point a DNS name at the Droplet. Replace `hotel.example.com` in the example Caddy configuration and load it into Caddy. Allow ports 80 and 443 for TLS and keep the game process on loopback. Connect clients using `wss://YOUR_DOMAIN/ws`.

Check `https://YOUR_DOMAIN/health`, then use the headless playtest from the repository README. To restart for a deploy, stop the service normally (`systemctl stop` or `restart` sends SIGTERM). The server then drains: it refuses new players, games and seats, tells seated players how long they have before their game ends and is lost, lets a seated player who drops reconnect, and disconnects anyone without a game. It exits when the last player leaves or after `-drain` (default 15 minutes), whichever comes first. `/health` returns 503 with `"status":"draining"` meanwhile. A second SIGTERM, or systemd's `TimeoutStopSec`, closes it at once.
