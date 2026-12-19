#!/bin/sh
# Compiles t.c for 32-bit ARM in five ways, for "app64 -cputest cputest".
# want.txt is what a real processor answered.
set -eu
cd "$(dirname "$0")/.." && . ./env.sh && cd cputest
make() { out=$1; shift; "$BIN/clang$EXE" --target=armv7a-linux-androideabi21 -shared -nostdlib -fPIC -ffreestanding "$@" -o "$out.so" t.c $("$BIN/clang$EXE" --target=armv7a-linux-androideabi21 -print-libgcc-file-name); }
make thumb -O2 -mthumb -mfpu=vfpv3-d16
make arm -O2 -marm -mfpu=vfpv3-d16
make thumbO0 -O0 -mthumb -mfpu=vfpv3-d16
make neon -O3 -mthumb -mfpu=neon
make neonarm -O3 -marm -mfpu=neon
