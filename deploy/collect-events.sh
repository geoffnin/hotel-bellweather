#!/bin/bash
# Copies the server's event log from the Droplet into a local folder. Run it any time:
# files already copied are skipped, and a file still being written is topped up next run.
#   deploy/collect-events.sh root@203.0.113.10 [events/]
set -euo pipefail
host=${1:?usage: deploy/collect-events.sh user@host [local-dir]}
dest=${2:-events}
mkdir -p "$dest"
rsync -az --info=stats1 "$host:/var/lib/bellweather/events/" "$dest/"
