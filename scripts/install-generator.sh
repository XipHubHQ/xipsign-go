#!/bin/sh
# Downloads openapi-generator-cli 7.17.0 into the directory named, from PyPI's wheel of that version,
# which holds the same jar as Maven Central, since Maven Central turns GitHub's runners away. The
# wheel is checked against the sha-256 PyPI publishes for it before it is opened, and the jar taken
# from it against the sha-1 Maven Central publishes for it and the sha-256 of the copy this SDK was
# generated with. The test workflow runs it on its runner, then names the jar in
# OPENAPI_GENERATOR_JAR for scripts/generate.sh.
set -eu
dir=${1:?usage: sh scripts/install-generator.sh DIRECTORY}
version=7.17.0
jar=openapi-generator-cli-$version.jar
sha1=7ddf2ce9a8b745c8c8c01046435b05362d0bee2d
sha256=25d6bd8273dd2be99979d544b62ea43f0ce1975f1aa582678b5093d1e7fcfce8
wheel=openapi_generator_cli-$version-py3-none-any.whl
wheel_url=https://files.pythonhosted.org/packages/f8/3e/9ef133eaf0c5f703a23f07fbf29b5bba15ffd148a4c007181af45bf61538/$wheel
wheel_sha256=0a6f11e43598ed34c6a20c85dc9f1d4a81fe503a8ebcb58f8661b6f973c24d7b

mkdir -p "$dir"
curl -fsSL --retry 8 --max-time 300 -o "$dir/$wheel" "$wheel_url"
echo "$wheel_sha256  $dir/$wheel" | sha256sum -c -
unzip -p "$dir/$wheel" openapi_generator_cli/openapi-generator.jar >"$dir/$jar"
echo "$sha1  $dir/$jar" | sha1sum -c -
echo "$sha256  $dir/$jar" | sha256sum -c -
rm "$dir/$wheel"
