#!/bin/bash
# Prepares a fresh Ubuntu or Debian VM to run the game server. Safe to run again.
#   deploy/setup.sh deploy@dev.example.com dev.example.com
# The SSH user is root or has passwordless sudo (a GCP metadata SSH key gives both).
# Installs Docker and a firewall (SSH, HTTP, HTTPS only), adds 1 GB of swap so two
# servers fit in memory during a drain, and starts Caddy for the domain.
set -euo pipefail

host=${1:?usage: deploy/setup.sh user@host domain}
domain=${2:?usage: deploy/setup.sh user@host domain}
here=$(cd "$(dirname "$0")" && pwd)

ssh "$host" sudo -n install -D -m 644 /dev/stdin /etc/bellweather/Caddyfile <"$here/Caddyfile"
ssh "$host" sudo -n bash -s -- "$domain" <<'REMOTE'
set -euo pipefail
domain=$1
export DEBIAN_FRONTEND=noninteractive

apt-get update -q
apt-get install -y -q ufw rsync curl
command -v docker >/dev/null || apt-get install -y -q docker.io
systemctl enable --now docker

ufw allow OpenSSH >/dev/null
ufw allow 80/tcp >/dev/null
ufw allow 443 >/dev/null
ufw --force enable >/dev/null

if [ ! -f /swapfile ]; then
	fallocate -l 1G /swapfile
	chmod 600 /swapfile
	mkswap /swapfile >/dev/null
	echo '/swapfile none swap sw 0 0' >>/etc/fstab
fi
swapon /swapfile 2>/dev/null || true

mkdir -p /var/lib/bellweather/events /var/lib/caddy
echo "DOMAIN=$domain" >/etc/bellweather/caddy.env

cat >/etc/systemd/system/caddy.service <<'UNIT'
[Unit]
Description=Caddy, TLS and routing to the game server slots
Wants=docker.service
After=docker.service

[Service]
ExecStartPre=-/usr/bin/docker rm -f caddy
ExecStart=/usr/bin/docker run --rm --name caddy --network host \
  --env-file /etc/bellweather/caddy.env \
  -v /etc/bellweather/Caddyfile:/etc/caddy/Caddyfile:ro \
  -v /var/lib/caddy:/data \
  caddy:2
ExecStop=/usr/bin/docker stop caddy
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable caddy >/dev/null 2>&1
# A restart drops open WebSockets; it only matters when players are on.
systemctl restart caddy
echo "Server ready. Caddy serves $domain once its DNS A record points here."
REMOTE
