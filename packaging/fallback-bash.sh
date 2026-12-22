#!/bin/bash
# CEMS 残留诊断与收尾套件 — 通用 Bash 备用引擎
# 当目标主机开启银河麒麟 Kysec 严格未签名二进制执控（exectl），或用户误选了不匹配的 CPU 架构包时，
# 由 launcher.sh 自动回退至本引擎（走系统自带签名的 /bin/bash 执行）。

set -Eeuo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin

PKG="cn.com.vrv.cems"
APP_DIR="/opt/apps/cn.com.vrv.cems"
VERSION="1.0.0-bash-fallback"

KNOWN_UNITS=(
    "cems.service"
    "vwatch.service"
    "vupgrade.service"
    "vsec.service"
    "cemsker.service"
    "VRVydccUDISKCHECK.service"
    "com.vrv.ydccUDiskCheck.service"
    "procrun.service"
    "gha.service"
)

KNOWN_AUTOSTARTS=(
    "/etc/xdg/autostart/com.vrv.cems.desktop"
    "/etc/xdg/autostart/com.vrv.cemsuser.desktop"
    "/etc/xdg/autostart/com.vrv.ydcc_auto_run_user.desktop"
    "/etc/xdg/autostart/watermark.desktop"
)

default_desktop_dir() {
    local target_home=${HOME:-/tmp}
    if [[ -n ${SUDO_USER:-} && ${SUDO_USER} != "root" && -d "/home/${SUDO_USER}" ]]; then
        target_home="/home/${SUDO_USER}"
    fi
    for sub in "桌面" "Desktop"; do
        if [[ -d "${target_home}/${sub}" ]]; then
            printf '%s' "${target_home}/${sub}"
            return 0
        fi
    done
    printf '%s' "$target_home"
}

package_state() {
    local value code
    if value=$(LC_ALL=C dpkg-query -W -f='${db:Status-Status}' "$PKG" 2>/dev/null); then
        printf '%s' "$value"
    else
        code=$?
        if [[ "$code" == 1 ]]; then
            printf '%s' 'not-installed'
        else
            return "$code"
        fi
    fi
}

package_eflag() {
    LC_ALL=C dpkg-query -W -f='${db:Status-Eflag}' "$PKG" 2>/dev/null || printf 'ok'
}

