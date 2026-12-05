#!/bin/sh
# ios-tour.sh walks the app's pages on an iOS simulator and saves a
# screenshot of each, as ICHIWA_TOUR does on a Mac (see CONTRIBUTING.md).
#
#   scripts/ios-tour.sh [-device "iPhone 18 Pro"] [-dark] [-part sources] [-skip-build] <out-dir>
#
# ICHIWA_PLUGIN_DIR loads a plugin in developer mode, as with mygo dev. The
# app in the simulator reads the Mac's files, but macOS holds it on a
# prompt for folders it protects, as ~/Documents: the plugin is copied to
# a temporary folder first, and the out-dir must be outside them too. The
# simulator's app has data of its own, apart from the installed app's.
set -eu

device="iPhone 18 Pro"
theme=""
part=""
build=1
while [ $# -gt 0 ]; do
	case "$1" in
	-device) device=$2; shift 2 ;;
	-dark) theme=dark; shift ;;
	-part) part=$2; shift 2 ;;
	-skip-build) build=0; shift ;;
	-*) echo "unknown flag $1" >&2; exit 2 ;;
	*) break ;;
	esac
done
[ $# -eq 1 ] || { sed -n 2,11p "$0" >&2; exit 2; }
out=$1

case "$(xcode-select -p 2>/dev/null)" in
*CommandLineTools*|"") [ -d /Applications/Xcode.app ] && export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer ;;
esac

root=$(cd "$(dirname "$0")/.." && pwd)
app="$root/build/ios-simulator/Ichiwa.app"
if [ "$build" = 1 ]; then
	(cd "$root" && go tool mygo build -platform ios/simulator >/dev/null)
fi

xcrun simctl boot "$device" 2>/dev/null || true
xcrun simctl bootstatus "$device" -b >/dev/null
xcrun simctl install "$device" "$app"

mkdir -p "$out"
out=$(cd "$out" && pwd)
rm -f "$out"/*.png

plugin=""
if [ -n "${ICHIWA_PLUGIN_DIR:-}" ]; then
	plugin=$(mktemp -d)
	rsync -a --exclude .git --exclude node_modules --exclude test "$ICHIWA_PLUGIN_DIR"/ "$plugin"/
fi

# The app quits at the end of the tour, which ends the launch.
SIMCTL_CHILD_ICHIWA_TOUR="$out" \
SIMCTL_CHILD_ICHIWA_TOUR_THEME="$theme" \
SIMCTL_CHILD_ICHIWA_TOUR_PART="$part" \
SIMCTL_CHILD_ICHIWA_PLUGIN_DIR="$plugin" \
	xcrun simctl launch --terminate-running-process --console "$device" com.giuem.ichiwa 2>&1 |
	grep -v "unrecognised property key" || true
[ -n "$plugin" ] && rm -rf "$plugin"
ls "$out"
