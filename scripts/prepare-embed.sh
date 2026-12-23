#!/usr/bin/env bash
# 仅在缺少前端产物时生成 go:embed 占位页。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DIST="$ROOT/src/service/dist/index.html"
HTML='<!DOCTYPE html><html><head><meta charset="utf-8"><title>Yearning</title></head><body><div id="app"></div></body></html>'

mkdir -p "$(dirname "$DIST")"
if [ -f "$DIST" ]; then
	echo "保留已有文件: ${DIST#"$ROOT"/}"
else
	printf '%s\n' "$HTML" >"$DIST"
	echo "已生成占位页: ${DIST#"$ROOT"/}"
fi
