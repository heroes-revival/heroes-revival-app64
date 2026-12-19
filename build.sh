#!/bin/sh
# Builds the parts the patcher puts together, into parts/:
#   base-64bit.apk   the 64-bit app, without the game
#   libheroes.so     the server as an Android program, for the 32-bit app
#   libheroes86.so   the same for emulators on PC processors
# Needs the server and the patcher next to this folder (or in SERVER and
# PATCHER). DEBUG=true makes an app that can be inspected; PACKAGE=name makes
# one that is installed beside the normal one.
set -eu
cd "$(dirname "$0")" && . ./env.sh
: "${SERVER:=../server}" "${PATCHER:=../patcher}"
SERVER=$(cd "$SERVER" && pwd) PATCHER=$(cd "$PATCHER" && pwd) HERE=$(pwd)
[ -f jit/out/libdynarmic.a ] || { echo "run get-deps.sh and jit/build.sh first" >&2; exit 1; }
stage=$(mktemp -d) && trap 'rm -rf "$stage"' EXIT
if command -v cygpath >/dev/null; then stage=$(cygpath -m "$stage") HERE=$(cygpath -m "$HERE"); fi
mkdir -p "$stage/lib/arm64-v8a" "$stage/classes" "$stage/assets" parts
page=-Wl,-z,max-page-size=16384
program() { # folder, name, output, GOARCH, compiler target
	(cd "$1" && CGO_ENABLED=1 GOOS=android GOARCH=$4 CC="$BIN/clang$EXE --target=$5" \
		go build -trimpath -ldflags "-s -w -extldflags=$page" -o "$3" "./cmd/$2")
}
CGO_ENABLED=1 GOOS=android GOARCH=arm64 CC="$BIN/clang$EXE --target=aarch64-linux-android26" \
	CXX="$BIN/clang++$EXE --target=aarch64-linux-android26" CGO_LDFLAGS=$page \
	go build -trimpath -buildmode=c-shared -tags "gpu dynarmic" -ldflags "-s -w -extldflags=$page" -o "$stage/lib/arm64-v8a/libheroes.so" . &
engine=$!
program "$SERVER" play "$stage/lib/arm64-v8a/libplay.so" arm64 aarch64-linux-android26 &
play=$!
program "$PATCHER" patch "$stage/lib/arm64-v8a/libpatch.so" arm64 aarch64-linux-android26 &
patch=$!
program "$SERVER" play "$HERE/parts/libheroes.so" arm armv7a-linux-androideabi21 &
arm=$!
program "$SERVER" play "$HERE/parts/libheroes86.so" 386 i686-linux-android21 &
x86=$!
for job in $engine $play $patch $arm $x86; do wait "$job"; done

cp "$PATCHER/rules/known-builds.json" "$stage/assets/"
sed "s/android:debuggable=\"false\"/android:debuggable=\"${DEBUG:-false}\"/" app/AndroidManifest.xml > "$stage/AndroidManifest.xml"
javac -source 8 -target 8 -nowarn -Xlint:-options -encoding UTF-8 -cp "$PLATFORM" -d "$stage/classes" app/src/heroes/revival/*.java
java -cp "$BT/lib/d8.jar" com.android.tools.r8.D8 --min-api 26 --lib "$PLATFORM" --output "$stage" "$stage"/classes/heroes/revival/*.class
"$BT/aapt2$EXE" compile --no-crunch --dir app/res -o "$stage/res.zip"
"$BT/aapt2$EXE" link -I "$PLATFORM" --manifest "$stage/AndroidManifest.xml" ${PACKAGE:+--rename-manifest-package "$PACKAGE"} \
	-A "$stage/assets" -o "$stage/base.apk" "$stage/res.zip"
(cd "$stage" && jar ufM base.apk classes.dex lib)
# Not signed: the patcher signs the finished app with the player's own key.
"$BT/zipalign$EXE" -f 4 "$stage/base.apk" parts/base-64bit.apk
ls -l parts
