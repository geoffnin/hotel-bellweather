#!/bin/bash
# Deploys an image digest to one environment on the game VM and waits for the result.
# Usage: deploy.sh staging|production IMAGE@sha256:...
# Needs: gcloud signed in as the deployer, GCP_PROJECT_ID, GCP_ZONE, GCP_VM and DOMAIN.
set -euo pipefail

env_name=$1
image=$2
: "${GCP_PROJECT_ID:?}" "${GCP_ZONE:?}" "${GCP_VM:?}" "${DOMAIN:?}"

echo "Deploying $image to $env_name"
gcloud compute instances add-metadata "$GCP_VM" --project "$GCP_PROJECT_ID" --zone "$GCP_ZONE" \
	--metadata "bellweather-image-$env_name=$image"

# The VM's watcher pulls the image, starts it beside the running server, checks /health,
# starts the old server's drain and reports here. Pull plus start takes a minute or two.
result=
for _ in $(seq 1 120); do
	result=$(gcloud compute instances get-guest-attributes "$GCP_VM" --project "$GCP_PROJECT_ID" \
		--zone "$GCP_ZONE" --query-path "bellweather/$env_name" --format 'value(value)' 2>/dev/null || true)
	case "$result" in
	"ok $image") break ;;
	"failed $image"*)
		echo "::error::The VM refused the deploy: ${result#failed "$image": }. The previous server is still serving."
		exit 1
		;;
	esac
	sleep 5
done
if [ "$result" != "ok $image" ]; then
	echo "::error::No report from the VM after 10 minutes (last: ${result:-none}). Check the watcher: journalctl -u bellweather-watcher@$env_name"
	exit 1
fi

# Caddy checks each slot every 2 seconds, so the public endpoint follows within a few seconds.
for _ in $(seq 1 15); do
	if curl -fsS --max-time 5 "https://$DOMAIN/health"; then
		echo
		echo "$env_name is serving $image" | tee -a "$GITHUB_STEP_SUMMARY"
		exit 0
	fi
	sleep 2
done
echo "::error::https://$DOMAIN/health is not answering, although the VM reports the new server healthy."
exit 1
