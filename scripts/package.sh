#!/bin/bash
# 跨平台可复现打包脚本（支持在 macOS 或 Linux 主机交叉构建 linux/arm64 与 linux/amd64 发行套件）
set -Eeuo pipefail

REPO_ROOT=$(cd "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$REPO_ROOT"

VERSION=${VERSION:-1.0.0}
DIST_DIR="$REPO_ROOT/dist"
BUILD_TMP="$REPO_ROOT/.build-stage"

# 禁用 macOS AppleDouble (._*) 资源派生文件，避免在 Linux GNU tar 解压时产生告警
export COPYFILE_DISABLE=1

TAR_EXTRA_FLAGS=()
if tar --version 2>/dev/null | grep -qi 'bsdtar'; then
    TAR_EXTRA_FLAGS+=(--no-xattrs --no-mac-metadata --uid 0 --gid 0 --uname root --gname root)
elif tar --version 2>/dev/null | grep -qi 'GNU tar'; then
    TAR_EXTRA_FLAGS+=(--owner=0 --group=0 --numeric-owner)
fi

printf '==> [1/4] 校验 Shell 脚本语法...\n'
bash -n packaging/launcher.sh
bash -n packaging/fallback-bash.sh
bash -n packaging/双击运行.sh

printf '==> [2/4] 运行 Go 单元测试...\n'
go test ./...

rm -rf "$DIST_DIR" "$BUILD_TMP"
mkdir -p "$DIST_DIR" "$BUILD_TMP"

ARCHS=("arm64" "amd64")

printf '==> [3/4] 交叉编译纯静态二进制并组装双击套件...\n'
for arch in "${ARCHS[@]}"; do
    pkg_name="cems-residual-toolkit-v${VERSION}-linux-${arch}"
    stage_dir="$BUILD_TMP/$pkg_name"
    mkdir -p "$stage_dir/bin" "$stage_dir/lib"

    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" \
        go build -trimpath -ldflags="-s -w" \
        -o "$stage_dir/bin/cems-doctor" ./cmd/cems-doctor

    cp packaging/launcher.sh "$stage_dir/lib/launcher.sh"
    cp packaging/fallback-bash.sh "$stage_dir/lib/fallback-bash.sh"
    cp packaging/双击运行.sh "$stage_dir/双击运行.sh"
    cp "packaging/CEMS残留体检与收尾.desktop" "$stage_dir/CEMS残留体检与收尾.desktop"
    cp "packaging/使用说明.txt" "$stage_dir/使用说明.txt"
    cp README.md "$stage_dir/README.md"
    cp LICENSE "$stage_dir/LICENSE"

    chmod 0755 \
        "$stage_dir/bin/cems-doctor" \
        "$stage_dir/lib/launcher.sh" \
        "$stage_dir/lib/fallback-bash.sh" \
        "$stage_dir/双击运行.sh" \
        "$stage_dir/CEMS残留体检与收尾.desktop"
    chmod 0644 \
        "$stage_dir/使用说明.txt" \
        "$stage_dir/README.md" \
        "$stage_dir/LICENSE"

    tar "${TAR_EXTRA_FLAGS[@]}" -czf "$DIST_DIR/${pkg_name}.tar.gz" -C "$BUILD_TMP" "$pkg_name"
    printf '    已生成: dist/%s.tar.gz\n' "$pkg_name"
done

rm -rf "$BUILD_TMP"

printf '==> [4/4] 生成 SHA256 校验文件...\n'
(
    cd "$DIST_DIR"
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum ./*.tar.gz | sed 's| \./| |' > SHA256SUMS.txt
    else
        shasum -a 256 ./*.tar.gz | sed 's|  \./|  |' > SHA256SUMS.txt
    fi
)

cat "$DIST_DIR/SHA256SUMS.txt"
printf '\n打包完成！发行产物位于: %s\n' "$DIST_DIR"
