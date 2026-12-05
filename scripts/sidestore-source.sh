#!/bin/sh
# 写出 SideStore / AltStore 的软件源 sidestore.json：一集的 iOS 版，列出
# 最近几个带 .ipa 的版本。release workflow 在发布前运行它，把结果传到这个
# tag 的 release 上，订阅地址
# https://github.com/giuem/ichiwa/releases/latest/download/sidestore.json
# 就总是最新的源。
#
#   scripts/sidestore-source.sh <tag> <这次的 .ipa> > sidestore.json
#
# 这次的版本还是草稿，GitHub API 列不出它，所以它的大小取自本地的 .ipa，
# 说明取自 CHANGELOG.md；更早的版本取自已发布的 release。要 gh 和 jq。
#
# 源格式见 https://faq.altstore.io/developers/make-a-source 。AltStore 2 会
# 核对源里列的权限和 .ipa 里的是否一致：应用加了 entitlement 或 Info.plist
# 里的 NS*UsageDescription，下面的 appPermissions 也要跟着加。
set -eu

cd "$(dirname "$0")/.."

[ $# -eq 2 ] || { echo "用法：$0 <tag> <ipa>" >&2; exit 2; }
tag=$1
ipa=$2
version=${tag#v}
repo=${GITHUB_REPOSITORY:-giuem/ichiwa}
keep=10 # 源里列出的版本数

size=$(wc -c < "$ipa" | tr -d ' ')
notes=$(awk -v v="$version" '
	/^## / { if (found) exit; found = ($0 == "## " v); next }
	found
' CHANGELOG.md | sed '/./,$!d')
now=$(date -u +%Y-%m-%dT%H:%M:%SZ)

gh api --paginate "repos/$repo/releases?per_page=100" | jq -s \
	--arg repo "$repo" --arg tag "$tag" --arg version "$version" \
	--arg size "$size" --arg notes "$notes" --arg now "$now" --argjson keep "$keep" '
	def ipa_url($t; $v): "https://github.com/\($repo)/releases/download/\($t)/ichiwa-\($v).ipa";
	def trim: sub("^\\s+"; "") | sub("\\s+$"; "");

	(
		[{
			version: $version,
			date: $now,
			localizedDescription: (if $notes == "" then "一些小的修复和改进" else $notes end),
			downloadURL: ipa_url($tag; $version),
			size: ($size | tonumber),
			minOSVersion: "17.0"
		}]
		+ [
			add[]
			| select(.draft | not) | select(.prerelease | not) | select(.tag_name != $tag)
			| (.tag_name | ltrimstr("v")) as $v
			| (.assets[] | select(.name == "ichiwa-\($v).ipa")) as $a
			| {
				version: $v,
				date: .published_at,
				localizedDescription: ((.body // "") | trim),
				downloadURL: ipa_url(.tag_name; $v),
				size: $a.size,
				minOSVersion: "17.0"
			}
		  ]
		| sort_by(.date) | reverse | .[:$keep]
	) as $versions
	| {
		name: "一集",
		identifier: "com.giuem.ichiwa.source",
		subtitle: "原生、无广告的短剧客户端",
		description: "一集的 iOS 版。每次发布后自动更新。",
		iconURL: "https://raw.githubusercontent.com/\($repo)/main/scripts/ios-icon.png",
		website: "https://github.com/\($repo)",
		apps: [{
			name: "一集",
			bundleIdentifier: "com.giuem.ichiwa",
			developerName: "giuem",
			subtitle: "原生、无广告的短剧客户端",
			localizedDescription: "在 iPhone 和 iPad 上看短剧，没有广告，也没有弹窗。一集不自带片源：剧来自片源插件，在应用里从插件列表一键安装。",
			iconURL: "https://raw.githubusercontent.com/\($repo)/main/scripts/ios-icon.png",
			tintColor: "#F2475E",
			category: "entertainment",
			versions: $versions,
			appPermissions: { entitlements: [], privacy: {} },
			# 旧版 SideStore 只认这几个字段。
			version: $versions[0].version,
			versionDate: $versions[0].date,
			versionDescription: $versions[0].localizedDescription,
			downloadURL: $versions[0].downloadURL,
			size: $versions[0].size
		}],
		news: []
	}'
