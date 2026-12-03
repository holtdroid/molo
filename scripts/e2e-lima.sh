#!/usr/bin/env bash
# Molo end to end in a Lima VM: scripts/e2e-lima.sh [all|up|smoke|doctor|logs|down]. See docs/e2e.md.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VM="${MOLO_LIMA_VM:-molo}"
PORT="${MOLO_E2E_PORT:-18080}"
HOLTDROID_DIR="${HOLTDROID_DIR:-$ROOT/../holtdroid}"
TEMPLATE_URL="https://raw.githubusercontent.com/holtdroid/holtdroid/main/deploy/docker/lima-holtdroid.yaml"
REDROID_IMAGE="${MOLO_E2E_REDROID_IMAGE:-ghcr.io/holtdroid/holtdroid-redroid:15}"
E2E="$ROOT/.e2e"
SRC="$ROOT"

log() { printf '\033[1m==> %s\033[0m\n' "$*" >&2; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

gocmd() {
  if command -v mise >/dev/null 2>&1; then (cd "$ROOT" && GOWORK=off mise exec -- go "$@"); else (cd "$ROOT" && GOWORK=off go "$@"); fi
}

vm() { limactl shell --workdir "$SRC" "$VM" -- "$@"; }

ensure_vm() {
  command -v limactl >/dev/null 2>&1 || die "limactl not found: brew install lima"
  local status
  status="$(limactl list --format '{{.Status}}' "$VM" 2>/dev/null || true)"
  case "$status" in
    Running) ;;
    "")
      local template="$TEMPLATE_URL"
      [ -f "$HOLTDROID_DIR/deploy/docker/lima-holtdroid.yaml" ] && template="$HOLTDROID_DIR/deploy/docker/lima-holtdroid.yaml"
      log "creating Lima VM $VM from $template"
      limactl start --yes --name="$VM" "$template"
      ;;
    *)
      log "starting Lima VM $VM"
      limactl start "$VM"
      ;;
  esac
}

ensure_src() {
  if limactl shell "$VM" -- test -f "$ROOT/go.mod" 2>/dev/null; then
    SRC="$ROOT"
    return
  fi
  SRC="/home/$(limactl shell "$VM" -- id -un).linux/molo-e2e-src"
  log "$ROOT isn't mounted in the VM: copying it to $SRC"
  limactl shell "$VM" -- sh -c "rm -rf '$SRC' && mkdir -p '$SRC'"
  tar -C "$ROOT" --exclude .git --exclude node_modules --exclude web/node_modules --exclude bin -cf - . |
    limactl shell "$VM" -- tar -C "$SRC" -xf -
}

holtdroid_module() {
  gocmd mod download -json github.com/holtdroid/holtdroid
}

prepare() {
  local mod info sha dir short
  mod="$(holtdroid_module)"
  info="$(printf '%s' "$mod" | sed -n 's/.*"Info": "\(.*\)",*$/\1/p' | head -1)"
  dir="$(printf '%s' "$mod" | sed -n 's/.*"Dir": "\(.*\)",*$/\1/p' | head -1)"
  short="$(printf '%s' "$mod" | sed -n 's/.*"Version": "v.*-\([0-9a-f]\{12\}\)".*/\1/p' | head -1)"
  sha="$(sed -n 's/.*"Hash":"\([0-9a-f]\{40\}\)".*/\1/p' "$info" 2>/dev/null || true)"
  [ -n "$sha" ] || sha="$(grep -oh 'holtdroid-session:[0-9a-f]\{40\}' "$ROOT"/internal/provider/*.go | head -1 | cut -d: -f2)"
  case "$sha" in "$short"*) ;; *) die "holtdroid commit ${sha:-?} doesn't match go.mod ($short)" ;; esac
  SESSION_IMAGE="ghcr.io/holtdroid/holtdroid-session:$sha"
  mkdir -p "$E2E/apk"
  cp "$dir/apk/testdata/helloworld.apk" "$E2E/apk/helloworld.apk"
  chmod 644 "$E2E/apk/helloworld.apk"
  [ -s "$E2E/session_key" ] || openssl rand -hex 32 >"$E2E/session_key"
  chmod 644 "$E2E/session_key"
}

