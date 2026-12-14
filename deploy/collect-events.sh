#!/bin/bash
# Copies the server's event log from the server into a local folder. Run it any time:
# files already copied are skipped, and a file still being written is topped up next run.
#   deploy/collect-events.sh deploy@dev.example.com [events/]
set -euo pipefail
host=${1:?usage: deploy/collect-events.sh user@host [local-dir]}
dest=${2:-events}
mkdir -p "$dest"
rsync -az --rsync-path="sudo -n rsync" "$host:/var/lib/bellweather/events/" "$dest/"
