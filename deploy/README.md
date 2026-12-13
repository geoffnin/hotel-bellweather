# Hosting on a DigitalOcean Droplet

The game runs on one Droplet: Caddy for TLS in front of the server's Docker container.
There is no load balancer, registry, database or Terraform. The scripts here do
everything over SSH. GitHub Actions runs them for you (the **Droplet** workflow), and
you can run the same scripts from your own machine with `ssh` and Docker.

| Script | Runs | Does |
|---|---|---|
| `setup.sh HOST DOMAIN` | once per Droplet (safe to repeat) | Docker, firewall, swap, Caddy for `DOMAIN` |
| `deploy.sh HOST [IMAGE]` | each release | builds `HEAD`, uploads it, swaps it in |
| `status.sh HOST` | any time | which slot is live, what's draining, images kept |
| `collect-events.sh HOST [DIR]` | any time | copies the event log down to `DIR` (default `events/`) |

`HOST` is anything `ssh` accepts, such as `root@203.0.113.10` or a `Host` alias from `~/.ssh/config`.

## Through GitHub

The [Droplet workflow](../.github/workflows/droplet.yml) deploys every push to `main`
(except client-only and docs-only changes). From **Actions → Droplet → Run workflow** you
can also pick `setup`, `status`, `collect-events` (the event log comes back as a workflow
artifact), or `deploy` with an image tag to roll back. Each run's summary shows the
script's output. Runs queue one at a time.

## First time

1. Make a deploy key on your machine: `ssh-keygen -t ed25519 -N '' -C github-deploy -f deploy_key`.
2. Create a Droplet: Ubuntu 24.04 LTS, Basic, Regular CPU, 1 GB / $6 a month (two servers
   share memory during a deploy, so the 512 MB size is too small). Add your own SSH key
   and `deploy_key.pub`.
3. Point an A record for your domain (for example `play.example.com`) at the Droplet's IP.
4. In the repository's **Settings → Secrets and variables → Actions**, add:
   - secret `DEPLOY_SSH_KEY`: the contents of `deploy_key` (then delete the file);
   - variable `DEPLOY_HOST`: `root@IP`;
   - variable `DEPLOY_DOMAIN`: `play.example.com`;
   - variable `DEPLOY_KNOWN_HOSTS`: the output of `ssh-keyscan -t ed25519 IP`, which pins
     the Droplet's host key.
5. Run the workflow with `setup`, then with `deploy`. Caddy fetches a certificate once DNS
   resolves; the deploy run checks `https://play.example.com/health` at the end.

Clients connect to `wss://play.example.com/ws`. To require your approval before each
deploy, add yourself as a required reviewer on the `production` environment.

From your own machine the same steps are `deploy/setup.sh root@IP play.example.com` and
`deploy/deploy.sh root@IP`.

## What a deploy does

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
run the workflow with that tag, or `deploy/deploy.sh root@IP bellweather:1a2b3c4`.
`status` lists them.

## Event log

Each server writes its event log under `/var/lib/bellweather/events` on the Droplet.
The workflow's `collect-events` action, or `deploy/collect-events.sh root@IP` locally,
copies them down with `rsync`; run it as often as you like. Nothing is deleted on the Droplet yet; its 25 GB disk is plenty for now.

## Debugging

`ssh root@IP`, then `docker ps -a`, `docker logs bellweather-a` (or `-b`) and
`journalctl -u caddy`. Caddy's config is `/etc/bellweather/Caddyfile`; edit
[`Caddyfile`](Caddyfile) here and rerun `setup.sh` to change it (that restarts Caddy,
which drops open connections).
