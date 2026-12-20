# Infrared for Android

This is an ARM64 Android app preview that embeds the Infrared Go runtime as a JNI shared library. The app writes the editor contents into its private files directory and invokes the Luau VM in-process.

## Requirements

- Android 10 (API 29) or newer
- ARM64 / arm64-v8a device
- No account or network connection is required for local scripts

The APK is debug-signed for preview installs. It is not a Play Store release.

## Build

From the repository root, build the Go shared library with Android NDK r29 and Go 1.27.5:

```sh
export ANDROID_NDK_HOME=/path/to/android-ndk
toolchain="$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/linux-x86_64/bin"
export ANDROID_NDK_CC="$toolchain/aarch64-linux-android29-clang"
export CC="$ANDROID_NDK_CC"
export CXX="$toolchain/aarch64-linux-android29-clang++"

GOOS=android GOARCH=arm64 CGO_ENABLED=1 \
  go build -buildmode=c-shared -o android/app/src/main/jniLibs/arm64-v8a/libinfrared.so .
gradle -p android :app:assembleDebug
```

The Android CI workflow builds this APK and validates the vendored FFI ABI before packaging.

## Current limitations

- ARM64 only.
- SDL3, audio, and Skia APIs are not available in the Android build.
- The editor currently reports execution success or errors; it is not yet a full project manager or debugger.
- Go FFI callbacks are not available on Android yet.
- iOS is not supported by the current vendored FFI backend.
