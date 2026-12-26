#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 3 ]; then
  echo "Usage: $0 <tested_binary> <arch> <output_dir>" >&2
  exit 2
fi

TESTED_BINARY="$1"
ARCH="$2"
OUTPUT_DIR="$3"

case "$ARCH" in
  arm64|amd64) ;;
  *) echo "Unsupported macOS arch: $ARCH" >&2; exit 2 ;;
esac

if [ ! -f "$TESTED_BINARY" ]; then
  echo "Tested binary not found: $TESTED_BINARY" >&2
  exit 1
fi

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
mkdir -p "$OUTPUT_DIR"
OUTPUT_DIR="$(cd "$OUTPUT_DIR" && pwd)"
TESTED_BINARY="$(cd "$(dirname "$TESTED_BINARY")" && pwd)/$(basename "$TESTED_BINARY")"

STAGE_PARENT="${RUNNER_TEMP:-$PROJECT_ROOT/.buildtmp}"
mkdir -p "$STAGE_PARENT"
STAGE="$(mktemp -d "$STAGE_PARENT/dragfm-dmg.XXXXXX")"
KEY_PATH=""
cleanup() {
  [ -n "$KEY_PATH" ] && rm -f "$KEY_PATH"
  rm -rf "$STAGE"
}
trap cleanup EXIT

BINARY_SHA256="$(shasum -a 256 "$TESTED_BINARY" | awk '{print $1}')"
IDENTITY="${DRAGFM_CODESIGN_IDENTITY:--}"
KEYCHAIN="${DRAGFM_CODESIGN_KEYCHAIN:-}"

DMG_STAGE="$STAGE/dmg"
APP_PATH="$DMG_STAGE/dragfm.app"
mkdir -p "$APP_PATH/Contents/MacOS" "$APP_PATH/Contents/Resources"
cp "$PROJECT_ROOT/build/macos/Info.plist" "$APP_PATH/Contents/Info.plist"
cp "$TESTED_BINARY" "$APP_PATH/Contents/MacOS/dragfm-gui"
chmod 755 "$APP_PATH/Contents/MacOS/dragfm-gui"
ln -s /Applications "$DMG_STAGE/Applications"
cp "$PROJECT_ROOT/LICENSE" "$DMG_STAGE/LICENSE"
cp "$PROJECT_ROOT/THIRD_PARTY_NOTICES.md" "$DMG_STAGE/THIRD_PARTY_NOTICES.md"

codesign_retry() {
  local attempt
  for attempt in 1 2 3; do
    if codesign "$@"; then
      return 0
    fi
    echo "codesign attempt $attempt failed; retrying..." >&2
    [ "$attempt" -lt 3 ] && sleep $((attempt * 5))
  done
  return 1
}

SIGN_ARGS=(--force --sign "$IDENTITY")
if [ "$IDENTITY" != "-" ]; then
  SIGN_ARGS+=(--timestamp --options runtime)
  if [ -n "$KEYCHAIN" ]; then
    SIGN_ARGS+=(--keychain "$KEYCHAIN")
  fi
fi

codesign_retry "${SIGN_ARGS[@]}" "$APP_PATH"
codesign --verify --deep --strict --verbose=2 "$APP_PATH"

notary_submit() {
  local artifact="$1"
  local out_json="$STAGE/notary-out.json"
  local err_log="$STAGE/notary-err.log"
  local submit_rc=1
  local attempt
  for attempt in 1 2 3; do
    : > "$out_json"
    : > "$err_log"
    set +e
    xcrun notarytool submit "$artifact" \
      --key "$KEY_PATH" \
      --key-id "$APPLE_API_KEY" \
      --issuer "$APPLE_API_ISSUER" \
      --wait --timeout 15m --output-format json > "$out_json" 2> "$err_log"
    submit_rc=$?
    set -e
    cat "$out_json"
    [ -s "$err_log" ] && cat "$err_log" >&2
    if [ "$submit_rc" -eq 0 ]; then
      break
    fi
    if python3 -c "import json,sys; d=json.load(open(sys.argv[1])); sys.exit(0 if d.get('id') else 1)" "$out_json" 2>/dev/null; then
      break
    fi
    if grep -Eiq 'HTTP[[:space:]]*401|status code 401|unauthorized|invalid credentials|authentication' "$err_log"; then
      break
    fi
    echo "Notary submission attempt $attempt failed (rc=$submit_rc)" >&2
    [ "$attempt" -lt 3 ] && sleep $((attempt * 15))
  done

  local status_line status submission_id
  status_line="$(python3 - "$out_json" <<'PY' || true
import json, sys
try:
    d = json.load(open(sys.argv[1], encoding="utf-8"))
    print(f"{d.get('status', '')}\t{d.get('id', '')}")
except Exception:
    pass
PY
  )"
  IFS=$'\t' read -r status submission_id <<< "$status_line"
  if [ "$status" != "Accepted" ]; then
    echo "Apple notarization failed for $(basename "$artifact") with status: ${status:-unknown} (rc=$submit_rc)" >&2
    if [ -n "$submission_id" ]; then
      xcrun notarytool log "$submission_id" \
        --key "$KEY_PATH" \
        --key-id "$APPLE_API_KEY" \
        --issuer "$APPLE_API_ISSUER" || true
    fi
    return 1
  fi
}

staple_retry() {
  local target="$1"
  local delay
  for delay in 0 10 20 30 30; do
    [ "$delay" -gt 0 ] && sleep "$delay"
    if xcrun stapler staple "$target"; then
      return 0
    fi
  done
  echo "Failed to staple $target after retries" >&2
  return 1
}

