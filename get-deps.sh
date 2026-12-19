#!/bin/sh
# Downloads the translator (dynarmic) and the library it needs (Boost), in the
# exact versions this project was tried with, into third_party.
set -eu
cd "$(dirname "$0")"
mkdir -p third_party && cd third_party
if [ ! -d dynarmic ]; then
	git clone --no-checkout https://github.com/Vita3K/dynarmic
	git -C dynarmic -c core.autocrlf=false checkout -q e6fc9c5d8e6bad0572fd916a734d144d5048258c
	git -C dynarmic submodule update --init --recursive
	git -C dynarmic apply --ignore-whitespace ../../jit/dynarmic.patch
fi
if [ ! -d boost_1_86_0 ]; then
	curl -fLO https://archives.boost.io/release/1.86.0/source/boost_1_86_0.tar.bz2
	echo "1bed88e40401b2cb7a1f76d4bab499e352fa4d0c5f31c0dbae64e24d34d7513b  boost_1_86_0.tar.bz2" | sha256sum -c
	tar xjf boost_1_86_0.tar.bz2 boost_1_86_0/boost
	rm boost_1_86_0.tar.bz2
fi
