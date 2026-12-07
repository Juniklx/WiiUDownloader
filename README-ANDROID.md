# WiiUDownloader for Android (development)

This fork is the Android port of [Xpl0itU/WiiUDownloader](https://github.com/Xpl0itU/WiiUDownloader).

**Status: planning and architecture baseline. No Android APK is available yet.**

## Direction

- Android UI: Kotlin + Jetpack Compose.
- Downloader/catalog/decryption core: reuse the existing Go package where feasible.
- Initial ABI target: `arm64-v8a`.
- CI/build: GitHub Actions.
- Desktop GTK frontend remains separate and unchanged.

The Go-to-Android bridge is still under evaluation. We will not assume gomobile works with the current Go toolchain until a CI proof of concept confirms it.

See [docs/ANDROID_PORT.md](docs/ANDROID_PORT.md) for the architecture, feature scope, implementation phases, and acceptance criteria.

## License

This project retains the upstream GPL-3.0 license. See [LICENSE](LICENSE).