SIGNING_MODE="ad-hoc"
TEAM_ID=""
NOTARIZE_ENABLED="false"

if [ "$IDENTITY" != "-" ]; then
  TEAM_ID="$(codesign -dv "$APP_PATH" 2>&1 | sed -nE 's/^TeamIdentifier=(.+)$/\1/p' | head -n1)"
  SIGNING_MODE="developer-id-unnotarized"

  API_SET=0
  [ -n "${APPLE_API_KEY:-}" ] && API_SET=$((API_SET + 1))
  [ -n "${APPLE_API_ISSUER:-}" ] && API_SET=$((API_SET + 1))
  [ -n "${APPLE_API_PRIVATE_KEY:-}" ] && API_SET=$((API_SET + 1))
  if [ "$API_SET" -eq 3 ]; then
    NOTARIZE_ENABLED="true"
  elif [ "$API_SET" -ne 0 ]; then
    echo "Partial Apple notarization credentials configured (expected all 3 of APPLE_API_KEY, APPLE_API_ISSUER, APPLE_API_PRIVATE_KEY)" >&2
    exit 1
  fi

  if [ "$NOTARIZE_ENABLED" = "true" ]; then
    KEY_PATH="$STAGE/AuthKey.p8"
    (
      umask 077
      python3 - "$KEY_PATH" <<'PY'
import base64, os, sys
raw = os.environ["APPLE_API_PRIVATE_KEY"].strip()
data = raw.encode("utf-8") if "BEGIN PRIVATE KEY" in raw else base64.b64decode("".join(raw.split()))
if not data.endswith(b"\n"):
    data += b"\n"
with open(sys.argv[1], "wb") as f:
    f.write(data)
os.chmod(sys.argv[1], 0o600)
PY
    )
    unset APPLE_API_PRIVATE_KEY

    # Notarize both dragfm.app and a read-only copy of the standalone tested binary
    # in one submission, then staple dragfm.app before packaging the DMG.
    BUNDLE_STAGE="$STAGE/notary-input"
    mkdir -p "$BUNDLE_STAGE/standalone"
    cp -R "$APP_PATH" "$BUNDLE_STAGE/dragfm.app"
    cp "$TESTED_BINARY" "$BUNDLE_STAGE/standalone/dragfm-gui"
    COMBINED_ZIP="$STAGE/dragfm-gui-app-and-standalone-${ARCH}.zip"
    ditto -c -k "$BUNDLE_STAGE" "$COMBINED_ZIP"
    notary_submit "$COMBINED_ZIP"
    rm -rf "$BUNDLE_STAGE" "$COMBINED_ZIP"

    staple_retry "$APP_PATH"
    xcrun stapler validate "$APP_PATH"
    spctl -a -vvv -t exec "$APP_PATH"
  fi
fi

DMG_NAME="dragfm-gui-darwin-${ARCH}.dmg"
DMG_PATH="$OUTPUT_DIR/$DMG_NAME"
rm -f "$DMG_PATH" "${DMG_PATH}.sha256"

hdiutil create \
  -volname "dragfm" \
  -srcfolder "$DMG_STAGE" \
  -ov \
  -format UDZO \
  "$DMG_PATH"

if [ "$IDENTITY" != "-" ]; then
  DMG_SIGN_ARGS=(--force --timestamp --sign "$IDENTITY")
  if [ -n "$KEYCHAIN" ]; then
    DMG_SIGN_ARGS+=(--keychain "$KEYCHAIN")
  fi
  codesign_retry "${DMG_SIGN_ARGS[@]}" "$DMG_PATH"
  codesign --verify --strict --verbose=2 "$DMG_PATH"

  if [ "$NOTARIZE_ENABLED" = "true" ]; then
    notary_submit "$DMG_PATH"
    staple_retry "$DMG_PATH"
    xcrun stapler validate "$DMG_PATH"
    spctl -a -t open --context context:primary-signature -vv "$DMG_PATH"
    rm -f "$KEY_PATH"
    KEY_PATH=""
    SIGNING_MODE="developer-id-notarized"
  fi
fi

# Confirm the standalone tested binary bytes were never modified.
AFTER_SHA256="$(shasum -a 256 "$TESTED_BINARY" | awk '{print $1}')"
if [ "$AFTER_SHA256" != "$BINARY_SHA256" ]; then
  echo "Standalone binary hash unexpectedly changed during DMG packaging" >&2
  exit 1
fi

(cd "$OUTPUT_DIR" && shasum -a 256 "$DMG_NAME" > "${DMG_NAME}.sha256")
DMG_SHA256="$(awk '{print $1}' "${DMG_PATH}.sha256")"

python3 - "$OUTPUT_DIR/SIGNING_STATUS.json" "$SIGNING_MODE" "$ARCH" "$DMG_NAME" "$DMG_SHA256" "$BINARY_SHA256" "$TEAM_ID" <<'PY'
import json, sys
out, mode, arch, dmg, dmg_sha, bin_sha, team = sys.argv[1:]
payload = {
    "mode": mode,
    "arch": arch,
    "dmg": dmg,
    "dmg_sha256": dmg_sha,
    "binary_sha256": bin_sha,
    "team_id": team or "not-set",
}
with open(out, "w", encoding="utf-8") as f:
    json.dump(payload, f, indent=2)
    f.write("\n")
print(json.dumps(payload, indent=2))
PY
