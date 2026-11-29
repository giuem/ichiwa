# 参与开发

欢迎 issue 和 PR。报告问题时写清楚系统版本、应用版本（侧栏左下角）和复现步骤；播放或加载失败的话，附上那个片源的日志（“管理片源”里片源旁边的“日志”）。

一集不自带片源，剧都来自片源插件。某个片源打不开、搜不到、播不了，多半是插件的问题，请到插件自己的仓库反馈（“管理片源”里写着它来自哪个仓库），比如红果短剧插件在 [giuem/ichiwa-hongguo](https://github.com/giuem/ichiwa-hongguo)。这里收一集本身的问题：界面、播放器、记录、插件的安装和运行。

改动比较大，或者要加新功能的话，先开一个 issue 聊一下方向，免得白做。

## 开发环境

需要 Go 1.27.3 或更高版本（以 [go.mod](go.mod) 为准），不需要 cgo。macOS 上可以直接开发；Windows 和 Linux 能编译和跑测试，但应用还没在真机上验证过，进度见 [#15](https://github.com/giuem/ichiwa/issues/15)。

```sh
git clone https://github.com/giuem/ichiwa.git
cd ichiwa
go tool mygo dev     # 运行应用，改动后自动重启
go test ./...        # 测试
go tool mygo build   # 打包到 build/<系统>-<架构>/
```

自己打包的应用是临时签名，只适合在本机运行；版本号显示 `0.0.0-dev`，不会检查更新。

从源码运行的应用和装好的应用用同一个数据目录（见 [README](README.md#数据存在哪里)），会读写你真实的观看记录。不想碰它们的话，用一个临时的 `HOME` 运行：

```sh
HOME=$(mktemp -d) GOPATH=$(go env GOPATH) GOMODCACHE=$(go env GOMODCACHE) GOCACHE=$(go env GOCACHE) go tool mygo dev
```

刚开始没有片源。`ICHIWA_PLUGIN_DIR=<插件文件夹>` 用开发者模式加载一个插件，比如克隆下来的 [ichiwa-hongguo](https://github.com/giuem/ichiwa-hongguo)；`ICHIWA_PLUGIN_INDEX=<网址或文件>` 让开发版从别处读插件列表，比如在本地生成的 `plugins.json`：

```sh
cp .github/plugin-index/registry.json /tmp/registry.json   # 不加 -registry 会改仓库里的登记表
GH_TOKEN=$(gh auth token) go run ./cmd/ichiwa-index -website /tmp/index -registry /tmp/registry.json
ICHIWA_PLUGIN_INDEX=/tmp/index/plugins.json go tool mygo dev
```

`ICHIWA_TOUR=<目录> go tool mygo dev -background` 会让应用自动浏览各个页面，截图到该目录后退出，改界面后可以用它检查一遍；`-background` 让应用在后台启动，不抢走你正在用的窗口的焦点。没有片源时它截引导页、继续观看、点开一条记录的对话框和片源页；数据目录里有以前版本留下的红果记录时，第一张还会有红果插件的安装确认框（全新的 `HOME` 里没有记录，不会出现）。加载了插件时它走一遍插件的各个页面。

加上 `ICHIWA_TOUR_PART=sources` 时只走片源管理：从插件列表装第一个插件，截发现、确认框、已安装、设置、几个对话框，再在宽、中、窄三种窗口下各截深浅两种外观。配合 `ICHIWA_PLUGIN_DIR=internal/plugin/testdata/userserver` 能看到带设置的开发中插件。和上面一样要用临时 `HOME`。

## 写片源插件

片源插件不在这个仓库里：每个插件是一个独立的 GitHub 仓库。怎么写、怎么调试、怎么发布见[插件开发指南](docs/plugin-development.md)，插件和一集之间的协议见 [docs/plugin-design.md](docs/plugin-design.md)。

## 提交前检查

CI 会跑下面这些，提交前在本地跑一遍：

```sh
gofmt -l .                       # 应该没有输出
go mod tidy                      # 不应该改动 go.mod 和 go.sum
go vet ./... && go tool mygo vet .
GOFLAGS=-tags=nodynamic go test -race ./...
```

CI 在 macOS、Windows 和 Linux 上都会跑测试和构建。

## 约定

- 一个 PR 只做一件事。提交说明用英文祈使句，说清楚改了什么、为什么。
- 界面文字用简体中文，写给普通用户看：短句，说结果，不说实现。
- 改动会改变用户得到的东西（修复、新功能、行为或界面文字的变化）时，在 [CHANGELOG.md](CHANGELOG.md) 顶部的 `## Unreleased` 下加一句给用户看的说明（没有这个标题就加上）。只改文档、测试、CI 或重构的不用写。
- 不要改 `mygo.json` 里的 `version`，也不要打 tag。版本号和发布由维护者用脚本完成，见 [RELEASING.md](RELEASING.md)。

## 许可

提交到本仓库的贡献以 [AGPL-3.0](LICENSE) 发布，和项目其余部分相同。
