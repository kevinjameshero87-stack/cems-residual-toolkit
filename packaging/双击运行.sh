#!/bin/bash
# 根目录双击脚本入口，直接转发至 lib/launcher.sh
SCRIPT_DIR=$(cd "$(dirname -- "$(readlink -f -- "${BASH_SOURCE[0]}")")" && pwd)
exec /bin/bash "$SCRIPT_DIR/lib/launcher.sh" "$@"
