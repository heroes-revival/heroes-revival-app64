# . env.sh : where the tools are. Set ANDROID_HOME, NDK or CMAKE before to use others.
if [ -z "${ANDROID_HOME:-}" ] && [ -n "${LOCALAPPDATA:-}" ]; then ANDROID_HOME=$(cygpath -m "$LOCALAPPDATA")/Android/Sdk; fi
: "${ANDROID_HOME:?set it to the folder of the Android SDK}"
: "${NDK:=$ANDROID_HOME/ndk/27.2.12479018}"
: "${CMAKE:=cmake}"
BT=$ANDROID_HOME/build-tools/36.0.0
PLATFORM=$ANDROID_HOME/platforms/android-33/android.jar
BIN=$(echo "$NDK"/toolchains/llvm/prebuilt/*/bin)
EXE=; if [ -f "$BIN/clang.exe" ]; then EXE=.exe; fi
for f in "$BIN/clang$EXE" "$BT/aapt2$EXE" "$BT/zipalign$EXE" "$PLATFORM"; do
	[ -f "$f" ] || { echo "missing: $f (see README.md, Building it yourself)" >&2; exit 1; }
done
