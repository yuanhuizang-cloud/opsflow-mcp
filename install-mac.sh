#!/bin/sh
set -eu
if [ "$(uname -s)" != Darwin ]; then
  echo '此脚本适用于 macOS。' >&2
  exit 1
fi
case "$(uname -m)" in
  arm64) platform=darwin-arm64 ;;
  x86_64) platform=darwin-amd64 ;;
  *) echo '此 Mac 架构尚未支持。' >&2; exit 1 ;;
esac
root=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P)
tool="$root/bin/$platform/opsflow-mcp"
chmod u+x "$tool"
exec "$tool" --install "$root" "$@"
