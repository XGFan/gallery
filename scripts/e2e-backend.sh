#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
DEFAULT_WORKDIR="${TMPDIR:-/tmp}"
DEFAULT_WORKDIR="${DEFAULT_WORKDIR%/}/gallery-e2e"
DEFAULT_PORT=8099

usage() {
  cat <<'EOF'
Usage:
  scripts/e2e-backend.sh [start] [workdir] [port]
  scripts/e2e-backend.sh stop [workdir]

Defaults:
  workdir: ${TMPDIR}/gallery-e2e
  port:    8099
EOF
}

ACTION="start"
case "${1:-}" in
  start)
    ACTION="start"
    shift
    ;;
  stop)
    ACTION="stop"
    shift
    ;;
  -h|--help)
    usage
    exit 0
    ;;
esac

WORKDIR="${1:-$DEFAULT_WORKDIR}"
PORT="${2:-$DEFAULT_PORT}"

# Resolve WORKDIR to an absolute path so gallery.yaml paths are unambiguous.
mkdir -p "$WORKDIR"
WORKDIR="$(cd "$WORKDIR" && pwd)"

PID_FILE="$WORKDIR/server.pid"
LOG_FILE="$WORKDIR/server.log"
MEDIA_DIR="$WORKDIR/media"
CACHE_DIR="$WORKDIR/cache"
CONFIG_FILE="$WORKDIR/gallery.yaml"
BIN_PATH="$WORKDIR/gallery-e2e-server"

# Only ever signal this script's own server: after a crash or a reboot the PID
# in a stale file may belong to an unrelated process. The server is started
# with no arguments, so its command line is exactly the binary's path.
is_our_server() {
  [[ "$(ps -p "$1" -o command= 2>/dev/null)" == "$BIN_PATH" ]]
}

stop_server() {
  if [[ ! -f "$PID_FILE" ]]; then
    echo "No PID file found at $PID_FILE"
    return 0
  fi

  local pid
  pid="$(cat "$PID_FILE")"
  if [[ -n "$pid" ]] && is_our_server "$pid"; then
    kill "$pid" 2>/dev/null || true
    for _ in $(seq 1 30); do
      if ! is_our_server "$pid"; then
        break
      fi
      sleep 0.2
    done
    if is_our_server "$pid"; then
      kill -9 "$pid" 2>/dev/null || true
    fi
    echo "Stopped gallery E2E backend (pid $pid)"
  else
    echo "No gallery E2E backend running as pid ${pid:-unknown}"
  fi
  rm -f "$PID_FILE"
}

if [[ "$ACTION" == "stop" ]]; then
  stop_server
  exit 0
fi

require_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "Error: required command not found: $1" >&2
    exit 1
  fi
}

require_cmd go
require_cmd magick
require_cmd ffmpeg
require_cmd ffprobe
require_cmd curl
require_cmd python3

if [[ ! -d "$REPO_ROOT/web/dist" ]]; then
  echo "Error: $REPO_ROOT/web/dist is missing (Go embeds web/dist). Build or copy web/dist first." >&2
  exit 1
fi

# Stop any previous instance in the same workdir before restarting.
if [[ -f "$PID_FILE" ]]; then
  stop_server >/dev/null
fi

# Homebrew ImageMagick on macOS often has no default font configured in type.xml.
MAGICK_FONT_ARGS=()
for candidate in \
  /System/Library/Fonts/Helvetica.ttc \
  /System/Library/Fonts/Supplemental/Arial.ttf \
  /usr/share/fonts/truetype/dejavu/DejaVuSans.ttf; do
  if [[ -f "$candidate" ]]; then
    MAGICK_FONT_ARGS=(-font "$candidate")
    break
  fi
done

