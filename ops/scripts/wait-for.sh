#!/usr/bin/env sh
# wait-for.sh HOST PORT TIMEOUT(s)
set -e
HOST="$1"
PORT="$2"
TIMEOUT="${3:-60}"

start_ts=$(date +%s)
while :
do
  (echo > /dev/tcp/$HOST/$PORT) >/dev/null 2>&1 && break
  now_ts=$(date +%s)
  if [ $((now_ts - start_ts)) -ge $TIMEOUT ]; then
    echo "Timeout waiting for $HOST:$PORT" >&2
    exit 1
  fi
  sleep 1
done
