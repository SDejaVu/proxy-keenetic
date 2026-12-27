#!/bin/sh
# Сборка релиза proxy-keenetic под Keenetic / Entware (linux/mipsle, softfloat).
# Требования: Go 1.24+, Python 3 + Pillow + numpy (для генерации иконок).
# Запуск из корня репозитория:  sh scripts/build.sh [version]
set -eu
ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
VERSION="${1:-1.2.0}"
cd "$ROOT"

mkdir -p dist
python3 proxy/gen_icons.py

export CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat
echo "==> building proxy (mipsle)"
(cd proxy && go mod tidy && go build -trimpath -ldflags "-s -w" -o "$ROOT/dist/proxy-mipsle" .)
echo "==> building proxy-redirect (mipsle)"
(cd proxy-redirect && go mod tidy && go build -trimpath -ldflags "-s -w" -o "$ROOT/dist/proxy-redirect-mipsle" .)
echo "==> packing release"
python3 scripts/pack_release.py "$VERSION"
ls -l dist