generate_images() {
  local dir="$1"
  local count="$2"
  local prefix="$3"
  mkdir -p "$dir"

  local sizes=("640x480" "480x640" "720x480" "480x720")
  local colors=("#2c3e50" "#1e6f5c" "#7c3f58" "#3a4f7a" "#8c4a27" "#3b5249")

  local i size color out label
  for i in $(seq 1 "$count"); do
    out="$(printf "%s/%s_%03d.jpg" "$dir" "$prefix" "$i")"
    if [[ -f "$out" ]]; then
      continue
    fi
    size="${sizes[$(( (i - 1) % ${#sizes[@]} ))]}"
    color="${colors[$(( (i - 1) % ${#colors[@]} ))]}"
    label="$(printf "%s #%03d (%s)" "$prefix" "$i" "$size")"
    magick -size "$size" "xc:${color}" \
      "${MAGICK_FONT_ARGS[@]}" \
      -gravity center -fill white -pointsize 24 \
      -annotate 0 "$label" \
      -quality 85 "$out"
  done
}

generate_videos() {
  local dir="$1"
  local count="$2"
  local prefix="$3"
  mkdir -p "$dir"

  local sizes=("640x360" "360x640")
  local i size out
  for i in $(seq 1 "$count"); do
    out="$(printf "%s/%s_%02d.mp4" "$dir" "$prefix" "$i")"
    if [[ -f "$out" ]]; then
      continue
    fi
    size="${sizes[$(( (i - 1) % ${#sizes[@]} ))]}"
    ffmpeg -y -hide_banner -loglevel error \
      -f lavfi -i "testsrc=duration=2:size=${size}:rate=24" \
      -c:v libx264 -pix_fmt yuv420p -movflags +faststart \
      "$out"
  done
}

# One short clip per container/codec AVPlayer could not play and the app now
# plays through mpv (docs/adr/0012). Not AV1 or 4K: MoltenVK crashes the iOS
# simulator's Metal driver on those, so they are checked on a device.
generate_format_videos() {
  local dir="$1"
  mkdir -p "$dir"
  local src=(-f lavfi -i "testsrc=duration=6:size=640x360:rate=24" -f lavfi -i "sine=frequency=440:duration=6")
  local -a specs=(
    "fmt_1_xvid.avi|-c:v mpeg4 -vtag XVID -c:a libmp3lame"
    "fmt_2_hev1.mp4|-c:v libx265 -tag:v hev1 -pix_fmt yuv420p -c:a aac"
    "fmt_3_vp9.webm|-c:v libvpx-vp9 -c:a libopus"
    "fmt_4_h264.flv|-c:v libx264 -pix_fmt yuv420p -c:a aac"
    "fmt_5_h264.ts|-c:v libx264 -pix_fmt yuv420p -c:a aac"
    "fmt_6_wmv.wmv|-c:v wmv2 -c:a wmav2"
  )
  local spec name args out tmp
  for spec in "${specs[@]}"; do
    name="${spec%%|*}"
    args="${spec#*|}"
    out="$dir/$name"
    [[ -f "$out" ]] && continue
    # Written aside and moved into place, so a run cut short leaves no half
    # clip that the next run would take for a finished one. The dot keeps it
    # out of the scan meanwhile.
    tmp="$dir/.tmp-$name"
    # shellcheck disable=SC2086
    ffmpeg -y -hide_banner -loglevel error "${src[@]}" $args -shortest "$tmp"
    mv "$tmp" "$out"
  done
  # Long enough to leave the app and come back mid-clip, and silent: with the
  # picture turned off in the background a clip without sound has no track
  # left playing, which is the case worth covering.
  out="$dir/fmt_7_silent.mp4"
  if [[ ! -f "$out" ]]; then
    tmp="$dir/.tmp-fmt_7_silent.mp4"
    ffmpeg -y -hide_banner -loglevel error -f lavfi -i "testsrc=duration=15:size=640x360:rate=24" \
      -c:v libx264 -pix_fmt yuv420p -movflags +faststart "$tmp"
    mv "$tmp" "$out"
  fi
}

