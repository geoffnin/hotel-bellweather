#!/bin/bash
# Shows what runs on the server: each slot's image and state, and the images kept for redeploys.
#   deploy/status.sh deploy@dev.example.com
set -euo pipefail
host=${1:?usage: deploy/status.sh user@host}
ssh "$host" sudo -n bash -s <<'REMOTE'
echo "active slot: $(cat /var/lib/bellweather/active 2>/dev/null || echo none)"
for slot in a b; do
	[ -f "/var/lib/bellweather/drain-$slot" ] || continue
	if [ "$(docker inspect -f '{{.State.Running}}' "bellweather-$slot" 2>/dev/null)" = true ]; then
		echo "slot $slot is draining"
	else
		echo "slot $slot finished draining (removed on the next deploy)"
	fi
done
docker ps -a --filter name=bellweather- --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}'
echo
docker images bellweather --format 'table {{.Repository}}:{{.Tag}}\t{{.CreatedSince}}'
REMOTE
