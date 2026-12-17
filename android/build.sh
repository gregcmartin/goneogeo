#!/usr/bin/env bash
# Build one sideloadable ARMv7 + ARM64 APK with the SDK, NDK and JDK.
set -euo pipefail
cd "$(dirname "$0")/.."
sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-"$HOME/Library/Android/sdk"}}
if [[ ! -d "$sdk" && -d /opt/homebrew/share/android-commandlinetools ]]; then
    sdk=/opt/homebrew/share/android-commandlinetools
fi
if [[ -z ${JAVA_HOME:-} && -d /opt/homebrew/opt/openjdk@17 ]]; then
    export JAVA_HOME=/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home
fi
export PATH="${JAVA_HOME:+$JAVA_HOME/bin:}$PATH"
ndk=${ANDROID_NDK_HOME:-"$sdk/ndk/28.2.13676358"}
bt="$sdk/build-tools/35.0.0"
jar="$sdk/platforms/android-35/android.jar"
case "$(uname -s)" in
    Darwin) host=darwin-x86_64 ;;
    Linux) host=linux-x86_64 ;;
    *) echo "Build on macOS or Linux" >&2; exit 1 ;;
esac
bin="$ndk/toolchains/llvm/prebuilt/$host/bin"
for tool in "$jar" "$bin/clang" "$bt/aapt2"; do
    [[ -f "$tool" ]] || { echo "Missing $tool. See android/README.md." >&2; exit 1; }
done

mkdir -p dist
out=$(mktemp -d "$PWD/dist/android.XXXXXX")
trap 'rm -rf "$out"' EXIT
mkdir -p "$out"/{classes,res/drawable-xhdpi,res/values,assets/licenses}
cp LICENSE NOTICE.md internal/biosdata/assets/neopenbios.LICENSE "$out/assets/licenses/"
goroot=$(go env GOROOT)
if [[ ! -f "$goroot/LICENSE" ]]; then goroot="$goroot/.."; fi
cp "$goroot/LICENSE" "$out/assets/licenses/Go-LICENSE"
variant=${1:-plain}
case "$variant" in
    plain) label=goneo; apk=dist/goneo-android.apk ;;
    baja)
        label="goneo · Baja Tour"
        apk=dist/goneo-baja-tour.apk
        dir=${BAJA_DIR:-"../neobaja"}
        game=${BAJA_ROM:-"$dir/build/native/roms/neodrift.zip"}
        if [[ ! -s "$game" && -z ${BAJA_ROM:-} ]]; then game="$dir/roms/neodrift.zip"; fi
        cp "$game" "$out/assets/neodrift.zip"
        cp "$dir/roms/Forge68-LICENSE.txt" "$out/assets/licenses/"
        BAJA_ROM="$out/assets/neodrift.zip" go test ./internal/tv -run '^TestBaja$' -count=1
        ;;
    *) echo "Usage: $0 [plain|baja]" >&2; exit 1 ;;
esac
printf '<resources><string name="app_name">%s</string></resources>\n' "$label" > "$out/res/values/strings.xml"
go run ./android/art "$out/res/drawable-xhdpi" "$variant"
"$bt/aapt2" compile --dir "$out/res" -o "$out/resources.zip"
"$bt/aapt2" link -o "$out/app.apk" -I "$jar" --manifest android/AndroidManifest.xml \
    -A "$out/assets" "$out/resources.zip"

native() {
    mkdir -p "$out/lib/$1"
    GOOS=android GOARCH="$2" GOARM=7 CGO_ENABLED=1 CC="$bin/${3}23-clang" \
        go build -buildmode=c-shared -trimpath -ldflags '-s -w' \
        -o "$out/lib/$1/libgoneo.so" ./cmd/goneo-android
}
native armeabi-v7a arm armv7a-linux-androideabi
native arm64-v8a arm64 aarch64-linux-android
javac -encoding UTF-8 -source 8 -target 8 -bootclasspath "$bt/core-lambda-stubs.jar:$jar" -d "$out/classes" android/src/*.java
"$bt/d8" --lib "$jar" --min-api 23 --output "$out" "$out"/classes/io/github/gregcmartin/goneo/*.class
(cd "$out" && zip -q app.apk classes.dex lib/*/*.so)
"$bt/zipalign" -f 4 "$out/app.apk" "$out/aligned.apk"

# Use a project-specific signer. Updates require the original private key.
signing=${GONEO_SIGNING_DIR:-"$HOME/.android/goneo"}
key="$signing/release.p12"
pass="$signing/store.pass"
if [[ ! -e "$key" && ! -e "$pass" ]]; then
    (
        umask 077
        mkdir -p "$signing"
        set -C
        openssl rand -hex 32 > "$pass"
        keytool -genkeypair -storetype PKCS12 -keystore "$key" -alias goneo \
            -storepass:file "$pass" -keyalg RSA -keysize 3072 -validity 10000 -dname 'CN=goneo'
    )
fi
"$bt/apksigner" sign --ks "$key" --ks-key-alias goneo --ks-pass "file:$pass" \
    --v4-signing-enabled false --out "$out/signed.apk" "$out/aligned.apk"
"$bt/apksigner" verify "$out/signed.apk"
"$bt/zipalign" -c 4 "$out/signed.apk"
mv "$out/signed.apk" "$apk"
echo "Built $apk"
