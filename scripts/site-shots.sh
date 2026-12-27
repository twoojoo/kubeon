#!/usr/bin/env bash
# Screenshots of the website: rendered headless at 2x by the TestUISite* tests
# from the workloads of testdata/showcase.yaml in the dev cluster, then cropped
# and converted to WebP in internal/site/static/img. Also the animation of the
# README and the social preview of the repository (docs/img; GitHub takes the
# latter only by hand: Settings → Social preview). Needs ImageMagick and ffmpeg.
# The charts show what Prometheus has: apply the showcase an hour before.
#   site-shots.sh <go build tags>
set -euo pipefail
cd "$(dirname "$0")/.."
raw=$PWD/.dev/site-shots
out=internal/site/static/img
mkdir -p "$raw" docs/img
kc() { ./scripts/dev-cluster.sh kubectl "$@"; }
# server-side: no last-applied annotation in the YAML on screen
showcase() { kc apply --server-side --force-conflicts -f testdata/showcase.yaml; }

./scripts/dev-cluster.sh prometheus
showcase
./scripts/dev-cluster.sh kubectl-b apply --server-side --force-conflicts -f testdata/showcase.yaml # make dev-up-b
kc -n shop rollout status deploy/catalog --timeout 120s
run() { env -u KUBECONFIG KUBEON_SITE_SHOTS="$raw" go test -tags "$TAGS" -count=1 -timeout 300s -run "$1\$" ./internal/ui/; }
TAGS=$1
run TestUISiteScreenshots
run TestUISiteDemo
showcase >/dev/null # the demo fixes checkout

# webp <source> <name> [magick options]: queued, four at a time
webp() {
  local src=$1 name=$2
  shift 2
  [ -f "$raw/$src.png" ] || { echo "no $src.png" >&2; exit 1; }
  printf '%s\0' "$raw/$src.png $* +repage -strip -define webp:method=6 -quality 86 $out/$name.webp"
}
images() {
  # whole window: 2x, and 1x for small screens
  for s in pods light previous protected shell metrics logs portforwards xray assistant diff helm sanitizer rbac overview multicluster; do
    webp "$s" "$s"
    webp "$s" "$s-1x" -resize 50%
  done
  # details for the steps of the home page, readable at half the page width
  while read -r s crop; do
    webp "$s" "$s-detail" -crop "$crop"
    webp "$s" "$s-detail-1x" -crop "$crop" -resize 50%
  done <<'CROPS'
previous 1894x980+586+540
diff 1894x640+310+130
metrics 1894x1040+586+80
CROPS
}
# shellcheck disable=SC2016
images | MAGICK_THREAD_LIMIT=2 xargs -0 -P4 -I{} sh -c 'magick $1' sh {}
# link previews (og:image) don't all read WebP
magick "$raw/pods.png" -resize 50% -strip -define png:compression-level=9 "$out/pods.png"

ffmpeg -v error -y -f concat -i "$raw/demo.txt" -fps_mode vfr \
  -vf "split[a][b];[a]palettegen=max_colors=128:stats_mode=full[p];[b][p]paletteuse=dither=none:diff_mode=rectangle" \
  docs/img/demo.gif
./scripts/social-preview.sh
