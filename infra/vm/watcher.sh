#!/bin/bash
# Deploys one environment (production or staging) of the game server, blue/green with a drain.
#
# A GitHub Actions deploy job writes an image digest to the instance metadata key
# bellweather-image-<environment>. This script waits on the metadata server for that
# key to change, then:
#   1. starts the new image in the idle slot and waits for its /health;
#   2. if it never turns healthy, removes it, and the old server keeps serving;
#   3. otherwise sends the old server SIGTERM. The old server refuses new players and
#      keeps its open games until their players leave or -drain runs out, then exits.
# Caddy sends new connections to the first healthy slot, so traffic moves on its own.
# A player who drops mid-drain reconnects through /slot/<slot>/ws, which the server
# announces in its draining event, and so reaches the draining server again.
# The outcome goes to the guest attribute bellweather/<environment>, which the deploy job reads.
set -uo pipefail

env_name=${1:?usage: watcher.sh production|staging}
case "$env_name" in
production) port_a=3000 port_b=3002 ;;
staging) port_a=3001 port_b=3003 ;;
*)
	echo "unknown environment: $env_name" >&2
	exit 2
	;;
esac

: "${IMAGE_PREFIX:?IMAGE_PREFIX must name the Artifact Registry image}"
drain=30m    # the server's own limit on a drain
stop_grace=1860 # seconds; after this the watcher kills a drain that is still running
health_wait=60  # seconds a new server gets to answer /health

metadata=http://metadata.google.internal/computeMetadata/v1/instance
state=/var/lib/bellweather/$env_name
mkdir -p "$state"

log() { echo "[$env_name] $*"; }
container() { echo "bellweather-$env_name-$1"; }
port() { if [ "$1" = a ]; then echo "$port_a"; else echo "$port_b"; fi; }
other() { if [ "$1" = a ]; then echo b; else echo a; fi; }
running() { [ "$(docker inspect -f '{{.State.Running}}' "$(container "$1")" 2>/dev/null)" = true ]; }

report() {
	log "$1"
	curl -fsS -X PUT -H 'Metadata-Flavor: Google' --data "$1" \
		"$metadata/guest-attributes/bellweather/$env_name" >/dev/null ||
		log "could not write the guest attribute"
}

# Removes finished drains, and kills any that outlived the grace period.
reap() {
	local slot started
	for slot in a b; do
		[ -f "$state/drain-$slot" ] || continue
		started=$(cat "$state/drain-$slot")
		if ! running "$slot"; then
			docker rm -f "$(container "$slot")" >/dev/null 2>&1
			rm -f "$state/drain-$slot"
			log "slot $slot finished draining"
		elif (($(date +%s) - started > stop_grace)); then
			docker rm -f "$(container "$slot")" >/dev/null 2>&1
			rm -f "$state/drain-$slot"
			log "slot $slot was still draining after ${stop_grace}s; killed it"
		fi
	done
}

start_drain() {
	local slot=$1
	# Without this, Docker would restart the server when it exits at the end of its drain.
	docker update --restart no "$(container "$slot")" >/dev/null
	date +%s >"$state/drain-$slot"
	docker kill --signal TERM "$(container "$slot")" >/dev/null
	log "slot $slot is draining"
}

deploy() {
	local image=$1 current new port i
	case "$image" in
	"$IMAGE_PREFIX"@sha256:*) ;;
	*)
		report "failed $image: only $IMAGE_PREFIX@sha256:... digests are deployed"
		return
		;;
	esac

	current=$(cat "$state/active" 2>/dev/null || true)
	if [ -n "$current" ] && running "$current" &&
		[ "$(docker inspect -f '{{.Config.Image}}' "$(container "$current")")" = "$image" ]; then
		report "ok $image"
		return
	fi

	if ! docker pull --quiet "$image" >/dev/null; then
		report "failed $image: pull failed"
		return
	fi

	new=a
	[ "$current" = a ] && new=b
	port=$(port "$new")
	# A drain still running in this slot ends now, so at most two servers run per environment.
	if docker inspect "$(container "$new")" >/dev/null 2>&1; then
		log "ending the drain in slot $new"
		docker rm -f "$(container "$new")" >/dev/null
	fi
	rm -f "$state/drain-$new"

	log "starting $image in slot $new on port $port"
	if ! docker run --detach --name "$(container "$new")" \
		--restart unless-stopped \
		--publish "127.0.0.1:$port:3000" \
		--label "bellweather.environment=$env_name" \
		"$image" \
		-world /opt/bellweather/worlds/hotel -addr 0.0.0.0:3000 -drain "$drain" -reconnect-path "/slot/$new/ws" >/dev/null; then
		docker rm -f "$(container "$new")" >/dev/null 2>&1
		report "failed $image: container did not start"
		return
	fi

	for ((i = 0; i < health_wait; i++)); do
		if curl -fsS --max-time 2 "http://127.0.0.1:$port/health" >/dev/null 2>&1; then
			echo "$new" >"$state/active"
			if [ -n "$current" ] && running "$current"; then
				start_drain "$current"
			fi
			report "ok $image"
			return
		fi
		running "$new" || break
		sleep 1
	done

	docker logs --tail 50 "$(container "$new")" 2>&1 | sed "s/^/[$env_name slot $new] /"
	docker rm -f "$(container "$new")" >/dev/null 2>&1
	report "failed $image: no healthy /health within ${health_wait}s"
}

key=bellweather-image-$env_name
etag=0
headers=$(mktemp)
trap 'rm -f "$headers"' EXIT
log "watching metadata key $key"
while true; do
	reap
	# Returns at once the first time, then when the key changes or after 60 seconds.
	value=$(curl -sS -D "$headers" -H 'Metadata-Flavor: Google' \
		"$metadata/attributes/$key?wait_for_change=true&last_etag=$etag&timeout_sec=60")
	status=$(awk 'NR == 1 { print $2 }' "$headers")
	case "$status" in
	200)
		next=$(awk 'tolower($1) == "etag:" { print $2 }' "$headers" | tr -d '\r')
		if [ "$next" != "$etag" ]; then
			etag=$next
			deploy "$value"
		fi
		;;
	404) sleep 30 ;; # nothing deployed to this environment yet
	*) sleep 5 ;;
	esac
done
