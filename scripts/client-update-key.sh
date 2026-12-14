#!/bin/sh
# Makes the key pair that signs client updates (see docs/client-updates.md).
#   client/boot/update_key.pub   the public key, built into every client: commit it
#   CLIENT_UPDATE_SIGNING_KEY    the private key, as a GitHub Actions secret
# The private key is also saved to $HOME/hotel-bellweather-update-key.pem.
# Keep that file somewhere safe and off GitHub: a client only accepts updates
# signed with the key it was built with, so replacing the key means everyone
# downloads the client again.
set -eu
cd "$(dirname "$0")/.."
private="$HOME/hotel-bellweather-update-key.pem"
public="client/boot/update_key.pub"
if [ -e "$private" ]; then
	echo "$private already exists; not replacing it." >&2
	exit 1
fi
umask 077
openssl genrsa -out "$private" 3072 2>/dev/null
openssl rsa -in "$private" -pubout -out "$public" 2>/dev/null
chmod 644 "$public"
echo "Wrote $public (commit it) and $private (keep it safe)."
if command -v gh >/dev/null 2>&1; then
	gh secret set CLIENT_UPDATE_SIGNING_KEY < "$private"
	echo "Set the CLIENT_UPDATE_SIGNING_KEY secret."
else
	echo "Now add the private key as the CLIENT_UPDATE_SIGNING_KEY repository secret:"
	echo "  gh secret set CLIENT_UPDATE_SIGNING_KEY < $private"
fi
