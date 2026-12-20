#!/bin/sh
set -e
SRC=third_party/luau
DST=luau/core

mkdir -p $DST
rm -f $DST/*.cpp $DST/*.h

rm -rf luau/include && mkdir -p luau/include

find $SRC/VM/src $SRC/Common/src $SRC/Bytecode/src $SRC/Ast/src $SRC/Compiler/src $SRC/Config/src $SRC/Require/src \
  \( -name '*.cpp' -o -name '*.h' \) -exec cp {} $DST/ \;

# Keep CodeGen separate so its C++17 sources can be linked as a dedicated cgo package.
mkdir -p luau/codegen
rm -f luau/codegen/*.cpp luau/codegen/*.h
find $SRC/CodeGen/src \
  \( -name '*.cpp' -o -name '*.h' \) -exec cp {} luau/codegen/ \;

for d in Common VM Bytecode Ast Compiler Config Require CodeGen; do
  cp -r $SRC/$d/include/. luau/include/
done

cp $SRC/LICENSE.txt luau/LICENSE-luau.txt
cp $SRC/lua_LICENSE.txt luau/LICENSE-lua.txt
git -C $SRC describe --tags --always > luau/LUAU_VERSION