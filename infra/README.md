# Google Cloud infrastructure

Everything the game server runs on, described in Terraform and applied by Google
Cloud's Infrastructure Manager. The full design and its reasons are in the deploy plan
(linked from the pull request that added this directory).

| File | What it holds |
| --- | --- |
| `main.tf` | APIs, Artifact Registry, network and firewall, static IP, the e2-micro VM |
| `iam.tf` | The VM's service account, Workload Identity Federation for GitHub Actions, and the four GitHub identities |
| `monitoring.tf` | Alert email, uptime check on production `/health`, $5 budget |
| `vm/` | What the VM runs at boot: cloud-init, the Caddyfile and the deploy watcher |
| `bootstrap.sh` | The one-time setup from a laptop |

## How a deploy works

The VM runs Container-Optimized OS. Caddy terminates TLS and routes each domain to
two container slots: production on ports 3000 and 3002, staging on 3001 and 3003.
A watcher per environment (`vm/watcher.sh`) waits on the instance metadata key
`bellweather-image-<environment>`.

1. A deploy job writes an image digest to that key. It can do nothing else on the VM.
2. The watcher pulls the image, starts it in the idle slot and waits for `/health`.
   If the new server never turns healthy, the watcher removes it and the old server
   keeps serving.
3. Otherwise the watcher sends the old server SIGTERM. It answers `/health` with 503,
   so Caddy's health checks (every 2 seconds) send new players to the new server. The
   old server keeps its connected players until they leave or `-drain 30m` runs out.
4. The watcher reports `ok <image>` or `failed <image>: <reason>` in the guest
   attribute `bellweather/<environment>`, which the deploy job waits for before checking
   the public `/health`.

A deploy that arrives during a drain ends that drain, so at most two servers run
per environment. A seated player who disconnects during a drain reconnects through
`/slot/<a|b>/ws`, a path Caddy routes straight to one slot without a health check;
the server announces its own path in the `draining` event (`-reconnect-path`).

Game state lives only in memory. A crash, a VM restart or the end of a drain loses
the games in that process.

## One-time setup

1. Create a project, link billing, and install `gcloud`.
2. Write `bellweather.tfvars` (keep it out of git):

   ```hcl
   project_id      = "your-project"
   region          = "us-west1"
   zone            = "us-west1-b"
   domain          = "hotel.example.com"
   staging_domain  = "staging.hotel.example.com"
   alert_email     = "you@example.com"
   billing_account = "XXXXXX-XXXXXX-XXXXXX"
   ```

3. Run `infra/bootstrap.sh your-project us-central1 XXXXXX-XXXXXX-XXXXXX bellweather.tfvars`.
   It creates the two accounts Terraform runs as (`infra-manager` to apply,
   `infra-preview` to plan read-only), the upload bucket, and the first deployment.
4. Point both domains' A records at the `vm_ip` output.
5. In the repository's settings:
   - **Variables:** `GCP_PROJECT_ID`, `GCP_REGION`, `GCP_ZONE`, `GCP_INFRA_LOCATION`
     (the location given to bootstrap.sh), plus every upper-case output
     (`GCP_WORKLOAD_IDENTITY_PROVIDER`, `GCP_BUILDER_SERVICE_ACCOUNT`,
     `GCP_DEPLOYER_SERVICE_ACCOUNT`, `GCP_INFRA_PLANNER_SERVICE_ACCOUNT`,
     `GCP_INFRA_APPLIER_SERVICE_ACCOUNT`, `GCP_IMAGE`, `GCP_VM`). `INFRA_INPUTS` holds
     the first five lines of the tfvars file above.
   - **Secrets:** `ALERT_EMAIL` and `GCP_BILLING_ACCOUNT`, so they stay out of public logs.
   - **Environments:**
     - `staging`: deployment branch `main`; variable `DOMAIN` = the staging domain.
     - `production`: required reviewer Geoff; deployment tags `server/v*`; variable
       `DOMAIN` = the production domain.
     - `infra`: required reviewer Geoff; deployment branch `main`.

   The environments' rules are what keep a branch from deploying: Google Cloud trusts
   any job that runs in the `staging`, `production` or `infra` environment.

## Day to day

- **Merge to main:** the Deploy workflow builds the image, attests it and deploys staging.
- **Publish a `server/v*` release:** after Geoff approves, the same image goes to production.
- **Roll back:** run the Deploy workflow by hand with an older `IMAGE@sha256:...`
  (Artifact Registry keeps the newest 10). For production, run it from a `server/v*` tag.
- **Change infra:** a pull request touching `infra/` gets an **Infra plan** check with
  the rendered plan in its summary; merging applies it after Geoff approves.
  Changes under `vm/` reach the VM's metadata at once but run only after a reboot:
  `gcloud compute instances reset bellweather --zone <zone>`. A reboot ends every game.
- **Debug on the VM:** `gcloud compute ssh bellweather --zone <zone> --tunnel-through-iap`,
  then `journalctl -u bellweather-watcher@production` or `docker ps`. Server and watcher
  logs are also in Cloud Logging.

## Known gaps to check on first use

- Nothing here has run against a real project yet. Expect small fixes on the first apply.
- The deploy needs the server's `-drain` and `-reconnect-path` flags from PR 12; merge that first.
- Watch memory on the e2-micro (1 GB) during overlapping drains.
- `infra_planner` and `infra_applier` hold `roles/config.admin`. Only pull requests
  from this repository's own branches can use the planner, and previews run as the
  read-only `infra-preview` account.
