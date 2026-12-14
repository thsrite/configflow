#!/bin/sh
# Container entrypoint (under tini): optionally update from source, validate startup, then run the server.
# 启用自动更新时先检查源码、按需构建。面板在此期间不可用，失败后回退再启动。
if [ "${CONFIGFLOW_AUTO_UPDATE:-0}" = "1" ]; then
    /usr/local/bin/configflow-autoupdate || echo "[auto-update] skipped after an unexpected error"
fi
/usr/local/bin/configflow -check || exit 1
# The server supervises the bundled Sub-Store itself and stops it on shutdown.
exec /usr/local/bin/configflow