compose() {
  local gid
  gid="$(vm stat -c %g /var/run/docker.sock)"
  vm env \
    MOLO_IMAGE=molo:e2e \
    MOLO_PORT="$PORT" \
    MOLO_PUBLIC_URL="http://localhost:$PORT" \
    MOLO_SLOTS="${MOLO_SLOTS:-1}" \
    MOLO_DEVICE_APK_URL=http://apk:8000/helloworld.apk \
    MOLO_DEVICE_PACKAGE=com.example.helloworld \
    MOLO_E2E_SESSION_IMAGE="${SESSION_IMAGE:-unused}" \
    DOCKER_GID="$gid" \
    docker compose -p molo-e2e -f deploy/compose.yaml -f deploy/compose.e2e.yaml "$@"
}

setup_token() {
  compose logs server 2>/dev/null | grep -o 'setup#token=[A-Za-z0-9_-]*' | tail -1 | cut -d= -f2
}

cmd_doctor() {
  ensure_vm
  ensure_src
  local arch=arm64
  [ "$(vm uname -m)" = x86_64 ] && arch=amd64
  mkdir -p "$E2E"
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" gocmd build -o "$E2E/molo-linux" ./cmd/molo
  [ "$SRC" = "$ROOT" ] || limactl copy "$E2E/molo-linux" "$VM:$SRC/.e2e/molo-linux"
  vm sudo "$SRC/.e2e/molo-linux" doctor --slots "${MOLO_SLOTS:-1}"
}

cmd_up() {
  ensure_vm
  prepare
  ensure_src
  log "building molo:e2e for $(vm uname -m)"
  vm docker build -f images/Dockerfile --build-arg VERSION="e2e-$(git -C "$ROOT" rev-parse --short HEAD)" -t molo:e2e .
  log "pulling $SESSION_IMAGE and $REDROID_IMAGE"
  vm docker pull -q "$SESSION_IMAGE"
  vm docker pull -q "$REDROID_IMAGE"
  log "docker compose up"
  compose build apk
  compose up -d --no-build --remove-orphans
  log "waiting for /api/v1/server"
  local i
  for i in $(seq 1 60); do
    if vm curl -fsS "http://127.0.0.1:$PORT/api/v1/server" >/dev/null 2>&1; then break; fi
    [ "$i" = 60 ] && { compose logs --tail 50 server provider; die "the server didn't come up"; }
    sleep 2
  done
  vm curl -fsS "http://127.0.0.1:$PORT/api/v1/server"
  echo
  local token
  token="$(setup_token)"
  if [ -n "$token" ]; then
    log "first-run setup link: http://localhost:$PORT/setup#token=$token"
  else
    log "no setup link in the logs: the owner already exists"
  fi
}

cmd_smoke() {
  ensure_vm
  local url="http://127.0.0.1:$PORT"
  curl -fsS "$url/api/v1/server" >/dev/null || die "$url isn't reachable from the host: is Lima forwarding port $PORT?"
  log "smoke test against $url"
  MOLO_E2E_URL="$url" MOLO_E2E_SETUP_TOKEN="$(setup_token)" \
    gocmd test -tags e2e -count=1 -v -timeout 30m ./internal/e2e/
}

cmd_down() {
  ensure_vm
  ensure_src
  # shellcheck disable=SC2016
  vm sh -c '
    docker ps -a --filter label=holtdroid.managed-by=holtdroid-provider-docker \
      --format "{{.ID}} {{.Label \"holtdroid.slot\"}} {{.Label \"holtdroid.session\"}}" |
      while read -r id slot session; do
        case "$slot" in molo-e2e-*) docker rm -f "$id" >/dev/null; docker volume rm -f "holtdroid-data-$session" >/dev/null ;; esac
      done'
  compose down -v --remove-orphans
}

case "${1:-all}" in
  all) cmd_up && cmd_smoke ;;
  up) cmd_up ;;
  smoke) cmd_smoke ;;
  doctor) cmd_doctor ;;
  logs) ensure_vm; ensure_src; compose logs --tail "${TAIL:-200}" ;;
  down) cmd_down ;;
  *) die "usage: $0 [all|up|smoke|doctor|logs|down]" ;;
esac
