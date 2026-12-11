# Save the journal timestamp and the append log position immediately before start.
mark_agent_registration() {
    registration_since=-
    registration_inode=-
    registration_lines=0
    if [ -f "$1" ]; then
        registration_inode=$(stat -c %i "$1")
        registration_lines=$(awk 'END {print NR}' "$1")
    fi
    if [ "$INIT_SYSTEM" = systemd ]; then
        registration_since=$(date +@%s.%6N)
    fi
    printf '%s %s %s\n' "$registration_since" "$registration_inode" "$registration_lines"
}

registration_output() {
    if [ "$INIT_SYSTEM" = systemd ]; then
        journalctl -u "$1" --since "$registration_since" --no-pager 2>/dev/null
    fi
    if [ -f "$2" ]; then
        first_line=1
        # OpenRC start_pre can rotate the single-Agent log before exec.
        if [ "$(stat -c %i "$2")" = "$registration_inode" ]; then
            first_line=$((registration_lines + 1))
        fi
        tail -n "+$first_line" "$2"
    fi
}

wait_agent_registration() {
    read -r registration_since registration_inode registration_lines < "$4"
    attempt=0
    while [ "$attempt" -lt 60 ]; do
        if grep -q '"agent_id"[[:space:]]*:[[:space:]]*"[^"][^"]*"' "$1"; then
            cf_ui "$2 已注册到面板。"
            return 0
        fi
        if registration_output "$2" "$3" | grep -Fq 'Agent registration failed'; then break; fi
        attempt=$((attempt + 1))
        sleep 2
    done
    if [ "$INIT_SYSTEM" = systemd ]; then
        journalctl -u "$2" -n 10 --no-pager >&2 || true
    fi
    if [ -f "$3" ]; then
        tail -n 10 "$3" >&2 || true
    fi
    echo "$2 尚未注册。请检查设备能否访问面板地址；安装命令可能已过期或已被使用，请在面板重新生成。" >&2
    return 1
}
