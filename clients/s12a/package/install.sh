#!/bin/sh
set -eu
umask 077
cd "$(dirname "$0")"
root=/data/xiaoseek-s12a
[ -x /usr/bin/mico_aivs_lab ] && grep -q 'meson/axg_32' /etc/openwrt_release || {
    echo 'This package targets the S12A LEDE 32-bit firmware with mico_aivs_lab.' >&2; exit 1;
}
case "$(micocfg_model 2>/dev/null)" in
    S12A|s12a) ;;
    *) echo "Cannot confirm model S12A." >&2; exit 1 ;;
esac
sha256sum -c SHA256SUMS >/dev/null
mkdir -p "$root"
# Keep an interrupted install away from the files used by a running client.
stage=$(mktemp -d "$root/.install.XXXXXX")
cleanup() { rm -f "$stage/client.gz" "$stage/launch.sh" "$stage/xiaoseek-s12a" "$stage/config.json"; rmdir "$stage" 2>/dev/null || :; }
trap cleanup EXIT
cp client.gz launch.sh xiaoseek-s12a "$stage/"
chmod 700 "$stage/launch.sh" "$stage/xiaoseek-s12a"
gzip -t "$stage/client.gz"
for name in client.gz xiaoseek-s12a; do mv -f "$stage/$name" "$root/$name"; done
# A managed speaker may have local boot actions in its launcher.
if [ ! -e "$root/launch.sh" ] || cmp -s "$stage/launch.sh" "$root/launch.sh"; then
    mv -f "$stage/launch.sh" "$root/launch.sh"
else
    echo "Keeping existing launch.sh. Compare the packaged launcher before upgrading."
fi
if [ ! -f "$root/config.json" ]; then
    cp config.example.json "$stage/config.json"
    # A concurrent install must preserve the configuration created first.
    ln "$stage/config.json" "$root/config.json" 2>/dev/null || [ -f "$root/config.json" ]
fi
echo 'Installed under /data/xiaoseek-s12a. Configure config.json, then run launch.sh -check.'
