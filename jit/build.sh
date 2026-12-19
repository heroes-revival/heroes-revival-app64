#!/bin/sh
# Builds the translator for 64-bit Android into jit/out. Needed once, and
# after changing jit.cpp.
set -eu
cd "$(dirname "$0")/.." && . ./env.sh && cd jit
"$CMAKE" -S . -B build -G Ninja ${NINJA:+-DCMAKE_MAKE_PROGRAM="$NINJA"} \
	-DCMAKE_TOOLCHAIN_FILE="$NDK/build/cmake/android.toolchain.cmake" -DANDROID_ABI=arm64-v8a -DANDROID_PLATFORM=android-26 \
	-DANDROID_STL=c++_static -DCMAKE_BUILD_TYPE=Release
"$CMAKE" --build build
mkdir -p out
find build -name "*.a" -exec cp {} out/ \;
