#!/usr/bin/env sh
set -eu
cd "$(dirname "$0")/.."
# Serve only the browser assets. This mode never starts the application backend.
printf '%s\n' 'Static preview at http://127.0.0.1:4173/'
exec python3 -m http.server 4173 --bind 127.0.0.1 --directory web
