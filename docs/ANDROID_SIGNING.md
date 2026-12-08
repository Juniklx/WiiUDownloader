# Permanent Android APK signing

GitHub Actions expects a repository Actions secret named `ANDROID_SIGNING_BUNDLE` containing a single JSON object with `keystore` (base64 PKCS12) and `password` (alphanumeric). The PKCS12 key alias must be `wiiudownloader`. Keep a private offline backup. Never commit the bundle or keystore.

The Android workflow compiles a test APK if the secret is absent, but labels it ephemeral. With the secret configured it re-signs the APK using the supplied key, verifies the signature, and uploads a permanent-signed artifact. Use only that artifact for installation and future updates. Do not rotate or regenerate the key for each release.

The legacy debug APK cannot be upgraded with a different key. Back up all downloaded files before uninstalling it. The new converter can import a folder via the Android system document picker. Source files are retained; importing requires sufficient free space for an additional copy.

CI version codes use the workflow run number plus one. Re-running the same workflow retains its version code.
