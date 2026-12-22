#!/bin/bash
# CEMS 残留体检与失效配置收尾套件 — 图形/终端自适应交互启动器
# 支持双击运行（Zenity / KDialog 弹窗选单 + 自动唤起银河麒麟/UOS 终端）及命令行直接调用。

set -u

SELF_PATH=$(readlink -f -- "${BASH_SOURCE[0]}")
LIB_DIR=$(cd "$(dirname -- "$SELF_PATH")" && pwd)
# 兼容从根目录软链/包装脚本调用，或直接调用 lib/launcher.sh
if [[ -d "$LIB_DIR/bin" && -d "$LIB_DIR/lib" ]]; then
    ROOT_DIR="$LIB_DIR"
else
    ROOT_DIR=$(cd "$LIB_DIR/.." && pwd)
fi

GO_BIN="$ROOT_DIR/bin/cems-doctor"
BASH_FALLBACK="$ROOT_DIR/lib/fallback-bash.sh"

show_error() {
    printf '%s\n' "$1" >&2
    if [[ -n ${DISPLAY:-}${WAYLAND_DISPLAY:-} ]]; then
        if command -v zenity >/dev/null 2>&1; then
            zenity --error --title='CEMS 残留体检与收尾工具' --text="$1" --width=420 2>/dev/null || true
        elif command -v kdialog >/dev/null 2>&1; then
            kdialog --error "$1" --title 'CEMS 残留体检与收尾工具' 2>/dev/null || true
        elif command -v xmessage >/dev/null 2>&1; then
            xmessage -center "$1" 2>/dev/null || true
        fi
    fi
}

launch_terminal() {
    local action=$1
    local quoted_cmd
    printf -v quoted_cmd '/bin/bash %q --in-terminal %q' "$SELF_PATH" "$action"

    if command -v mate-terminal >/dev/null 2>&1; then
        mate-terminal -- /bin/bash "$SELF_PATH" --in-terminal "$action" && return 0
    fi
    if command -v gnome-terminal >/dev/null 2>&1; then
        gnome-terminal -- /bin/bash "$SELF_PATH" --in-terminal "$action" && return 0
    fi
    if command -v deepin-terminal >/dev/null 2>&1; then
        deepin-terminal -e /bin/bash "$SELF_PATH" --in-terminal "$action" && return 0
    fi
    if command -v xfce4-terminal >/dev/null 2>&1; then
        xfce4-terminal --execute /bin/bash "$SELF_PATH" --in-terminal "$action" && return 0
    fi
    if command -v konsole >/dev/null 2>&1; then
        konsole -e /bin/bash "$SELF_PATH" --in-terminal "$action" && return 0
    fi
    if command -v ukui-terminal >/dev/null 2>&1; then
        ukui-terminal -e "$quoted_cmd" && return 0
    fi
    if command -v qterminal >/dev/null 2>&1; then
        qterminal -e "$quoted_cmd" && return 0
    fi
    if command -v x-terminal-emulator >/dev/null 2>&1; then
        x-terminal-emulator -e "$quoted_cmd" && return 0
    fi
    if command -v xterm >/dev/null 2>&1; then
        xterm -e /bin/bash "$SELF_PATH" --in-terminal "$action" && return 0
    fi
    return 1
}

pick_action_gui() {
    if [[ -n ${DISPLAY:-}${WAYLAND_DISPLAY:-} ]]; then
        if command -v zenity >/dev/null 2>&1; then
            zenity --list --radiolist \
                --title="CEMS 客户端残留体检与收尾套件" \
                --text="请选择要执行的操作（所有清理操作均自动创建备份，不会修改在装客户端的保护策略）：" \
                --width=680 --height=320 \
                --column="选择" --column="操作编码" --column="功能说明" \
                --hide-column=2 \
                TRUE  "check"         "一键只读全面体检（排查进程、内核模块、预加载库、服务与自启动残留）" \
                FALSE "export-bundle" "一键体检并导出 .tar.gz 诊断包到桌面（供发回技术支持分析）" \
                FALSE "clean-orphans" "清理已卸载后的失效残留（仅限包已卸载后运行，需输入管理员密码）" \
                2>/dev/null
            return $?
        elif command -v kdialog >/dev/null 2>&1; then
            kdialog --radiolist "请选择要执行的操作：" \
                "check"         "一键只读全面体检（不修改系统）" on \
                "export-bundle" "一键体检并导出 .tar.gz 诊断包到桌面" off \
                "clean-orphans" "清理已卸载后的失效残留（需管理员密码）" off \
                --title "CEMS 客户端残留体检与收尾套件" 2>/dev/null
            return $?
        fi
    fi
    return 2
}

