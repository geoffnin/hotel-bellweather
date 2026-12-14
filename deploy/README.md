# Hosting on two VMs: dev and play

The game runs on two plain Linux VMs (Google Compute Engine today, but any Ubuntu or
Debian machine works): `dev.hotelbellweather.com` and `play.hotelbellweather.com`. Each
has Caddy for TLS in front of the server's Docker container. There is no load balancer,
registry, database or Terraform. The scripts here do everything over SSH. GitHub Actions
runs them for you (the **Deploy** workflow), and you can run the same scripts from your
own machine with `ssh` and Docker.

| Script | Runs | Does |
|---|---|---|
| `setup.sh HOST DOMAIN` | once per VM (safe to repeat) | Docker, firewall, swap, Caddy for `DOMAIN` |
| `deploy.sh HOST [IMAGE]` | each release | builds `HEAD`, uploads it, swaps it in |
| `status.sh HOST` | any time | which slot is live, what's draining, images kept |
| `collect-events.sh HOST [DIR]` | any time | copies the event log down to `DIR` (default `events/`) |

`HOST` is anything `ssh` accepts, such as `deploy@dev.hotelbellweather.com` or a `Host`
alias from `~/.ssh/config`. The SSH user must be root or have passwordless `sudo`; the
scripts run their remote commands through `sudo -n`.

## Through GitHub

The [Deploy workflow](../.github/workflows/deploy.yml) has two targets, each a GitHub
environment with its own settings:

- **dev**: every push to `main` deploys here (except client-only and docs-only changes).
- **play**: pushing a tag that starts with `play/` deploys that commit here, for example
  `git tag play/v1 && git push origin play/v1`. A manual run works too.

From **Actions → Deploy → Run workflow** pick the target and one of `deploy`, `setup`,
`status`, `collect-events` (the event log comes back as a workflow artifact), or `deploy`
with an image tag to roll back. Each run's summary shows the script's output. Runs queue
one at a time per target. A target whose environment has no `DEPLOY_HOST` is skipped.

## First time

### The VMs (Google Compute Engine)

- **Image:** Ubuntu 24.04 LTS or Debian 12. Not Container-Optimized OS: it has no `apt`.
- **Size:** e2-micro (1 GB) is enough; `setup.sh` adds 1 GB of swap so two servers fit
  during a deploy's drain.
- **Static IP:** reserve the external IP (VPC network → IP addresses → Reserve). An
  ephemeral IP changes when the VM stops, which breaks DNS and the pinned host key.
- **DNS:** an A record per name pointing at that VM's IP.
- **Firewall (VPC rules):** allow TCP 22, 80 and 443 from `0.0.0.0/0` to both VMs.
  22 must be open to the internet because GitHub's runners have no fixed addresses; only
  the deploy key can log in. 80 is needed for Let's Encrypt and the HTTPS redirect. UDP
  443 (HTTP/3) is optional. `setup.sh` also turns on `ufw` with the same three ports;
  the two firewalls stack, and a port must be open in both.
- **OS Login:** leave it off (the default), so SSH keys in instance metadata work.

### Settings

1. Make one deploy key on your machine: `ssh-keygen -t ed25519 -N '' -C deploy -f deploy_key`.
2. Add `deploy_key.pub` to each VM: **Compute Engine → VM instances → the VM → Edit →
   SSH Keys → Add item**, pasting the file's one line. GCP takes the user name from the
   key's comment (`deploy`), creates that user and gives it passwordless `sudo`.
3. Pin each VM's host key: `ssh-keyscan -t ed25519 dev.hotelbellweather.com` (and the
   same for `play`). Check the login works with `ssh -i deploy_key deploy@dev.hotelbellweather.com sudo -n true`.
4. In the repository's **Settings → Environments**, create `dev` and `play`. In each, add:
   - secret `DEPLOY_SSH_KEY`: the contents of `deploy_key`;
   - variable `DEPLOY_HOST`: `deploy@dev.hotelbellweather.com` (or `play`);
   - variable `DEPLOY_DOMAIN`: `dev.hotelbellweather.com` (or `play`);
   - variable `DEPLOY_KNOWN_HOSTS`: that VM's `ssh-keyscan` line.

   Then delete `deploy_key`. To require your approval before each play deploy, add
   yourself as a required reviewer on the `play` environment.
5. For each target, run the workflow with `setup`, then with `deploy`. Caddy fetches a
   certificate once DNS resolves; the deploy run checks `https://DOMAIN/health` at the end.
   If a deploy reports that Docker is missing, run `setup` for that target before retrying.

Clients connect to `wss://dev.hotelbellweather.com/ws` or `wss://play.hotelbellweather.com/ws`.

From your own machine the same steps are
`deploy/setup.sh deploy@dev.hotelbellweather.com dev.hotelbellweather.com` and
`deploy/deploy.sh deploy@dev.hotelbellweather.com`.

## What a deploy does

`deploy/deploy.sh HOST` builds the `server` image for linux/amd64, tagged with the
commit (plus `-dirty-<time>` if you have uncommitted changes), streams it to the VM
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

To roll back, redeploy an image that's still on the VM (the last five are kept):
run the workflow with that tag, or `deploy/deploy.sh deploy@dev.hotelbellweather.com bellweather:1a2b3c4`.
`status` lists them.

## Event log

Each server writes its event log under `/var/lib/bellweather/events` on the VM.
The workflow's `collect-events` action, or `deploy/collect-events.sh HOST` locally,
copies them down with `rsync`; run it as often as you like. Nothing is deleted on the VM yet; a 10 GB disk holds plenty for now.

## Debugging

`ssh deploy@dev.hotelbellweather.com`, then `sudo docker ps -a`, `sudo docker logs bellweather-a` (or `-b`) and
`journalctl -u caddy`. Caddy's config is `/etc/bellweather/Caddyfile`; edit
[`Caddyfile`](Caddyfile) here and rerun `setup.sh` to change it (that restarts Caddy,
which drops open connections).