generate_fixtures() {
  mkdir -p "$MEDIA_DIR" "$CACHE_DIR"

  generate_images "$MEDIA_DIR/摄影/每日一图/2024/[2024-04-12] 京都岚山 [8P+1V]" 8 "arashiyama"
  generate_videos "$MEDIA_DIR/摄影/每日一图/2024/[2024-04-12] 京都岚山 [8P+1V]" 1 "arashiyama_v"

  generate_images "$MEDIA_DIR/摄影/每日一图/2025/[2025-11-24] 富士山 [6P+2V]/图片" 6 "fuji"
  generate_videos "$MEDIA_DIR/摄影/每日一图/2025/[2025-11-24] 富士山 [6P+2V]/视频" 2 "fuji_v"

  generate_images "$MEDIA_DIR/摄影/每日一图/2025/[2025-11-30] 初雪 [5P]" 5 "first_snow"

  generate_images "$MEDIA_DIR/旅行/2024 关西七日/[2024.04] 大阪 心斋桥 [6P]" 6 "osaka"
  generate_images "$MEDIA_DIR/旅行/2024 关西七日/[2024.04] 奈良公园 [4P]" 4 "nara"

  generate_images "$MEDIA_DIR/截图" 60 "shot"

  generate_videos "$MEDIA_DIR/视频合集" 3 "clip"
  generate_format_videos "$MEDIA_DIR/视频合集"

  generate_images "$MEDIA_DIR/壁纸/冰岛_解压/冰岛黑沙滩【12P】/图片" 12 "iceland"
  generate_videos "$MEDIA_DIR/壁纸/冰岛_解压/冰岛黑沙滩【12P】/V" 1 "iceland_v"
}

generate_fixtures

cat >"$CONFIG_FILE" <<EOF
port: ${PORT}
resource:
  base: ${MEDIA_DIR}
cache: ${CACHE_DIR}
EOF

# Build the server binary so running from WORKDIR loads WORKDIR/gallery.yaml
# and PID tracking hits the server process directly (not a `go run` wrapper).
(cd "$REPO_ROOT" && go build -o "$BIN_PATH" ./app)

# Prevent app/main.go's openBrowser helper from popping up a browser window
# during automated E2E runs.
STUB_BIN="$WORKDIR/bin"
mkdir -p "$STUB_BIN"
cat >"$STUB_BIN/open" <<'EOF'
#!/bin/sh
exit 0
EOF
chmod +x "$STUB_BIN/open"

(
  cd "$WORKDIR"
  PATH="$STUB_BIN:$PATH" nohup "$BIN_PATH" >"$LOG_FILE" 2>&1 </dev/null &
  echo $! >"$PID_FILE"
)

PID="$(cat "$PID_FILE")"
BASE_URL="http://127.0.0.1:${PORT}"

# Wait until the initial scan populates all 10 fixture albums.
DEADLINE=$(( $(date +%s) + 120 ))
while true; do
  if ! kill -0 "$PID" 2>/dev/null; then
    echo "Error: gallery E2E backend exited unexpectedly. Log:" >&2
    tail -n 40 "$LOG_FILE" >&2 || true
    rm -f "$PID_FILE"
    exit 1
  fi

  folders_json="$(curl -sf "${BASE_URL}/api/folders/" 2>/dev/null || true)"
  albums_json="$(curl -sf "${BASE_URL}/api/album/" 2>/dev/null || true)"

  if [[ -n "$folders_json" && -n "$albums_json" ]]; then
    ready="$(python3 -c '
import json, sys
try:
    f = json.loads(sys.argv[1])
    a = json.loads(sys.argv[2])
    if f.get("counts", {}).get("albums") == 10 and isinstance(a, list) and len(a) == 10:
        print("ready")
except Exception:
    pass
' "$folders_json" "$albums_json")"
    if [[ "$ready" == "ready" ]]; then
      echo "$BASE_URL"
      exit 0
    fi
  fi

  if [[ $(date +%s) -ge $DEADLINE ]]; then
    echo "Error: timed out after 120s waiting for 10 albums at ${BASE_URL}. Log:" >&2
    tail -n 40 "$LOG_FILE" >&2 || true
    stop_server >/dev/null || true
    exit 1
  fi
  sleep 1
done
