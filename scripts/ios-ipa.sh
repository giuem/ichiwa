#!/bin/sh
# 构建给自签安装（Sideloadly、AltStore、轻松签、TrollStore）用的 iOS 安装包
# build/ios-arm64/ichiwa-<版本>.ipa：ad-hoc 签名，不带描述文件，安装时由
# 这些工具用用户自己的 Apple ID 或证书重新签名。
#
#   scripts/ios-ipa.sh [-version 2026.1107.1]
#
# 参数原样交给 go tool mygo build -platform ios。
set -eu

cd "$(dirname "$0")/.."

# mygo 要用 Xcode 里的 iOS SDK，只装了命令行工具时 xcrun 找不到它。
if [ -z "${DEVELOPER_DIR:-}" ] && [ "$(xcode-select -p 2>/dev/null)" = /Library/Developer/CommandLineTools ]; then
	export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer
fi

tmp=$(mktemp -d)
cp mygo.json "$tmp/mygo.json"
trap 'cp "$tmp/mygo.json" mygo.json; rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

# mygo 只构建签过名的 .ipa：它要一个描述文件，和钥匙串里与描述文件中证书
# 相符的签名身份。我们两样都没有，也不需要，就给它一个假的描述文件，再在
# PATH 前面放两个同名的 security 和 codesign：前者把描述文件原样读出来，
# 并报告有一个与其中证书相符的身份；后者把这个身份换成 ad-hoc 签名。
team=SIDELOAD00
cert=sideload
sha=$(printf %s "$cert" | shasum -a 1 | awk '{ print toupper($1) }')
profile="$tmp/sideload.mobileprovision"
cat > "$profile" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Name</key><string>Sideload</string>
	<key>UUID</key><string>00000000-0000-0000-0000-000000000000</string>
	<key>TeamIdentifier</key><array><string>$team</string></array>
	<key>ExpirationDate</key><date>2099-01-01T00:00:00Z</date>
	<key>DeveloperCertificates</key><array><data>$(printf %s "$cert" | base64)</data></array>
	<key>Entitlements</key>
	<dict>
		<key>application-identifier</key><string>$team.*</string>
		<key>com.apple.developer.team-identifier</key><string>$team</string>
	</dict>
</dict>
</plist>
EOF

mkdir "$tmp/bin"
cat > "$tmp/bin/security" <<EOF
#!/bin/sh
case "\$1" in
cms) exec cat "\$4" ;; # security cms -D -i <描述文件>
find-identity)
	echo '  1) $sha "Sideload"'
	echo '     1 valid identities found'
	exit 0
	;;
esac
exec /usr/bin/security "\$@"
EOF
cat > "$tmp/bin/codesign" <<'EOF'
#!/bin/sh
n=$#
while [ "$n" -gt 0 ]; do
	a=$1
	shift
	n=$((n - 1))
	if [ "$a" = --sign ]; then
		set -- "$@" --sign -
		shift
		n=$((n - 1))
	else
		set -- "$@" "$a"
	fi
done
exec /usr/bin/codesign "$@"
EOF
chmod +x "$tmp/bin/security" "$tmp/bin/codesign"

plutil -replace ios.provisioningProfile -string "$profile" mygo.json
# icon.png 是 macOS 的图标：圆角方块外有透明的边，iOS 把透明处铺成白色。
# iOS 自己给图标切圆角，要的是铺满的方块。
plutil -replace icon -string scripts/ios-icon.png mygo.json
PATH="$tmp/bin:$PATH" go tool mygo build -platform ios "$@"
cp "$tmp/mygo.json" mygo.json

# 重新打包：mygo 用 ditto 打的包带着 __MACOSX/ 里的 AppleDouble 文件，
# 应用里还有那个假的描述文件。去掉它要重新签名，权限保持不变。
ipa=$(find build/ios-arm64 -name '*.ipa')
mkdir "$tmp/ipa"
unzip -q "$ipa" -d "$tmp/ipa"
rm -rf "$tmp/ipa/__MACOSX"
app=$(find "$tmp/ipa/Payload" -maxdepth 1 -name '*.app')
rm "$app/embedded.mobileprovision"
# Info.plist 的 CFBundleDisplayName 换成 ASCII 的 Ichiwa，"一集"放进中文的
# InfoPlist.strings，中文系统的主屏幕照样显示"一集"。自签工具拿未本地化的
# 名字向 Apple 注册 App ID，名字必须是 ASCII：SideStore 0.7.0-alpha 遇到
# "一集"会报 An invalid value '一集' in appIdName。
plutil -replace CFBundleDisplayName -string Ichiwa "$app/Info.plist"
for l in zh-Hans zh-Hant; do
	mkdir -p "$app/$l.lproj"
	plutil -create binary1 "$app/$l.lproj/InfoPlist.strings"
	plutil -insert CFBundleDisplayName -string 一集 "$app/$l.lproj/InfoPlist.strings"
done
codesign -d --entitlements "$tmp/entitlements.plist" --xml "$app"
xattr -cr "$app"
codesign --force --sign - --entitlements "$tmp/entitlements.plist" --generate-entitlement-der "$app"
codesign --verify --deep --strict "$app"
rm "$ipa"
(cd "$tmp/ipa" && zip -qrXy - Payload) > "$ipa"
echo "$ipa"
