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

prepare() {
  local short
  short="$(sed -n 's/^[[:space:]]*github.com\/holtdroid\/holtdroid v.*-\([0-9a-f]\{12\}\)$/\1/p' "$ROOT/go.mod" | head -1)"
  SESSION_IMAGE="$(grep -oh 'ghcr.io/holtdroid/holtdroid-session:[0-9a-f]\{40\}' "$ROOT"/internal/provider/provider.go | head -1)"
  case "${SESSION_IMAGE##*:}" in "$short"?*) ;; *) die "session image ${SESSION_IMAGE:-?} doesn't match holtdroid ${short:-?} in go.mod" ;; esac
  mkdir -p "$E2E"
  [ -s "$E2E/session_key" ] || openssl rand -hex 32 >"$E2E/session_key"
  chmod 644 "$E2E/session_key"
}

compose() {
  local gid
  gid="$(vm stat -c %g /var/run/docker.sock)"
  vm env \
    MOLO_IMAGE=molo:e2e \
    MOLO_HTTP_PORT="$PORT" \
    MOLO_PUBLIC_URL="http://localhost:$PORT" \
    MOLO_SLOTS="${MOLO_SLOTS:-1}" \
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
  log "building molo-agent:e2e"
  vm docker build -f images/agent.Dockerfile --build-arg VERSION="e2e-$(git -C "$ROOT" rev-parse --short HEAD)" -t molo-agent:e2e .
  vm docker manifest inspect "$SESSION_IMAGE" >/dev/null || die "$SESSION_IMAGE isn't published: has holtdroid's release workflow built that commit?"
  log "pulling $SESSION_IMAGE and $REDROID_IMAGE"
  vm docker pull -q "$SESSION_IMAGE"
  vm docker pull -q "$REDROID_IMAGE"
  log "docker compose up"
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
    MOLO_E2E_DOCKER="${MOLO_E2E_DOCKER:-limactl shell --workdir / $VM docker}" \
    MOLO_E2E_SERVER_CONTAINER=molo-e2e-server-1 \
    MOLO_E2E_AGENT_CONTAINER=molo-e2e-agent \
    gocmd test -tags e2e -count=1 -v -timeout 30m ./internal/e2e/
}

cmd_down() {
  ensure_vm
  ensure_src
  # shellcheck disable=SC2016
  vm sh -c '
    docker ps -a --filter label=holtdroid.managed-by=holtdroid-provider-docker \
      --format "{{.ID}} {{.Label \"holtdroid.slot\"}} {{.Label \"holtdroid.device\"}}" |
      while read -r id slot device; do
        case "$slot" in molo-e2e-*)
          docker rm -f "$id" >/dev/null
          [ -z "$device" ] || {
            docker volume rm -f "holtdroid-device-$device" >/dev/null
            docker volume ls -q --filter "label=holtdroid.snapshot-of=$device" | xargs -r docker volume rm -f >/dev/null
          } ;;
        esac
      done'
  vm docker rm -f molo-e2e-agent >/dev/null 2>&1 || true
  vm docker volume rm -f molo-e2e-agent-home >/dev/null 2>&1 || true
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