check_residuals() {
    local attention=0 state eflag processes mods entries unit unit_state unit_file arch_dir hook_so bak_file
    state=$(package_state)
    eflag=$(package_eflag)

    printf '============================================================\n'
    printf ' CEMS 客户端状态与残留体检报告 (Bash 引擎 v%s)\n' "$VERSION"
    printf '============================================================\n'
    printf '检测时间 : %s\n' "$(date -Iseconds 2>/dev/null || date)"
    printf '主机信息 : %s | %s | %s\n' "$(hostname 2>/dev/null || echo unknown)" "$(uname -r)" "$(uname -m)"
    printf '包名状态 : %s -> %s (eflag: %s)\n' "$PKG" "$state" "$eflag"
    printf '------------------------------------------------------------\n'

    if [[ "$state" != "not-installed" ]]; then
        printf '[WARN][package] 软件包尚未完成标准卸载，请先通过管理端关闭策略或使用官方卸载工具卸载。\n'
        attention=1
    fi

    if processes=$(ps -eo pid=,comm=,args= | awk '
        /\/opt\/apps\/cn[.]com[.]vrv[.]cems\// ||
        $2 ~ /^(vwatch|vpengine|vupgrade|udiskCheck|commonback|cksrv|dlpsvr|gha|procrun)$/ { print }
    '); then
        if [[ -n "$processes" ]]; then
            printf '[HIGH][process] 发现仍在运行的关联进程：\n%s\n' "$processes"
            attention=1
        fi
    fi

    if [[ -r /proc/modules ]]; then
        mods=$(awk '$1 == "vsec" || $1 == "cemsker" { print "  " $1 " (ref:" $3 ")" }' /proc/modules)
        if [[ -n "$mods" ]]; then
            printf '[HIGH][kernel_module] 发现仍驻留内存的内核模块：\n%s\n' "$mods"
            attention=1
        fi
    fi

    if [[ -e /etc/ld.so.preload ]]; then
        if [[ ! -r /etc/ld.so.preload ]]; then
            printf '[WARN][ld_preload] 无法读取 /etc/ld.so.preload（请使用 root 权限复核）。\n'
            attention=1
        else
            entries=$(awk '{
                line=$0; sub(/#.*/, "", line);
                if (line ~ /\/opt\/apps\/cn[.]com[.]vrv[.]cems\/|lib(vhook|cliphook|inject|mailhook|uebahook|fileophook|rnhook|otherHide|safeHide)[.]so/)
                    print "  行 " NR ": " $0
            }' /etc/ld.so.preload)
            if [[ -n "$entries" ]]; then
                printf '[HIGH][ld_preload] /etc/ld.so.preload 存在关联预加载项：\n%s\n' "$entries"
                attention=1
            fi
        fi
    fi

    if [[ -r /etc/ld.so.conf ]] && grep -Fq '/opt/apps/cn.com.vrv.cems' /etc/ld.so.conf; then
        printf '[WARN][ld_conf] /etc/ld.so.conf 仍包含 /opt/apps/cn.com.vrv.cems 路径。\n'
        attention=1
    fi

    arch_dir="/lib/$(uname -m)-linux-gnu"
    for hook_so in \
        /usr/lib/libfileophook.so \
        /usr/lib/libbackupFile.so \
        /usr/lib/libinject.so \
        "$arch_dir/libmailhook.so" \
        "$arch_dir/librnhook.so" \
        "$arch_dir/libotherHide.so" \
        "$arch_dir/libsafeHide.so"; do
        if [[ -e "$hook_so" ]]; then
            printf '[HIGH][hook_library] 系统库目录仍存在钩子组件：%s\n' "$hook_so"
            attention=1
        fi
    done

    if command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
        for unit in "${KNOWN_UNITS[@]}"; do
            unit_state=$(systemctl is-active "$unit" 2>/dev/null || true)
            case "$unit_state" in
                active|activating|reloading|deactivating|failed)
                    printf '[HIGH][systemd_unit] 服务处于非静止状态：%s (%s)\n' "$unit" "$unit_state"
                    attention=1
                    ;;
            esac
            for unit_file in "/lib/systemd/system/$unit" "/etc/systemd/system/$unit"; do
                if [[ -e "$unit_file" ]]; then
                    printf '[WARN][systemd_unit] 服务单元文件残留：%s\n' "$unit_file"
                    attention=1
                fi
            done
        done
    fi

    if [[ -e /etc/init.d/cems ]]; then
        printf '[WARN][sysv_init] SysV 启动脚本残留：/etc/init.d/cems\n'
        attention=1
    fi

    for unit_file in "${KNOWN_AUTOSTARTS[@]}"; do
        if [[ -e "$unit_file" ]] && grep -Fq '/opt/apps/cn.com.vrv.cems' "$unit_file" 2>/dev/null; then
            printf '[WARN][autostart] 桌面自启动项残留：%s\n' "$unit_file"
            attention=1
        fi
    done

    for unit_file in "$APP_DIR" /etc/cems /etc/vrv/sys.conf /boot/proc.kallsyms.map; do
        if [[ -e "$unit_file" ]]; then
            printf '[WARN][filesystem] 目录或文件残留：%s\n' "$unit_file"
            attention=1
        fi
    done

    if [[ -e /usr/bin/dpkg.back || -e /usr/bin/dpkg.sh ]]; then
        printf '[HIGH][dpkg_wrapper] 发现 /usr/bin/dpkg.back 或 /usr/bin/dpkg.sh，请核对 /usr/bin/dpkg 是否为原生 ELF！\n'
        attention=1
    fi

    for bak_file in \
        /usr/bin/mate-screenshot.bak \
        /usr/bin/zenity.bak \
        /etc/cups/cupsd.conf.bak \
        /usr/share/samba/smb.conf_cems_back \
        /etc/default/.grub_bak/grub \
        /etc/.sysctl_bak/sysctl.conf \
        /etc/baseline_recover/recover.conf; do
        if [[ -e "$bak_file" ]]; then
            printf '[INFO][policy_backup] 发现历史策略备份（请人工确认原功能是否正常）：%s\n' "$bak_file"
            attention=1
        fi
    done

    if command -v iptables >/dev/null 2>&1 && [[ $EUID == 0 ]]; then
        if iptables -S 2>/dev/null | grep -Eq 'CEMS_EXCEPT_(IN|OUT)'; then
            printf '[WARN][firewall] 运行态 iptables 仍挂载 CEMS_EXCEPT 规则链。\n'
            attention=1
        fi
    fi

    if [[ "$attention" == 0 ]]; then
        printf '[通过] 未发现任何已知 CEMS 关联进程、钩子、服务单元或配置残留。\n'
    fi
    printf '============================================================\n'
    [[ "$attention" == 0 ]]
}

clean_orphans() {
    [[ $EUID == 0 ]] || { printf '错误：执行 clean-orphans 需要管理员权限（root）。\n' >&2; exit 1; }
    local state backup_dir tmp_preload changed_ld=0 reload_systemd=0 unit unit_path auto_file
    state=$(package_state)
    if [[ "$state" != "not-installed" ]]; then
        printf '收尾中止：当前软件包状态为 %s（尚未完成卸载），请先通过官方途径完成卸载。\n' "$state" >&2
        exit 1
    fi
    if [[ -d "$APP_DIR" ]] && [[ -n $(find "$APP_DIR" -mindepth 1 -maxdepth 1 -print -quit 2>/dev/null) ]]; then
        printf '收尾中止：检测到 %s 仍非空，已停止自动清理。\n' "$APP_DIR" >&2
        exit 1
    fi

    mkdir -p /var/backups
    backup_dir="/var/backups/cems-orphan-clean-$(date +%Y%m%d-%H%M%S)"
    mkdir -m 700 -p "$backup_dir/systemd" "$backup_dir/autostart"
    printf '备份目录：%s\n' "$backup_dir"

    if [[ -f /etc/ld.so.preload ]]; then
        cp -a -- /etc/ld.so.preload "$backup_dir/ld.so.preload.bak"
        tmp_preload=$(mktemp "$backup_dir/ld.so.preload.new.XXXXXX")
        while IFS= read -r line || [[ -n "$line" ]]; do
            local stripped=${line%%#*}
            stripped=${stripped#"${stripped%%[![:space:]]*}"}
            stripped=${stripped%"${stripped##*[![:space:]]}"}
            if [[ "$stripped" == /opt/apps/cn.com.vrv.cems/* ]] && [[ ! -e "$stripped" ]]; then
                printf '移除悬空预加载项：%s\n' "$stripped"
                changed_ld=1
                continue
            fi
            printf '%s\n' "$line" >> "$tmp_preload"
        done < /etc/ld.so.preload
        if [[ "$changed_ld" == 1 ]]; then
            chmod --reference=/etc/ld.so.preload "$tmp_preload" 2>/dev/null || chmod 644 "$tmp_preload"
            chown --reference=/etc/ld.so.preload "$tmp_preload" 2>/dev/null || true
            mv -f -- "$tmp_preload" /etc/ld.so.preload
        else
            rm -f -- "$tmp_preload"
        fi
    fi

    if [[ -f /etc/ld.so.conf ]] && grep -Fq '/opt/apps/cn.com.vrv.cems' /etc/ld.so.conf; then
        cp -a -- /etc/ld.so.conf "$backup_dir/ld.so.conf.bak"
        sed -i '\|/opt/apps/cn\.com\.vrv\.cems|d' /etc/ld.so.conf
        changed_ld=1
        printf '已清理 /etc/ld.so.conf 中的失效 CEMS 路径。\n'
    fi
    if [[ "$changed_ld" == 1 ]] && command -v ldconfig >/dev/null 2>&1; then
        ldconfig || true
    fi

    for unit in "${KNOWN_UNITS[@]}"; do
        for unit_path in "/lib/systemd/system/$unit" "/usr/lib/systemd/system/$unit" "/etc/systemd/system/$unit"; do
            if [[ -f "$unit_path" ]] && grep -Fq '/opt/apps/cn.com.vrv.cems' "$unit_path"; then
                cp -a -- "$unit_path" "$backup_dir/systemd/$(printf '%s' "$unit_path" | tr '/' '_')"
                systemctl disable "$unit" >/dev/null 2>&1 || true
                rm -f -- "/etc/systemd/system/multi-user.target.wants/$unit" "$unit_path"
                reload_systemd=1
                printf '已清理失效服务单元：%s\n' "$unit_path"
            fi
        done
    done
    if [[ -f /etc/init.d/cems ]] && grep -Fq '/opt/apps/cn.com.vrv.cems' /etc/init.d/cems; then
        cp -a -- /etc/init.d/cems "$backup_dir/etc_init.d_cems.bak"
        rm -f -- /etc/init.d/cems
        reload_systemd=1
        printf '已清理失效启动脚本：/etc/init.d/cems\n'
    fi
    if [[ "$reload_systemd" == 1 ]] && command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
        systemctl daemon-reload || true
        systemctl reset-failed >/dev/null 2>&1 || true
    fi

    for auto_file in "${KNOWN_AUTOSTARTS[@]}"; do
        if [[ -f "$auto_file" ]] && grep -Fq '/opt/apps/cn.com.vrv.cems' "$auto_file"; then
            cp -a -- "$auto_file" "$backup_dir/autostart/"
            rm -f -- "$auto_file"
            printf '已清理失效桌面自启动项：%s\n' "$auto_file"
        fi
    done

    if [[ -d /etc/cems ]]; then
        cp -a -- /etc/cems "$backup_dir/etc_cems"
        rm -rf -- /etc/cems
        printf '已清理遗留配置目录：/etc/cems\n'
    fi
    if [[ -f /boot/proc.kallsyms.map ]]; then
        mv -f -- /boot/proc.kallsyms.map "$backup_dir/boot_proc.kallsyms.map.bak"
        printf '已移走遗留符号表：/boot/proc.kallsyms.map\n'
    fi
    rmdir "$APP_DIR" 2>/dev/null || true
}

export_bundle() {
    local out_dir=${1:-$(default_desktop_dir)}
    mkdir -p "$out_dir"
    local work_dir bundle_path
    work_dir=$(mktemp -d /tmp/cems-diag-XXXXXX)
    bundle_path="${out_dir}/cems-diagnostic-$(hostname 2>/dev/null || echo host)-$(date +%Y%m%d-%H%M%S).tar.gz"

    check_residuals > "$work_dir/report.txt" || true
    cat "$work_dir/report.txt"
    mkdir -p "$work_dir/snapshots"
    for f in /etc/os-release /etc/ld.so.preload /etc/ld.so.conf; do
        if [[ -r "$f" ]]; then
            cp -a -- "$f" "$work_dir/snapshots/$(printf '%s' "${f#/}" | tr '/' '_')"
        fi
    done
    tar -czf "$bundle_path" -C "$work_dir" .
    chmod 0644 "$bundle_path" 2>/dev/null || true
    rm -rf -- "$work_dir"
    printf '\n[已导出] 诊断压缩包已保存至：%s\n' "$bundle_path"
}

case ${1:-check} in
    version|--version|-v)
        printf 'cems-doctor-bash v%s\n' "$VERSION"
        ;;
    check|--check)
        if check_residuals; then exit 0; else exit 2; fi
        ;;
    clean-orphans|--clean-orphans)
        clean_orphans
        if check_residuals; then exit 0; else exit 2; fi
        ;;
    export-bundle|--export-bundle)
        out_dir=$(default_desktop_dir)
        if [[ ${2:-} == "--out-dir" && -n ${3:-} ]]; then
            out_dir=$3
        fi
        export_bundle "$out_dir"
        ;;
    *)
        printf '用法: %s {check|clean-orphans|export-bundle|version}\n' "$0" >&2
        exit 1
        ;;
esac
