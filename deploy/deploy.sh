#!/bin/bash
# Builds the server image here, uploads it to the server over SSH, and swaps it in.
#   deploy/deploy.sh deploy@dev.example.com                     build HEAD and deploy it
#   deploy/deploy.sh deploy@dev.example.com bellweather:1a2b3c4  redeploy an image already there
# The swap is blue/green: the new server starts in the idle slot, and once it is
# healthy the old one drains (see deploy/remote/swap.sh). No registry is involved.
set -euo pipefail

host=${1:?usage: deploy/deploy.sh user@host [image]}
image=${2:-}
here=$(cd "$(dirname "$0")" && pwd)

ssh "$host" sudo -n bash -s <<'REMOTE'
if ! command -v docker >/dev/null; then
	echo "Docker is not installed on the server. Run the Deploy workflow's setup action for this target (or deploy/setup.sh HOST DOMAIN) before deploying." >&2
	exit 1
fi
REMOTE

if [ -z "$image" ]; then
	cd "$here/.."
	rev=$(git rev-parse --short HEAD)
	if [ -n "$(git status --porcelain)" ]; then
		rev="$rev-dirty-$(date +%Y%m%d%H%M%S)"
	fi
	image=bellweather:$rev
	docker build --platform linux/amd64 --target server -t "$image" .
	echo "uploading $image"
	docker save "$image" | gzip -1 | ssh "$host" 'gunzip | sudo -n docker load -q'
fi

ssh "$host" sudo -n bash -s -- "$image" <"$here/remote/swap.sh"
