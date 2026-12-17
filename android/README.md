# goneo for Android TV

Both APKs run on 32-bit ARMv7 and 64-bit ARM Android devices with Android 6.0 (API 23) or newer. They support TV remotes and two gamepads. A touchscreen, Google Play services and a network connection are optional.

| [Download from GitHub Releases](https://github.com/gregcmartin/goneogeo/releases) | On launch |
| --- | --- |
| [goneo-android.apk](https://github.com/gregcmartin/goneogeo/releases/download/android-v1.0.0/goneo-android.apk) | Open the cartridge library. Bring your own game ZIP. |
| [goneo-baja-tour.apk](https://github.com/gregcmartin/goneogeo/releases/download/android-v1.0.0/goneo-baja-tour.apk) | Play the [Baja Tour homebrew](https://github.com/gregcmartin/neobaja). Press **Back** and select **Cartridges** for the library. |

Choose one APK. They share the app ID `io.github.gregcmartin.goneo` and can replace each other when signed with the same key. The release includes [SHA-256 checksums](https://github.com/gregcmartin/goneogeo/releases/download/android-v1.0.0/SHA256SUMS).

Tested on an **onn. 4K Pro** running 32-bit Android 14 and an **ARM64 Android TV emulator** running API 34. The app targets Android-based Fire OS devices too. Physical Fire TV testing is still pending. Check [Amazon’s model list](https://developer.amazon.com/docs/device-specs/identify-fire-tv-devices.html) for the OS and Android level. Vega OS devices cannot use these APKs.

## Install and play

Open the APK with a file manager on your TV or install it from a computer with [Android platform tools](https://developer.android.com/tools/releases/platform-tools). For ADB, enable debugging on the TV and approve the computer on its screen. If the TV uses Wireless debugging, use its pairing screen and `adb pair` first. The connection port can differ from the pairing port.

```sh
adb connect TV_IP:PORT
adb devices -l
adb -s TV_IP:PORT install -r goneo-baja-tour.apk
```

Open **goneo** from Apps. If the launcher hides sideloaded apps, run the following command.

```sh
adb -s TV_IP:PORT shell am start -n io.github.gregcmartin.goneo/.MainActivity
```

For the plain build, choose **Import ZIP** in the library. On TVs without a document picker, open goneo once to create the folder, then copy ZIPs over ADB and choose **Refresh folder**.

```sh
adb -s TV_IP:PORT push game.zip /sdcard/Android/data/io.github.gregcmartin.goneo/files/roms/
```

Use the set filename and leave the ZIP intact. Keep any parent sets and optional `neogeo.zip` in the same folder. The app selects Run Game automatically when using the bundled NeoOpenBIOS. The packaged Baja game has its own folder and saves, separate from imported cartridges that use the same `neodrift` layout.

## Controls

| Action | Android gamepad | TV remote |
| --- | --- | --- |
| Navigate and confirm | D-pad and A | Direction ring and OK |
| Move | D-pad or left stick | Direction ring |
| Neo Geo A / B / C / D | A / B / X / Y | OK / rewind / fast-forward / gamepad required for D |
| Start | Start | Play/Pause or **Back → Press Start** |
| Coin / Select | Select or L1 / R1 | **Back → Insert coin** for arcade games |
| Emulator menu | Back or Menu | Back |

**Baja Tour with a remote.** Press **OK** at the title, choose a course with Up/Down and a driver with Left/Right, then press **OK** again. During the countdown or race, tap **OK** to toggle the gas so you can steer with one thumb. Down brakes and Up boosts. With a gamepad, press Start at the title, hold A for gas, and use B to brake or X to boost. Physical button labels can vary with controller firmware.

**Save and resume.** Press **Back** to pause. On the Slot row, press Left or Right to choose one of nine slots. Saving requires confirmation. Automatic checkpoints are separate, update every 30 seconds and flush on pause or exit. A different game or BIOS revision starts its own checkpoint. Android stores the saves in app-private storage. Uninstalling the app or clearing its data can remove both the saves and imported ZIPs.

## Build from source

Use macOS or Linux, Go 1.25+, JDK 17, Bash, zip, OpenSSL and the [Android SDK command-line tools](https://developer.android.com/studio#command-tools). Set `JAVA_HOME` and `ANDROID_HOME` to your local installations. The build uses SDK tools directly.

```sh
sdkmanager "platforms;android-35" "build-tools;35.0.0" "ndk;28.2.13676358" "platform-tools"
make android
```

This writes `dist/goneo-android.apk`. To build the homebrew edition, clone [neobaja](https://github.com/gregcmartin/neobaja) beside this checkout, or set `BAJA_DIR`. The build looks first for `build/native/roms/neodrift.zip`, then `roms/neodrift.zip`. Set `BAJA_ROM` to choose an exact file. An integration test boots that ZIP, starts a race, checks acceleration and PCM audio, then tests a save and resume before packaging.

```sh
git clone https://github.com/gregcmartin/neobaja.git ../neobaja
make android-baja
```

The first build creates a private signing key and password under `~/.android/goneo/`. Keep that directory private and backed up for updates. Set `GONEO_SIGNING_DIR` to use a different signing directory. Locally signed builds and official downloads have different signers unless built with the release key.

## Code layout

- [AndroidManifest.xml](AndroidManifest.xml) and [src](src) define launcher integration, focus navigation, inputs, fullscreen video and stereo audio.
- [build.sh](build.sh) builds both native libraries, generates the [launcher art](art), packages the APK and checks signing and alignment.
- [The JNI bridge](../cmd/goneo-android) passes input and direct buffers to [the TV game loop](../internal/tv). The native 320 × 224 framebuffer scales to the display with its aspect ratio intact. Scale2x and Scale4x are desktop options.
- [Shared session code](../internal/session) handles BIOS and cartridge loading, sound resampling, backup RAM and saves on both platforms.
