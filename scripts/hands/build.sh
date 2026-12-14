#!/bin/sh
# Rebuilds the robot hands' resources from mechanical-pianist at a pinned
# commit: the planner bundled for JavaScriptCore (hands.js) and the hand
# model as USDZ. The upstream repository has no license: keep this app
# private and ask before any public release.
set -eu
REPO=https://github.com/csimpkins22/mechanical-pianist
COMMIT=8e397f77b73f32073e00178065ff06584006c70d
ESBUILD=esbuild@0.25.10
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
res=$root/modules/hands/swift/Sources/Hands/Resources
up=$here/upstream
if [ ! -d "$up/.git" ] || [ "$(git -C "$up" rev-parse HEAD)" != "$COMMIT" ]; then
  rm -rf "$up"
  git init -q "$up"
  git -C "$up" fetch -q --depth 1 "$REPO" "$COMMIT"
  git -C "$up" checkout -q FETCH_HEAD
fi
mkdir -p "$res"
cd "$here"
npx --yes "$ESBUILD" entry.ts --bundle --format=iife --platform=neutral --target=es2020 \
  --alias:@tonejs/midi=./stub-midi.ts --define:__PLAN_VERSION__='"desktop"' --main-fields=module,main --minify --legal-comments=none \
  --outfile="$res/hands.js"
tmp=$(mktemp -d)
for side in right left; do
  flag=""
  [ "$side" = left ] && flag=-mirror
  (cd "$root" && go run ./scripts/hands/glb2usda $flag "$up/public/assets/robot_hand.glb" "$tmp/hand_$side.usda")
  usdcat --flatten "$tmp/hand_$side.usda" -o "$tmp/hand_$side.usdc"
  (cd "$tmp" && usdzip "hand_$side.usdz" "hand_$side.usdc" >/dev/null)
  cp "$tmp/hand_$side.usdz" "$res/hand_$side.usdz"
done
rm -rf "$tmp"
echo "built hands.js, hand_right.usdz and hand_left.usdz in $res from $COMMIT"
