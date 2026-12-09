#!/usr/bin/env bash
# Bundles GLib's GnuTLS GIO module (libgiognutls.so) into the Wails AppDir and
# repacks the AppImage.
#
# Why: `wails3 generate appimage` bundles libgio-2.0.so.0, libsoup-3.0.so.0 and
# libgnutls.so.30, but does not bundle glib-networking's libgiognutls.so or set
# GIO_MODULE_DIR in AppRun. Because libgio hardcodes the build distro's module
# path (e.g. /usr/lib/x86_64-linux-gnu/gio/modules on Ubuntu), WebKitGTK loses
# HTTPS/TLS support on distros with different libdir layouts (Fedora, Arch, etc.).
set -euo pipefail

if [ "$#" -lt 3 ]; then
  echo "Usage: $0 <build-dir> <output-dir> <app-name>" >&2
  exit 1
fi

BUILD_DIR="$(realpath "$1")"
OUTPUT_DIR="$(realpath "$2")"
APP_NAME="$3"

case "$(uname -m)" in
  x86_64|amd64) ARCH="x86_64" ;;
  aarch64|arm64) ARCH="aarch64" ;;
  *)
    echo "Unsupported architecture: $(uname -m)" >&2
    exit 1
    ;;
esac

APP_DIR="${BUILD_DIR}/${APP_NAME}-${ARCH}.AppDir"
LINUXDEPLOY="${BUILD_DIR}/linuxdeploy-${ARCH}.AppImage"
APPIMAGE_NAME="${APP_NAME}-${ARCH}.AppImage"

if [ ! -d "$APP_DIR" ]; then
  echo "AppDir not found: $APP_DIR" >&2
  exit 1
fi
if [ ! -x "$LINUXDEPLOY" ]; then
  echo "linuxdeploy not found: $LINUXDEPLOY" >&2
  exit 1
fi

# 1. Locate libgiognutls.so on the build host.
GIO_SRC_DIR=""
if command -v pkg-config >/dev/null 2>&1; then
  GIO_SRC_DIR="$(pkg-config --variable=giomoduledir gio-2.0 2>/dev/null || true)"
fi

TLS_MODULE=""
for candidate in \
  "${GIO_SRC_DIR}/libgiognutls.so" \
  "/usr/lib/${ARCH}-linux-gnu/gio/modules/libgiognutls.so" \
  "/usr/lib64/gio/modules/libgiognutls.so" \
  "/usr/lib/gio/modules/libgiognutls.so"; do
  if [ -n "$candidate" ] && [ -f "$candidate" ]; then
    TLS_MODULE="$candidate"
    break
  fi
done

if [ -z "$TLS_MODULE" ]; then
  echo "ERROR: libgiognutls.so (glib-networking) not found on build host." >&2
  exit 1
fi

# 2. Bundle libgiognutls.so into AppDir/usr/lib/gio/modules/.
TARGET_MOD_DIR="${APP_DIR}/usr/lib/gio/modules"
mkdir -p "$TARGET_MOD_DIR"
cp -L "$TLS_MODULE" "${TARGET_MOD_DIR}/libgiognutls.so"
chmod 0755 "${TARGET_MOD_DIR}/libgiognutls.so"

if command -v patchelf >/dev/null 2>&1; then
  patchelf --set-rpath '$ORIGIN/..' "${TARGET_MOD_DIR}/libgiognutls.so"
fi

# 3. Generate giomodule.cache using the host tool against the bundled libs.
GIO_QUERY=""
for q in \
  "$(command -v gio-querymodules 2>/dev/null || true)" \
  "$(command -v gio-querymodules-64 2>/dev/null || true)" \
  "/usr/lib/${ARCH}-linux-gnu/glib-2.0/gio-querymodules" \
  "/usr/libexec/gio-querymodules"; do
  if [ -n "$q" ] && [ -x "$q" ]; then
    GIO_QUERY="$q"
    break
  fi
done

if [ -n "$GIO_QUERY" ]; then
  LD_LIBRARY_PATH="${APP_DIR}/usr/lib:${LD_LIBRARY_PATH:-}" "$GIO_QUERY" "$TARGET_MOD_DIR"
  if ! grep -q "gio-tls-backend" "${TARGET_MOD_DIR}/giomodule.cache"; then
    echo "ERROR: giomodule.cache does not register gio-tls-backend." >&2
    exit 1
  fi
fi

# 3b. Bundle minimal GStreamer 1.0 audio plugins (autoaudiosink, fakesink,
# pulsesink, audioconvert, audioresample, volume, app) so WebKitGTK Web Audio
# never hits NULL autoaudiosink / GLib-GObject-CRITICAL spam on distros whose
# GStreamer plugin path differs from Ubuntu (e.g. Fedora /usr/lib64/gstreamer-1.0).
GST_SRC_DIR=""
if command -v pkg-config >/dev/null 2>&1; then
  GST_SRC_DIR="$(pkg-config --variable=pluginsdir gstreamer-1.0 2>/dev/null || true)"
