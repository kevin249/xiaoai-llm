#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
case "${1:-}" in
  LX04) module="$root/clients/lx04"; api=27 ;;
  X08E) module="$root/clients/x08e"; api=28 ;;
  *) echo 'Usage: build-voice.sh LX04|X08E' >&2; exit 2 ;;
esac
src="$module/android"
model=$1
: "${ANDROID_JAR:?path to Android API 28 android.jar}"
: "${D8_JAR:?path to Android build-tools lib/d8.jar}"
: "${WEBSOCKET_JAR:?path to Java-WebSocket 1.5.7}"
: "${SLF4J_JAR:?path to slf4j-api 1.7.36}"
: "${SIGNING_STORE:?path to deployment keystore}"
: "${SIGNING_PASS:?keystore password}"
: "${ANDROID_NDK_HOME:?Android NDK with the ARMv7 API 28 compiler}"
export SIGNING_PASS
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/classes" "$work/dex"
mkdir -p "$work/lib/armeabi-v7a"
manifest="$src/AndroidManifest.xml"
library=libxiaoseek_ha.so
(cd "$module" && CGO_ENABLED=1 GOOS=android GOARCH=arm GOARM=7 \
  CC="$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/linux-x86_64/bin/armv7a-linux-androideabi${api}-clang" \
  go build -buildvcs=false -trimpath -ldflags='-s -w' -o "$work/lib/armeabi-v7a/$library" ./cmd/voice)
set -- "$src"/*.java
javac --release 8 -encoding UTF-8 -classpath "$ANDROID_JAR:$WEBSOCKET_JAR:$SLF4J_JAR" -d "$work/classes" "$@"
jar cf "$work/classes.jar" -C "$work/classes" .
set -- "$work/classes.jar"
set -- "$@" "$WEBSOCKET_JAR" "$SLF4J_JAR"
java -cp "$D8_JAR" com.android.tools.r8.D8 --min-api "$api" --lib "$ANDROID_JAR" --output "$work/dex" "$@"
aapt package -f -M "$manifest" -I "$ANDROID_JAR" -F "$work/app.apk"
(cd "$work/dex" && aapt add "$work/app.apk" classes.dex >/dev/null)
(cd "$work" && aapt add "$work/app.apk" "lib/armeabi-v7a/$library" >/dev/null)
out="$root/apk/XiaoSeek-$model.apk"
mkdir -p "$(dirname "$out")"
apksigner sign --v4-signing-enabled false --ks "$SIGNING_STORE" --ks-pass env:SIGNING_PASS --out "$out" "$work/app.apk"
apksigner verify "$out"
