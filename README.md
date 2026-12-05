<p align="center"><img src="resources/icon.png" width="128" height="128" alt=""></p>
<h1 align="center">一集 Ichiwa</h1>
<p align="center"><b>原生、无广告的短剧客户端</b></p>
<p align="center"><a href="https://github.com/giuem/ichiwa/releases/latest">下载</a> · <a href="#安装">安装</a> · <a href="#使用">使用</a> · <a href="#常见问题">常见问题</a> · <a href="CHANGELOG.md">更新日志</a></p>
<p align="center">
  <a href="https://github.com/giuem/ichiwa/releases/latest"><img src="https://img.shields.io/github/v/release/giuem/ichiwa?label=%E4%B8%8B%E8%BD%BD" alt="最新版本"></a>
  <a href="https://github.com/giuem/ichiwa/actions/workflows/test.yml"><img src="https://github.com/giuem/ichiwa/actions/workflows/test.yml/badge.svg" alt="Test"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/giuem/ichiwa" alt="AGPL-3.0"></a>
</p>

在电脑、iPhone 和 iPad 上看短剧，**没有广告，也没有弹窗**，打开就是剧，再看一集。

它是一个**原生应用**：界面用 [MyGo](https://github.com/egoist/mygo) 的 Native UI 写成，纯 Go、GPU 绘制，不套网页，没有 Electron 和 WebView。安装包只有 6–7 MB，视频交给系统的播放器解码，画面从解码到显示一直留在 GPU 上。

一集**不自带片源**：剧来自片源插件，插件由各自的作者写，放在 GitHub 上，在应用里从[插件列表](https://ichiwa.giuem.com/plugins.html)一键安装。比如 [红果短剧](https://github.com/giuem/ichiwa-hongguo) 就是一个片源插件。装之前一集会列出插件要访问的网站，你同意了才装；插件在沙箱里运行，看不到你的观看记录和电脑上的文件。

macOS 和 iOS 版已经可以用（iOS 版要自己签名安装），Windows 和 Linux 版正在开发，进度见 [#15](https://github.com/giuem/ichiwa/issues/15)。

## 功能

- **片源插件**：从插件列表或 GitHub 仓库安装片源，装之前列出它要访问的网站；每天自动更新，要访问更多网站时先问你；可以随时关掉或卸载，观看记录保留
- **切换片源**：在侧边栏顶部切换片源，切回来时还在刚才那一页；每个片源的频道、排行、筛选、搜索都用同一套页面
- **发现**：片源提供的频道、排行榜、筛选、搜索与热搜榜、演员主页，具体有哪些看片源
- **播放**：倍速、音量、全屏、自动连播、断点续播、下一集预加载；双击画面切换全屏，按住 → 临时 2 倍速
- **选集**：长剧按 50 集分段，标出看完的集和每集看到哪里，点哪集就从那集上次的位置接着看；下方有相关推荐
- **多季**：在播放页切换季，本季播完自动接下一季，未上线的季显示上线时间
- **继续观看和追剧**：可按在看、看完筛选，卡片上显示观看进度和来自哪个片源
- **弹幕**：表情代码显示成 emoji，按 D 开关
- **小窗**：窗口置顶（T）、竖屏小窗（V）、定时停止，右键画面可以找到
- **秒开**：片源的首页缓存在本地，启动立即显示，新内容在后台刷新
- **系统集成**：菜单栏、媒体键、系统的“正在播放”，播放时不熄屏；跟随系统的浅色/深色外观
- **无障碍**：卡片和按钮都能用键盘和读屏软件操作，支持“增强对比度”
- **本地记录**：观看进度、追剧和设置只存在本机，不需要账号
- **自动更新**：有新版本时在应用里提示，更新包经过签名校验
- **写插件**：用 JavaScript 写片源插件，开发者模式从文件夹加载，改了自动重新加载；见[插件开发指南](docs/plugin-development.md)

## 安装

### macOS

需要 macOS 13 或更高版本，支持 Apple 芯片和 Intel。

在终端运行这一行，它会下载适合这台 Mac 的最新版本，校验签名后装进“应用程序”：

```sh
curl -fsSL https://github.com/giuem/ichiwa/releases/latest/download/install.sh | sh
```

也可以从 [Releases](https://github.com/giuem/ichiwa/releases/latest) 下载 `.dmg`（`arm64` 是 Apple 芯片，`amd64` 是 Intel），打开后把“一集”拖进“应用程序”。应用目前没有 Developer ID 签名，用 `.dmg` 安装的话，第一次打开前要执行：

```sh
xattr -dr com.apple.quarantine /Applications/Ichiwa.app
```

第一次打开时还没有片源：在引导页的插件列表里装一个，比如红果短剧。

### iOS

需要 iOS 17 或更高版本，支持 iPhone 和 iPad。

一集不上 App Store，要用自签工具装：

1. 从 [Releases](https://github.com/giuem/ichiwa/releases/latest) 下载 `ichiwa-<版本>.ipa`。
2. 用 [Sideloadly](https://sideloadly.io)、[AltStore](https://altstore.io)、[SideStore](https://sidestore.io) 或轻松签（ESign）签名安装；装了 [TrollStore](https://github.com/opa334/TrollStore) 的设备直接用它装，不用签名，也不会过期。
3. 第一次打开前，在“设置 › 通用 › VPN 与设备管理”里信任签名的开发者；iOS 提示要“开发者模式”的话，在“设置 › 隐私与安全性”里打开它。

用免费 Apple ID 签的应用 7 天后打不开，要重新签一次；AltStore 和 SideStore 能自动续签。付费的开发者账号签一次能用一年。

用 SideStore 或 AltStore 的话，可以添加一集的软件源，以后在里面直接更新：

```
https://github.com/giuem/ichiwa/releases/latest/download/sidestore.json
```

用别的工具装的，iOS 版不会自动更新：下载新的 `.ipa`，用同一个工具再装一次，观看记录不会丢。

### Windows 和 Linux

还没有正式版本，进度见 [#15](https://github.com/giuem/ichiwa/issues/15)。

每个版本都附有 `SHA256SUMS`，可以用 `shasum -a 256 -c SHA256SUMS --ignore-missing` 校验下载的文件。电脑版装好以后会自己检查更新，不用再手动下载。

## 使用

### 快捷键

Windows 和 Linux 上用 Ctrl 代替 ⌘。

| 按键 | 作用 |
| --- | --- |
| ⌘F | 搜索 |
| 空格 | 播放 / 暂停 |
| ← / → | 快退 / 快进 5 秒；按住 → 临时 2 倍速 |
| ⌘← / ⌘→ | 快退 / 快进 10 秒 |
| ↑ / ↓、⌘↑ / ⌘↓ | 上一集 / 下一集 |
| [ / ] | 降低 / 提高播放速度 |
| - / = | 调低 / 调高音量 |
| M | 静音 |
| F、双击画面 | 全屏 |
| E | 打开 / 收起选集 |
| D | 打开 / 关闭弹幕 |
| A | 打开 / 关闭自动连播 |
| T | 窗口置顶（置顶时收起选集面板并缩小窗口） |
| V | 竖屏小窗 |
| ⌘D | 追剧 / 取消追剧 |
| Esc、⌘[ | 收起选集、退出全屏、返回 |

关闭窗口不会退出应用：播放停止并保存进度，点 Dock 图标重新打开窗口，⌘Q 退出。

### 数据存在哪里

| 内容 | 位置 |
| --- | --- |
| 观看进度、追剧、设置（`library.db`）、窗口位置 | `~/Library/Application Support/Ichiwa/` |
| 装好的片源插件和它们保存的数据 | `~/Library/Application Support/Ichiwa/plugins/` |
| 封面和剧集缓存（剧集最多 2 GB，旧的先清） | `~/Library/Caches/Ichiwa/` |

2026.1129.1 和更早的版本在中文系统上用的是 `一集` 目录。新版本第一次打开时把 `Application Support/一集` 里的数据搬到 `Ichiwa`；两边都有数据时不覆盖，只提醒你，要用 `一集` 里那份的话，退出一集后自己替换。

Windows 上是 `%AppData%\Ichiwa\` 和 `%LocalAppData%\Ichiwa\`，Linux 上是 `~/.config/Ichiwa/` 和 `~/.cache/Ichiwa/`。

以前的版本自带红果短剧，留下的 `anonymous.json` 和 `sdk.log` 现在用不到了，可以删掉。升级时一集把旧的记录另存了一份 `library.db.schema2-backup`：要退回 2026.1127.1 或更早的版本，先用 ⌘Q 退出一集，把 `library.db` 和旁边的 `library.db-wal`、`library.db-shm`（不一定有）一起挪走，再把备份改名为 `library.db`，然后打开旧版本；旧版本在中文系统上读的是 `~/Library/Application Support/一集/`，要先把文件放到那里；升级之后的新记录不在备份里。确认不再退回的话，可以删掉它。

卸载时删掉 `/Applications/Ichiwa.app` 和上面两个目录。

## 常见问题

<details>
<summary><b>macOS 打开时提示“无法验证开发者”或“已损坏”？</b></summary>

应用还没有用 Developer ID 签名和公证。用上面的 `install.sh` 安装不会遇到这个问题；用 `.dmg` 安装的话，执行一次 `xattr -dr com.apple.quarantine /Applications/Ichiwa.app` 再打开。

</details>

<details>
<summary><b>从旧版本升级后，首页空了？</b></summary>

以前的版本自带红果短剧，现在红果短剧是一个片源插件。升级后第一次打开，一集会请你安装红果短剧插件，确认它要访问的网站后装上即可；观看记录、追剧和每集看到哪里都还在，装好就能接着看。当时没装的话，引导页和“管理片源”里都可以再装。

</details>

<details>
<summary><b>片源插件安全吗？</b></summary>

插件由各自的作者写和维护，一集不审核插件的代码，只限制它：插件在沙箱里运行，只能访问装的时候列出来的网站，看不到你的观看记录、电脑上的文件和其他插件的数据；但它能把你搜的词和在看的剧发给这些网站，也可能返回误导性的内容。只装信得过的插件；发现恶意插件请到 [Issues](https://github.com/giuem/ichiwa/issues) 告诉我们，它会被移出插件列表，装了的人会收到提示。

</details>

<details>
<summary><b>需要登录账号吗？</b></summary>

一集不需要账号，也不支持登录。片源插件怎么拿到内容由插件决定，比如红果短剧插件用匿名设备，需要登录才能看的集看不了；自动连播遇到这种集会跳过，连续 3 集都不行才停下。账号登录和云端同步的计划见 [#17](https://github.com/giuem/ichiwa/issues/17)。

</details>

<details>
<summary><b>播放失败或者加载不出来？</b></summary>

多半是片源那边改了接口或者限制了访问。先在“管理片源”里点“检查更新”，把插件更新到最新版本；还不行的话，打开那个片源旁边的“日志”，把日志附上，到插件自己的仓库反馈（“管理片源”里写着它来自哪个仓库）。一集本身的问题到 [Issues](https://github.com/giuem/ichiwa/issues) 反馈。

</details>

<details>
<summary><b>我的观看记录会上传吗？</b></summary>

不会。观看进度、追剧和设置只存在本机（见[数据存在哪里](#数据存在哪里)）。除了片源插件访问它装的时候列出来的网站、下载剧的封面和视频，一集只和官网（读插件列表）以及 GitHub（检查更新、下载插件）通信；没有统计和崩溃上报。

</details>

## 参与开发

欢迎 issue 和 PR，开发环境和约定见 [CONTRIBUTING.md](CONTRIBUTING.md)。想给一集写片源插件，看[插件开发指南](docs/plugin-development.md)：放进公开的 GitHub 仓库，加上 topic `ichiwa-plugin` 并发布 Release，通过检查后会在插件列表每天更新时出现在[插件列表](https://ichiwa.giuem.com/plugins.html)里。

## 许可

Copyright © 2026 giuem

本项目以 [GNU Affero General Public License v3.0](LICENSE)（AGPL-3.0）发布。你可以使用、修改和分发它，但分发修改后的版本时，必须以同样的许可证公开完整源码。

## 免责声明

一集是一个播放器，不自带片源，也不提供、存储或传播任何内容；剧来自用户自己安装的片源插件。插件由各自的作者开发和维护，一集不审核插件的代码；使用插件时请同时遵守插件的许可和免责声明。本项目仅供学习和研究，禁止用于商业用途，与各视频平台及其运营方无关；所有内容的版权归原平台和版权方所有。
