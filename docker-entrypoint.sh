#!/bin/sh
set -eu

mkdir -p /data/storage /app/storage/framework/sessions /app/storage/logs
# Releases uploaded before the local disk moved to /data/storage.
if [ -d /data/firmware ] && [ ! -e /data/storage/firmware ]; then
  mv /data/firmware /data/storage/firmware
fi

/app/server migrate --force
/app/server devices:reset-presence
exec /app/server serve --host 0.0.0.0 --port 8080
