# Android port architecture

## Goal

Build an Android application for ARM64 that reuses the existing Go downloader core and provides a native Kotlin/Jetpack Compose interface. The upstream desktop application and its GTK frontend remain unchanged.

## Repository facts verified at the fork baseline

- Upstream baseline: `89f7494d4a925a1f06941f1fefdc93f1265411de`.
- The root Go module is `github.com/Xpl0itU/WiiUDownloader` and declares Go 1.26.0.
- The root package is `wiiudownloader`; it contains catalog, download, resume-state, ticket, TMD, and decryption logic.
- The GTK frontend lives in a separate module under `cmd/WiiUDownloader`. Its GTK/libadwaita dependencies must not be part of the Android app.
- The root package currently uses filesystem paths and an interface-based `ProgressReporter`. Android integration must account for scoped storage and lifecycle-safe progress/cancellation.
- `certificate.go` currently contains an HTTP URL. This is a security and compatibility investigation item; do not disable TLS verification or silently weaken transport security.

## Target architecture

```
android/
  app/                 Kotlin + Jetpack Compose application
  core-bridge/         Android-facing bridge to Go (mechanism TBD)
docs/
  ANDROID_PORT.md
.github/
  workflows/
```

The bridge is deliberately not committed to a specific technology yet. Before choosing gomobile/bind, JNI, or a generated C-shared interface, validate the current Go toolchain, exported API constraints, dependency compatibility, and Android NDK build in CI.

## Functional scope

The Android app is intended to cover the desktop application's user-facing capabilities:

1. Browse and search the title catalog.
2. Filter by title category and region.
3. Inspect a title and its related update/DLC entries.
4. Queue downloads and display per-file and aggregate progress.
5. Pause, resume, and cancel operations.
6. Resume interrupted downloads after process death or device restart where technically supported.
7. Decrypt and extract supported content.
8. Select an output directory through Android's Storage Access Framework.
9. Run long downloads through an appropriate foreground service with a persistent notification.
10. Persist queue state and report storage requirements/errors clearly.

Feature parity will be delivered incrementally; this document is a plan, not a claim that these features are implemented.

## Implementation phases

### Phase 0 — baseline and constraints
- Keep upstream `main` intact.
- Build and test the root Go package independently of GTK.
- Identify generated files such as the title database and make their generation reproducible.
- Audit filesystem assumptions, network endpoints, cancellation, and progress reporting.

### Phase 1 — bridge proof of concept
- Select and validate the Go-to-Android bridge.
- Expose a narrow API for catalog loading, title lookup, and a cancellable operation.
- Add ARM64 CI build and a minimal instrumentation/smoke test.

### Phase 2 — native Android shell
- Add Kotlin/Compose navigation, catalog list/search, title details, and error states.
- Implement SAF output selection and map Android URIs to safe Go I/O abstractions rather than assuming arbitrary filesystem paths.

### Phase 3 — download lifecycle
- Add queue persistence, progress events, cancellation/pause coordination, foreground execution, and restart recovery.
- Verify integrity and resume behavior with controlled test fixtures.

### Phase 4 — feature parity and release
- Port remaining workflows, run device tests, document limitations, and publish signed APKs through GitHub Actions.

## Acceptance criteria

- Android ARM64 APK builds reproducibly in GitHub Actions without a desktop PC.
- GTK/libadwaita is not pulled into the Android dependency graph.
- Core tests pass and bridge tests cover errors, cancellation, and progress.
- The app uses SAF for user-selected output locations.
- No TLS verification bypasses or hard-coded private credentials are introduced.
- GPL-3.0 notices and corresponding source are preserved in distributed builds.

## Legal and safety note

The project is GPL-3.0. Preserve the license and notices and provide the corresponding source when distributing binaries. Users must only retrieve and use content they are legally authorized to access.
