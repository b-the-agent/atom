#!/bin/sh
set -eu

mkdir -p /data/firmware /app/storage/app/private /app/storage/framework/sessions /app/storage/logs
rm -rf /app/storage/app/private/firmware
ln -s /data/firmware /app/storage/app/private/firmware

/app/server migrate --force
exec /app/server serve --host 0.0.0.0 --port 8080