fi
for candidate in \
  "$GST_SRC_DIR" \
  "/usr/lib/${ARCH}-linux-gnu/gstreamer-1.0" \
  "/usr/lib64/gstreamer-1.0" \
  "/usr/lib/gstreamer-1.0"; do
  if [ -n "$candidate" ] && [ -f "${candidate}/libgstautodetect.so" ]; then
    GST_SRC_DIR="$candidate"
    break
  fi
done

if [ -n "$GST_SRC_DIR" ] && [ -f "${GST_SRC_DIR}/libgstautodetect.so" ]; then
  TARGET_GST_DIR="${APP_DIR}/usr/lib/gstreamer-1.0"
  mkdir -p "$TARGET_GST_DIR"
  for plugin in \
    libgstautodetect.so \
    libgstcoreelements.so \
    libgstaudioconvert.so \
    libgstaudioresample.so \
    libgstvolume.so \
    libgstapp.so \
    libgstpulseaudio.so; do
    if [ -f "${GST_SRC_DIR}/${plugin}" ]; then
      cp -L "${GST_SRC_DIR}/${plugin}" "${TARGET_GST_DIR}/${plugin}"
      chmod 0755 "${TARGET_GST_DIR}/${plugin}"
      if command -v patchelf >/dev/null 2>&1; then
        patchelf --set-rpath '$ORIGIN/..' "${TARGET_GST_DIR}/${plugin}"
      fi
    fi
  done
  echo "Bundled GStreamer audio plugins from ${GST_SRC_DIR}"
else
  echo "WARNING: libgstautodetect.so not found on build host; AppImage audio may be muted." >&2
fi

# 4. Patch AppRun to point GLib/GIO at the bundled modules directory and
# disable WebKitGTK's DMA-BUF renderer by default inside the AppImage (prevents
# GPU compositor freezes when Ubuntu-bundled WebKitGTK runs on newer Wayland/Mesa
# distros such as Fedora/Arch, while still allowing user override via env).
APPRUN="${APP_DIR}/AppRun"
if [ ! -f "$APPRUN" ]; then
  echo "AppRun not found: $APPRUN" >&2
  exit 1
fi

if ! grep -q 'GIO_MODULE_DIR=' "$APPRUN"; then
  tmp="$(mktemp)"
  awk '
    { print }
    /^export GSETTINGS_SCHEMA_DIR=/ {
      print "export GIO_MODULE_DIR=\"$usr/lib/gio/modules\""
    }
  ' "$APPRUN" > "$tmp"
  if ! grep -q 'GIO_MODULE_DIR=' "$tmp"; then
    rm -f "$tmp"
    echo "ERROR: failed to patch GIO_MODULE_DIR into AppRun." >&2
    exit 1
  fi
  mv "$tmp" "$APPRUN"
  chmod 0755 "$APPRUN"
fi

if ! grep -q 'WEBKIT_DISABLE_DMABUF_RENDERER=' "$APPRUN"; then
  tmp="$(mktemp)"
  awk '
    { print }
    /^export GIO_MODULE_DIR=/ {
      print "export WEBKIT_DISABLE_DMABUF_RENDERER=\"${WEBKIT_DISABLE_DMABUF_RENDERER:-1}\""
    }
  ' "$APPRUN" > "$tmp"
  if ! grep -q 'WEBKIT_DISABLE_DMABUF_RENDERER=' "$tmp"; then
    rm -f "$tmp"
    echo "ERROR: failed to patch WEBKIT_DISABLE_DMABUF_RENDERER into AppRun." >&2
    exit 1
  fi
  mv "$tmp" "$APPRUN"
  chmod 0755 "$APPRUN"
fi

if [ -d "${APP_DIR}/usr/lib/gstreamer-1.0" ] && ! grep -q 'GST_PLUGIN_SYSTEM_PATH_1_0=' "$APPRUN"; then
  tmp="$(mktemp)"
  awk '
    { print }
    /^export GIO_MODULE_DIR=/ {
      print "export GST_PLUGIN_SYSTEM_PATH_1_0=\"$usr/lib/gstreamer-1.0\""
      print "export GST_PLUGIN_PATH_1_0=\"$usr/lib/gstreamer-1.0\""
      print "export GST_REGISTRY_FORK=\"no\""
    }
  ' "$APPRUN" > "$tmp"
  if ! grep -q 'GST_PLUGIN_SYSTEM_PATH_1_0=' "$tmp"; then
    rm -f "$tmp"
    echo "ERROR: failed to patch GST_PLUGIN_SYSTEM_PATH_1_0 into AppRun." >&2
    exit 1
  fi
  mv "$tmp" "$APPRUN"
  chmod 0755 "$APPRUN"
fi

# 5. Repack the AppImage cleanly.
(
  cd "$BUILD_DIR"
  NO_STRIP=1 LDAI_OUTPUT="$APPIMAGE_NAME" OUTPUT="$APPIMAGE_NAME" "$LINUXDEPLOY" --appimage-extract-and-run --appdir "$APP_DIR" --output appimage
)
mv -f "${BUILD_DIR}/${APPIMAGE_NAME}" "${OUTPUT_DIR}/${APPIMAGE_NAME}"
echo "Bundled GIO TLS module (${TLS_MODULE}) and repacked ${OUTPUT_DIR}/${APPIMAGE_NAME}"