pick_action_tui() {
    printf '============================================================\n' >&2
    printf ' CEMS 客户端残留体检与收尾套件（银河麒麟 / 统信 UOS）\n' >&2
    printf '============================================================\n' >&2
    printf '  [1] 一键只读全面体检（默认，不修改任何系统文件）\n' >&2
    printf '  [2] 一键体检并导出 .tar.gz 诊断压缩包到桌面\n' >&2
    printf '  [3] 清理已卸载后的失效残留（仅限包已卸载后，需管理员密码）\n' >&2
    printf '  [q] 退出\n' >&2
    printf '------------------------------------------------------------\n' >&2
    local choice
    read -r -p '请输入序号 [1/2/3/q，默认 1]: ' choice || choice="1"
    case "${choice:-1}" in
        1) printf 'check' ;;
        2) printf 'export-bundle' ;;
        3) printf 'clean-orphans' ;;
        q|Q) return 1 ;;
        *) printf 'check' ;;
    esac
    return 0
}

resolve_engine() {
    if [[ -x "$GO_BIN" ]] && "$GO_BIN" version >/dev/null 2>&1; then
        ENGINE_CMD=("$GO_BIN")
        ENGINE_DESC="纯静态 Go 引擎 ($GO_BIN)"
    elif [[ -f "$BASH_FALLBACK" ]]; then
        ENGINE_CMD=(/bin/bash "$BASH_FALLBACK")
        ENGINE_DESC="通用 Bash 备用引擎 ($BASH_FALLBACK)"
    else
        show_error "未找到可执行引擎：$GO_BIN 或 $BASH_FALLBACK"
        return 1
    fi
    return 0
}

run_action_in_terminal() {
    local action=$1
    if [[ "$action" == "menu" ]]; then
        action=$(pick_action_tui) || return 0
        printf '\n'
    fi

    resolve_engine || return 1
    printf '当前运行引擎：%s\n' "$ENGINE_DESC"

    local log_file
    log_file=$(mktemp "$ROOT_DIR/cems-${action}-XXXXXXXX.log" 2>/dev/null) ||
        log_file=$(mktemp "/tmp/cems-${action}-XXXXXXXX.log")
    chmod 0644 "$log_file" 2>/dev/null || true

    local -a runner
    if [[ "$action" == "clean-orphans" && $EUID != 0 ]]; then
        printf '此操作需要系统管理员权限，请在下方输入管理员密码（输入时不回显属正常现象）：\n'
        if command -v sudo >/dev/null 2>&1; then
            runner=(sudo "${ENGINE_CMD[@]}" "$action")
        elif command -v pkexec >/dev/null 2>&1; then
            runner=(pkexec "${ENGINE_CMD[@]}" "$action")
        else
            show_error "未找到 sudo 或 pkexec，无法请求管理员权限。"
            return 1
        fi
    else
        runner=("${ENGINE_CMD[@]}" "$action")
    fi

    printf '执行日志文件：%s\n\n' "$log_file"
    "${runner[@]}" 2>&1 | tee "$log_file"
    local exit_code=${PIPESTATUS[0]}

    if [[ -n ${SUDO_USER:-} ]]; then
        chown "$SUDO_USER" "$log_file" 2>/dev/null || true
    fi

    printf '\n日志已保存至：%s\n' "$log_file"
    read -r -p '按回车键关闭窗口……' || true
    return "$exit_code"
}

main() {
    if [[ $(uname -s) != "Linux" ]]; then
        show_error "此双击套件仅支持在目标银河麒麟 / 统信 UOS Linux 终端上运行。"
        return 1
    fi

    # 已在交互终端内部回调
    if [[ ${1:-} == "--in-terminal" ]]; then
        run_action_in_terminal "${2:-menu}"
        return $?
    fi

    # 命令行显式传入子命令（非交互批处理）
    if [[ $# -gt 0 ]]; then
        resolve_engine || return 1
        exec "${ENGINE_CMD[@]}" "$@"
    fi

    # 无参数启动（双击场景或直接终端无参运行）
    if [[ ! -t 0 || ! -t 1 ]]; then
        local action rc
        action=$(pick_action_gui)
        rc=$?
        if [[ $rc -eq 0 && -n "$action" ]]; then
            launch_terminal "$action" && return 0
            show_error "无法自动打开终端窗口，请手动打开终端执行：$ROOT_DIR/双击运行.sh"
            return 1
        elif [[ $rc -eq 1 ]]; then
            # 用户在图形弹窗点击了“取消”
            return 0
        else
            # 系统无 zenity/kdialog，直接打开终端进入 TUI 菜单
            launch_terminal "menu" && return 0
            show_error "无法自动打开终端窗口，请手动打开终端执行：$ROOT_DIR/双击运行.sh"
            return 1
        fi
    fi

    # 已在交互终端中无参启动
    run_action_in_terminal "menu"
}

main "$@"
