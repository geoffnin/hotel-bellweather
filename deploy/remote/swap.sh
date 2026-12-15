#!/bin/bash
# Runs on the server (deploy/deploy.sh pipes it over SSH). Swaps the game server to
# the image named in $1, blue/green with a drain:
#   1. starts the image in the idle slot and waits for its /health;
#   2. if it never turns healthy, removes it, and the old server keeps serving;
#   3. otherwise sends the old server SIGTERM. The old server refuses new players and
#      keeps its open games until their players leave or -drain runs out, then exits.
# Caddy sends new connections to the first healthy slot, so traffic moves on its own.
# A player who drops mid-drain reconnects through /slot/<slot>/ws, which the server
# announces in its draining event, and so reaches the draining server again.
# A drain still running in the idle slot (from the deploy before last) ends at once.
set -uo pipefail

image=${1:?usage: swap.sh image}
drain=30m      # the server's own limit on a drain; it exits by itself after this
health_wait=60 # seconds a new server gets to answer /health
keep_images=5  # older bellweather images are removed

state=/var/lib/bellweather
events=$state/events
mkdir -p "$events"

# One swap at a time: a second one could remove this one's new server mid-handoff.
exec 9>"$state/swap.lock"
flock -n 9 || {
	echo "FAILED: another deploy is running on this host" >&2
	exit 1
}

container() { echo "bellweather-$1"; }
port() { if [ "$1" = a ]; then echo 3000; else echo 3002; fi; }
running() { [ "$(docker inspect -f '{{.State.Running}}' "$(container "$1")" 2>/dev/null)" = true ]; }
fail() {
	echo "FAILED: $*" >&2
	exit 1
}

# Removes servers that finished draining.
for slot in a b; do
	if [ -f "$state/drain-$slot" ] && ! running "$slot"; then
		docker rm -f "$(container "$slot")" >/dev/null 2>&1
		rm -f "$state/drain-$slot"
		echo "slot $slot finished draining"
	fi
done

docker image inspect "$image" >/dev/null 2>&1 || fail "no image $image on this host"

current=$(cat "$state/active" 2>/dev/null || true)
if [ -n "$current" ] && running "$current" &&
	[ "$(docker inspect -f '{{.Image}}' "$(container "$current")")" = "$(docker image inspect -f '{{.Id}}' "$image")" ]; then
	echo "$image is already live in slot $current"
	exit 0
fi

new=a
[ "$current" = a ] && new=b
port=$(port "$new")
if docker inspect "$(container "$new")" >/dev/null 2>&1; then
	echo "ending the server still in slot $new"
	docker rm -f "$(container "$new")" >/dev/null
fi
rm -f "$state/drain-$new"

# The event log directory must be writable by the image's own user.
chown "$(docker run --rm --entrypoint id "$image" -u)" "$events"

echo "starting $image in slot $new on port $port"
docker run --detach --name "$(container "$new")" \
	--restart unless-stopped \
	--publish "127.0.0.1:$port:3000" \
	--volume "$events:/var/lib/bellweather/events" \
	"$image" \
	-world /opt/bellweather/worlds/hotel -worlds /opt/bellweather/worlds -addr 0.0.0.0:3000 -drain "$drain" \
	-reconnect-path "/slot/$new/ws" -telemetry-dir /var/lib/bellweather/events >/dev/null ||
	{
		docker rm -f "$(container "$new")" >/dev/null 2>&1
		fail "container did not start"
	}

healthy=
for ((i = 0; i < health_wait; i++)); do
	if curl -fsS --max-time 2 "http://127.0.0.1:$port/health" >/dev/null 2>&1; then
		healthy=1
		break
	fi
	# Docker restarts a server that exits; one restart means it crashed.
	running "$new" && [ "$(docker inspect -f '{{.RestartCount}}' "$(container "$new")")" = 0 ] || break
	sleep 1
done
if [ -z "$healthy" ]; then
	docker logs --tail 50 "$(container "$new")" 2>&1 | sed "s/^/[slot $new] /"
	docker rm -f "$(container "$new")" >/dev/null 2>&1
	fail "the new server did not become healthy (crashed or no /health within ${health_wait}s); the old server is still live"
fi

# The old server's state must be known for sure: if it kept serving unnoticed,
# recording the new slot would make a rerun skip the handoff.
slot_state() { docker ps -a --filter "name=^$(container "$1")\$" --format '{{.State}}'; }
if [ -n "$current" ]; then
	old_state=$(slot_state "$current") || fail "could not read slot $current's state; both slots may be up, rerun the deploy"
	case "$old_state" in
	running)
		# Without this, Docker would restart the old server when its drain ends.
		docker update --restart no "$(container "$current")" >/dev/null ||
			fail "could not hand over from slot $current; both slots are up, rerun the deploy"
		if ! docker kill --signal TERM "$(container "$current")" >/dev/null; then
			old_state=$(slot_state "$current") || old_state=unknown
			case "$old_state" in
			"" | exited | dead) ;;
			*) fail "could not signal slot $current ($old_state); both slots may be up, rerun the deploy" ;;
			esac
		fi
		date +%s >"$state/drain-$current"
		echo "slot $current is draining (up to $drain)"
		;;
	restarting)
		# It crashed, so it holds no games; make sure Docker doesn't bring it back.
		docker rm -f "$(container "$current")" >/dev/null ||
			fail "could not remove slot $current, which was crash-looping; rerun the deploy"
		echo "removed slot $current, which was crash-looping"
		;;
	"" | exited | dead | created) ;; # nothing there serves players
	*) fail "slot $current is $old_state; resolve it on the host, then rerun the deploy" ;;
	esac
fi
echo "$new" >"$state/active"
echo "live: $image in slot $new"

docker images bellweather --format '{{.Repository}}:{{.Tag}}' | tail -n +$((keep_images + 1)) |
	xargs -r docker rmi >/dev/null 2>&1 || true
