#!/bin/sh
# Takes the XPC services out of the Sparkle in the app. Only apps in a sandbox
# need them. Xcode runs this last, before it signs the app.
set -eu

framework=$TARGET_BUILD_DIR/$FRAMEWORKS_FOLDER_PATH/Sparkle.framework
rm -rf "$framework/XPCServices" "$framework"/Versions/*/XPCServices
# They were a part of what is signed.
codesign --force --sign "${EXPANDED_CODE_SIGN_IDENTITY:--}" --preserve-metadata=identifier,entitlements,flags "$framework"
