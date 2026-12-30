#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
: "${ANDROID_HOME:?Set the Android SDK directory}" "${ZXING_JAR:?Set the ZXing core 3.5.3 jar path}"
echo "8d8064c1636fdaef7189dd9055c7d59950a8940a12f2293956446ec3c109fd82  $ZXING_JAR" | sha256sum --check
bt="$ANDROID_HOME/build-tools/${BUILD_TOOLS_VERSION:-34.0.0}"
android="$ANDROID_HOME/platforms/android-35/android.jar"
mkdir -p build
out=$(mktemp -d build/compile.XXXXXXXX)
trap 'rm -rf -- "$out"' EXIT
mkdir -p "$out"/{classes,dex,tests}
javac -encoding UTF-8 --release 8 -classpath "$android:$ZXING_JAR" -d "$out/classes" src/*.java
javac -encoding UTF-8 --release 8 -classpath "$out/classes:$ZXING_JAR" -d "$out/tests" tests/*.java
java -ea -classpath "$out/tests:$out/classes:$ZXING_JAR" local.nassimhub.ClientTest
jar cf "$out/classes.jar" -C "$out/classes" .
"$bt/d8" --lib "$android" --min-api 26 --output "$out/dex" "$out/classes.jar" "$ZXING_JAR"
"$bt/aapt2" link -I "$android" --manifest AndroidManifest.xml --min-sdk-version 26 --target-sdk-version 35 -o "$out/base.apk"
jar uf "$out/base.apk" -C "$out/dex" classes.dex
"$bt/zipalign" -f 4 "$out/base.apk" build/NasSimHub-unsigned.apk
"$bt/aapt" dump badging build/NasSimHub-unsigned.apk | grep -E '^(package|sdkVersion|targetSdkVersion|launchable-activity):'
