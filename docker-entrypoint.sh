#!/bin/sh
# The first start: a configuration with nothing in it yet — all is set on the web interface.
set -e
if [ ! -f /data/config.yaml ]; then
  printf 'web:\n    listen: ":8595"\n' > /data/config.yaml
fi
# rclone's own configuration kept with the rest, so that a login to the storage survives an update.
export RCLONE_CONFIG="${RCLONE_CONFIG:-/data/rclone.conf}"
exec /app/feed-my-accounting --config /data/config.yaml "$@"
