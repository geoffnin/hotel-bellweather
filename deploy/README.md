# Hosting on a DigitalOcean Droplet

The game runs on one Droplet: Caddy for TLS in front of the server's Docker container.
There is no load balancer, registry, database or Terraform. You deploy from your own
machine over SSH with the scripts here; each needs only `ssh`, and `deploy.sh` also Docker.

| Script | Runs | Does |
|---|---|---|
| `setup.sh HOST DOMAIN` | once per Droplet (safe to repeat) | Docker, firewall, swap, Caddy for `DOMAIN` |
| `deploy.sh HOST [IMAGE]` | each release | builds `HEAD`, uploads it, swaps it in |
| `status.sh HOST` | any time | which slot is live, what's draining, images kept |
| `collect-events.sh HOST [DIR]` | any time | copies the event log down to `DIR` (default `events/`) |

`HOST` is anything `ssh` accepts, such as `root@203.0.113.10` or a `Host` alias from `~/.ssh/config`.

## First time

1. Create a Droplet: Ubuntu 24.04 LTS, Basic, Regular CPU, 1 GB / $6 a month (two servers
   share memory during a deploy, so the 512 MB size is too small). Add your SSH key.
2. Point an A record for your domain (for example `play.example.com`) at the Droplet's IP.
3. Run `deploy/setup.sh root@IP play.example.com`. Caddy fetches a certificate once DNS resolves.
4. Run `deploy/deploy.sh root@IP`, then check `https://play.example.com/health`.

Clients connect to `wss://play.example.com/ws`.

## Deploying

`deploy/deploy.sh root@IP` builds the `server` image for linux/amd64, tagged with the
commit (plus `-dirty-<time>` if you have uncommitted changes), streams it to the Droplet
with `docker save | ssh docker load`, and runs [`remote/swap.sh`](remote/swap.sh) there:

1. The new server starts in the idle slot (ports 3000 and 3002, loopback only).
2. If it crashes or doesn't answer `/health` within 60 seconds, it is removed and the old
   server keeps serving. The script exits non-zero.
3. Otherwise the old server gets SIGTERM and drains: it refuses new players, tells seated
   players how long they have, and exits when they leave or after 30 minutes.

Caddy sends new connections to the first healthy slot, so nothing reloads. A player who
drops during a drain reconnects through `/slot/a/ws` or `/slot/b/ws`, which the server
names in its draining event. A deploy started while an older drain is still running in
the idle slot ends that drain at once.

To roll back, redeploy an image that's still on the Droplet (the last five are kept):
`deploy/deploy.sh root@IP bellweather:1a2b3c4`. `status.sh` lists them.

## Event log

Each server writes its event log under `/var/lib/bellweather/events` on the Droplet.
`deploy/collect-events.sh root@IP` copies new and grown files down with `rsync`; run it as
often as you like. Nothing is deleted on the Droplet yet; its 25 GB disk is plenty for now.

## Debugging

`ssh root@IP`, then `docker ps -a`, `docker logs bellweather-a` (or `-b`) and
`journalctl -u caddy`. Caddy's config is `/etc/bellweather/Caddyfile`; edit
[`Caddyfile`](Caddyfile) here and rerun `setup.sh` to change it (that restarts Caddy,
which drops open connections).
