#!/bin/sh
set -eu
umask 077
root=/data/xiaoseek-s12a
# Each launch gets a private executable. Linux keeps its inode while it runs.
work=$(mktemp -d /tmp/xiaoseek-s12a.XXXXXX)
cleanup() { rm -f "$work/client"; rmdir "$work" 2>/dev/null || :; }
trap cleanup EXIT
gzip -dc "$root/client.gz" > "$work/client"
chmod 700 "$work/client"
# Retain no unpacked files after the client starts. Opening fd 3 pins this version.
exec 3<"$work/client"
cleanup
trap - EXIT
exec /proc/self/fd/3 -config "$root/config.json" "$@"
