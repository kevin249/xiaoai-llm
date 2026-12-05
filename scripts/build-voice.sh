#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
case "${1:-}" in
  LX04) module="$root/clients/lx04"; api=27 ;;
  X08E) module="$root/clients/x08e"; api=28 ;;
  *) echo 'Usage: build-voice.sh LX04|X08E [voice|recovery]' >&2; exit 2 ;;
esac
src="$module/android"
model=$1
kind=${2:-voice}
: "${ANDROID_JAR:?path to Android API 28 android.jar}"
: "${D8_JAR:?path to Android build-tools lib/d8.jar}"
: "${SIGNING_STORE:?path to deployment keystore}"
: "${SIGNING_PASS:?keystore password}"
: "${ANDROID_NDK_HOME:?Android NDK with the ARMv7 API 28 compiler}"
export SIGNING_PASS
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/classes" "$work/dex"
mkdir -p "$work/lib/armeabi-v7a"
manifest="$src/AndroidManifest.xml"
classpath="$ANDROID_JAR"
out="$root/apk/XiaoSeek-$model.apk"
case "$kind" in
  voice)
    : "${WEBSOCKET_JAR:?path to Java-WebSocket 1.5.7}"
    : "${SLF4J_JAR:?path to slf4j-api 1.7.36}"
    library=libxiaoseek_ha.so
    command=./cmd/voice
    classpath="$classpath:$WEBSOCKET_JAR:$SLF4J_JAR"
    set -- "$src"/*.java "$root/clients/shared/android/ModelSpeechPlayer.java" ;;
  recovery)
    adapter="$root/recovery/$(basename "$module")"
    module="$root/recovery"
    manifest="$adapter/AndroidManifest.xml"
    library=libroom_recovery.so
    command=.
    out="$root/apk/XiaoSeek-$model-Recovery.apk"
    set -- "$src/Boot.java" "$src/RecoveryJob.java" "$src/Start.java" "$adapter/Bridge.java" ;;
  *) echo 'Expected voice or recovery' >&2; exit 2 ;;
esac
link_model=""
out=${XIAOSEEK_APK_OUT:-"$out"}
if [ "$kind" = recovery ]; then link_model="-X main.model=$model"; fi
(cd "$module" && CGO_ENABLED=1 GOOS=android GOARCH=arm GOARM=7 \
  CC="$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/linux-x86_64/bin/armv7a-linux-androideabi${api}-clang" \
  go build -buildvcs=false -trimpath -ldflags="-s -w $link_model" -o "$work/lib/armeabi-v7a/$library" "$command")
javac --release 8 -encoding UTF-8 -classpath "$classpath" -d "$work/classes" "$@"
jar cf "$work/classes.jar" -C "$work/classes" .
set -- "$work/classes.jar"
if [ "$kind" = voice ]; then set -- "$@" "$WEBSOCKET_JAR" "$SLF4J_JAR"; fi
java -cp "$D8_JAR" com.android.tools.r8.D8 --min-api "$api" --lib "$ANDROID_JAR" --output "$work/dex" "$@"
aapt package -f -M "$manifest" -I "$ANDROID_JAR" -F "$work/app.apk"
(cd "$work/dex" && aapt add "$work/app.apk" classes.dex >/dev/null)
(cd "$work" && aapt add "$work/app.apk" "lib/armeabi-v7a/$library" >/dev/null)
mkdir -p "$(dirname "$out")"
apksigner sign --v4-signing-enabled false --ks "$SIGNING_STORE" --ks-pass env:SIGNING_PASS --out "$out" "$work/app.apk"
apksigner verify "$out"
