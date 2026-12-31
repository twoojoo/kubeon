#!/usr/bin/env bash
# Social preview of the repository (docs/img/social-preview.png, 1280x640),
# from the wordmark and the pods screenshot of the website. Needs ImageMagick
# and DejaVu Sans.
set -euo pipefail
cd "$(dirname "$0")/.."
magick -size 1280x640 xc:'#12151a' \
  \( internal/site/static/img/pods.webp -resize 1160x -bordercolor '#2f343e' -border 1 \) -geometry +590+84 -composite \
  \( docs/img/wordmark/kubeon-on-dark.png -resize 440x \) -geometry +52+112 -composite \
  -font DejaVu-Sans -fill '#7aa7f9' -pointsize 29 -annotate +58+330 'Native Kubernetes IDE' \
  -fill '#c3c7cf' -pointsize 24 -interline-spacing 10 \
  -annotate +58+392 'k9s speed and keys,\nin a desktop app.\nNo Electron, no account.' \
  -fill '#8f96a1' -pointsize 20 -annotate +58+584 'Open source · Linux · Windows · macOS' \
  -strip -define png:compression-level=9 docs/img/social-preview.png
