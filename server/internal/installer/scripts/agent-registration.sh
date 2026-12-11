wait_agent_registration() {
    attempt=0
    while [ "$attempt" -lt 60 ]; do
        if grep -q '"agent_id"[[:space:]]*:[[:space:]]*"[^"][^"]*"' "$1"; then
            cf_ui "$2 已注册到面板。"
            return 0
        fi
        attempt=$((attempt + 1))
        sleep 2
    done
    if [ "$INIT_SYSTEM" = systemd ]; then
        journalctl -u "$2" -n 10 --no-pager >&2 || true
    else
        tail -n 10 "$3" >&2 || true
    fi
    echo "$2 尚未注册。请检查设备能否访问面板地址；安装命令可能已过期或已被使用，请在面板重新生成。" >&2
    return 1
}
