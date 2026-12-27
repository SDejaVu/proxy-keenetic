#!/bin/sh
# Сборка релиза atsproxy-keenetic под Keenetic / Entware (linux/mipsle, softfloat).
# Требования: Go 1.24+, Python 3 + Pillow + numpy (для генерации иконок).
# Запуск из корня репозитория:  sh scripts/build.sh [version]
set -eu
ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
VERSION="${1:-1.1.1}"
cd "$ROOT"

mkdir -p dist
python3 atsproxy/gen_icons.py

export CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat
echo "==> building atsproxy (mipsle)"
(cd atsproxy && go mod tidy && go build -trimpath -ldflags "-s -w" -o "$ROOT/dist/atsproxy-mipsle" .)
echo "==> building atsredirect (mipsle)"
(cd atsredirect && go mod tidy && go build -trimpath -ldflags "-s -w" -o "$ROOT/dist/atsredirect-mipsle" .)
echo "==> packing release"
python3 scripts/pack_release.py "$VERSION"
ls -l dist
