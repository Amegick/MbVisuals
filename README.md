# MB Visuals

A live visual player in a single HTML file, for parties, DJ sets and events. It runs as a web page (GitHub Pages) and as an app for Windows, Linux, macOS and Android, built by GitHub Actions.

![A MilkDrop effect](effect.png)

## Interface

![MB Visuals interface](interface.png)

## Features

- **Scenes and layers:** combine several layers per scene, with size, position, rotation, opacity and blend modes; switch scenes by hand or automatically with transitions.
- **Content:** videos and images, webcam, screen capture, text, shapes, clock, countdown, playlists and MilkDrop presets.
- **Effects:** audio and beat reactive effects, BPM timing, timed animations.
- **Webcam:** background removal or blur, chroma key, video adjustments.
- **Masks:** draw one stroke and the mask is ready.
- **Draw (raffles and games):** names, photos and videos; draw, elimination, ranking, teams and bingo, with presets and a QR code so guests can join from their phone.
- **Audio:** microphone, computer audio or the Mixxx mix.
- **Mixxx:** show the current track or play the matching video.
- **Control:** keyboard, MIDI and phone remote.
- **Output:** second window, second monitor or wireless screen, with resolution, FPS and bitrate settings.

## Install

Download the latest version from **Releases**:

| System | File |
|---|---|
| Windows | `.exe` (portable) |
| Linux | `.AppImage` or `.tar.gz` |
| macOS (Apple Silicon) | `.dmg` (unsigned: if blocked, run `xattr -cr "/Applications/MB Visuals.app"`) |
| Android | `.apk` (debug build) |

## Notes

- The QR code and wireless features need an internet connection.
- Some features depend on the platform: track reading from the system works only in the Windows and Linux apps (Linux needs `playerctl`), and the Android version has no desktop engine.
