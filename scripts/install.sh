#!/usr/bin/env bash
# Installs or updates Molo with docker compose in deploy/ next to this script.
# Safe to run again: an existing session_key is never replaced and .env keeps
# every value not passed on the command line. See docs/install.md.
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: scripts/install.sh [options]

  --domain NAME            built-in HTTPS from Let's Encrypt for NAME (ports 80 and 443)
  --email ADDRESS          contact for Let's Encrypt expiry notices (optional)
  --public-url URL         without --domain: the panel's address, e.g. behind your own proxy
  --trusted-proxies CIDRS  reverse proxies whose X-Forwarded-For is believed (comma-separated)
  --bind ADDRESS           host address to publish on (default 0.0.0.0; 127.0.0.1 behind a local proxy)
  --port N                 host HTTP port (default 80)
  --slots N                devices running at once (default 2)
  --image IMAGE            molo image (default ghcr.io/holtdroid/molo:latest; env MOLO_IMAGE)
  --skip-doctor            don't stop when molo doctor reports a failed check
EOF
}

log() { printf '\033[1m==> %s\033[0m\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
die() {
  printf 'error: %s\n' "$*" >&2
  exit 1
}

domain="" email="" public_url="" proxies="" bind="" port="" slots="" image="${MOLO_IMAGE:-}" skip_doctor=0
while [ $# -gt 0 ]; do
  case "$1" in
    --domain) domain="${2:?}"; shift 2 ;;
    --email) email="${2:?}"; shift 2 ;;
    --public-url) public_url="${2:?}"; shift 2 ;;
    --trusted-proxies) proxies="${2:?}"; shift 2 ;;
    --bind) bind="${2:?}"; shift 2 ;;
    --port) port="${2:?}"; shift 2 ;;
    --slots) slots="${2:?}"; shift 2 ;;
    --image) image="${2:?}"; shift 2 ;;
    --skip-doctor) skip_doctor=1; shift ;;
    -h | --help) usage; exit 0 ;;
    *) usage >&2; die "unknown option $1" ;;
  esac
done

DIR="$(cd "$(dirname "$0")/../deploy" && pwd)"
cd "$DIR"

command -v docker >/dev/null 2>&1 ||
  die "Docker is not installed: on Ubuntu 'apt install docker.io docker-compose-v2', on Debian Docker's own apt repository (docs/install.md)"
docker info >/dev/null 2>&1 || die "can't reach the Docker daemon: run as root or as a member of the docker group"
docker compose version >/dev/null 2>&1 || die "the docker compose plugin is missing: apt install docker-compose-v2 (Ubuntu) or docker-compose-plugin (Docker's repository)"

set_env() {
  local key="$1" value="$2"
  case "$value" in *$'\n'*) die "$key: newlines are not allowed" ;; esac
  awk -v k="$key" -v v="$value" -F= '
    $1 == k { if (!done) print k "=" v; done = 1; next }
    { print }
    END { if (!done) print k "=" v }
  ' .env >.env.tmp
  cat .env.tmp >.env
  rm .env.tmp
}

if [ ! -f .env ]; then
  if [ -z "$domain" ] && [ -z "$public_url" ]; then
    if [ -t 0 ]; then
      read -r -p "Domain for built-in HTTPS (empty to run behind your own proxy or on plain HTTP): " domain
      [ -n "$domain" ] || read -r -p "Panel address (e.g. https://molo.example.com or http://192.0.2.10): " public_url
    fi
    [ -n "$domain" ] || [ -n "$public_url" ] || { usage >&2; die "pass --domain or --public-url"; }
  fi
  cp .env.example .env
  chmod 600 .env
  log "wrote $DIR/.env"
fi

if [ -n "$domain" ]; then
  set_env MOLO_PUBLIC_URL "https://$domain"
  set_env MOLO_TLS__AUTOCERT__DOMAINS "$domain"
  set_env COMPOSE_FILE "compose.yaml:compose.tls.yaml"
elif [ -n "$public_url" ]; then
  set_env MOLO_PUBLIC_URL "$public_url"
  set_env MOLO_TLS__AUTOCERT__DOMAINS ""
  set_env COMPOSE_FILE "compose.yaml"
fi
[ -z "$email" ] || set_env MOLO_TLS__AUTOCERT__EMAIL "$email"
[ -z "$proxies" ] || set_env MOLO_TRUSTED_PROXIES "$proxies"
[ -z "$bind" ] || set_env MOLO_BIND "$bind"
[ -z "$port" ] || set_env MOLO_HTTP_PORT "$port"
[ -z "$slots" ] || set_env MOLO_SLOTS "$slots"
[ -z "$image" ] || set_env MOLO_IMAGE "$image"
if [ -S /var/run/docker.sock ]; then
  set_env DOCKER_GID "$(stat -c %g /var/run/docker.sock)"
fi

env_value() { awk -F= -v k="$1" '$1 == k { sub(/^[^=]*=/, ""); v = $0 } END { print v }' .env; }
image="$(env_value MOLO_IMAGE)"
image="${image:-ghcr.io/holtdroid/molo:latest}"

if [ -s session_key ]; then
  log "keeping the existing session_key"
else
  log "generating session_key"
  (umask 077 && od -An -tx1 -N32 /dev/urandom | tr -d ' \n' >session_key)
  printf '\n' >>session_key
fi
if [ "$(id -u)" = 0 ]; then
  chown 65532:65532 session_key
  chmod 400 session_key
else
  chmod 644 session_key
  warn "not root: session_key is world-readable so the server (uid 65532) can read it; run as root to restrict it"
fi

if docker image inspect "$image" >/dev/null 2>&1; then
  log "using the local image $image"
else
  log "pulling $image"
  docker pull "$image" || die "can't pull $image: for a private package run 'docker login ghcr.io' first"
fi

log "molo doctor"
tmp="$(mktemp -d "$DIR/.doctor.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT
cid="$(docker create "$image")"
docker cp "$cid:/usr/local/bin/molo" "$tmp/molo" >/dev/null
docker rm "$cid" >/dev/null
[ "$(id -u)" = 0 ] || warn "not root: doctor skips the binder mount test"
if ! "$tmp/molo" doctor --slots "$(env_value MOLO_SLOTS)"; then
  [ "$skip_doctor" = 1 ] || die "fix the failed checks above, or pass --skip-doctor"
  warn "continuing despite failed checks (--skip-doctor)"
fi

log "docker compose up"
docker compose up -d --no-build --remove-orphans

server="$(docker compose ps -q server)"
for i in $(seq 1 60); do
  status="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{end}}' "$server" 2>/dev/null || true)"
  [ "$status" = healthy ] && break
  [ "$i" = 60 ] && { docker compose logs --tail 50 server provider; die "the server didn't become healthy"; }
  sleep 2
done

url="$(env_value MOLO_PUBLIC_URL)"
log "Molo is running at $url"
if link="$(docker compose exec -T server molo owner setup-link 2>/dev/null)"; then
  printf '\nOpen this link within 24 hours to create the owner:\n\n  %s\n\n' "$link"
else
  printf '\nThe owner already exists. A new sign-in link, if you need one:\n  cd %s && docker compose exec server molo owner recover\n\n' "$DIR"
fi
if [ -n "$(env_value MOLO_TLS__AUTOCERT__DOMAINS)" ]; then
  printf 'HTTPS: the certificate is issued on the first visit; ports 80 and 443 must be open and the domain must point here.\n'
fi
