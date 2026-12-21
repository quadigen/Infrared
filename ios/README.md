# Infrared for iOS

This directory contains a SwiftUI host app and the build script for the Infrared Go runtime.

The iOS build is an ARM64 static library packaged as an XCFramework. It is not a standalone executable, and CI does not produce a signed IPA. Open the generated Xcode project in Xcode and sign the app with your own Apple Developer team before installing it on a device.

## Build

Requirements:

- macOS with Xcode and the iOS SDK
- Go 1.27.5 or newer
- XcodeGen

Run:

```sh
brew install xcodegen
./ios/build.sh
```

The script produces:

- `ios/Infrared/Frameworks/Infrared.xcframework`
- `ios/Infrared.xcodeproj`

Open the Xcode project, select your development team under Signing & Capabilities, and run it on a provisioned iOS device.

## Runtime constraints

- Luau native code generation is disabled on iOS. The VM runs bytecode.
- The custom in-memory native object linker is disabled on iOS.
- The app uses its Documents directory as its working directory.
- Runtime FFI and linked native objects are disabled in this preview. The FFI header parser needs a Clang executable, which cannot be run as a child process in an iOS app.
- Native dependencies must be built before packaging and wrapped through app-native Swift/Objective-C bindings. iOS apps cannot download and execute arbitrary libraries.
- SDL3 windowing, SDL3_mixer audio, SkiaSharp, and Vulkan are not included in this iOS preview.
- The sample app is a basic source editor and Luau runner, not a full project editor.
