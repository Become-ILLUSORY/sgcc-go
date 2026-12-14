#!/bin/sh
set -e
# Bind-mounted /data may be owned by the host user; fix ownership, then drop privileges.
mkdir -p /data
chown -R sgcc:sgcc /data 2>/dev/null || true
exec su-exec sgcc:sgcc /app/sgcc-go "$@"
