# 片源插件：协议设计

一集不内置任何片源。片源是第三方用 JavaScript 写、在 [moejs](https://github.com/MoeForge/moejs) 沙箱里运行的插件：插件只返回数据，界面由一集按固定模板画。红果是第一个插件，在独立仓库 [giuem/ichiwa-hongguo](https://github.com/giuem/ichiwa-hongguo) 里维护。

协议不假设内容是短剧。短剧、电视剧、电影、动画、综艺、单个视频都用同一套模型：**卡片**、**集合**、**剧集**和**播放**。

这份文档是协议的规范，实现和插件都以它为准。

## 1. 目标和边界

要做到：

- 第三方不改一集就能接入一个视频平台：导航、列表、筛选、排行、详情、播放，可选搜索、弹幕和登录。
- 也能接入用户自己的服务器（比如局域网里的媒体服务器），地址由用户在插件设置里填。
- 插件只能访问它声明的网络地址，碰不到本机文件、观看记录和其他插件的数据；局域网只能访问用户在设置里填的那台服务器。
- 插件出错只影响它自己：超时、抛错、返回脏数据，界面都给出能看懂的提示。
- 插件需要的一集版本比用户的新时，安装前提示更新一集。

v1 不做：

- 付费解锁。`vip`、`paid` 的集显示锁，不能播。
- 插件自定义界面、脚本、样式。
- 插件改写播放数据流。解密只支持第 7 节列出的标准方案。
- 字幕、多音轨、直播。模型里给它们留了位置（第 12 节），v1 宿主忽略。
- 插件启动本机程序。看视频用不上，而且有了它插件就能做用户能做的任何事。
- 插件界面文字的多语言。一集只有中文界面。
- 片源以外的插件种类（主题、语言包）。清单的 `kind` 留着以后扩展。

## 2. 宿主分层

```text
internal/ui        视图：读 app 的状态，发出用户操作；不知道片源和插件
internal/app       状态和流程：当前片源、路由、续播、连播、请求代次
internal/library   本地记录：观看进度、追剧、设置，按片源区分
internal/media     播放数据：选流、下载、解密、缓存、本机回环代理
internal/source    协议模型、能力、错误码、Source 接口
internal/plugin    插件：包、清单、moejs 运行、宿主 API、网络沙箱、安装更新
cmd/ichiwa-plugin  给插件作者的命令行：check、call、pack
```

依赖自上而下。`internal/source` 不依赖 moejs，也不依赖任何平台；`internal/plugin` 把一个插件包适配成 `source.Source`；`internal/media` 只认 `source.Playback`。

```go
package source

// Source 是一个片源。方法可能被并发调用；ctx 取消时尽快返回。
type Source interface {
	Info() Info // ID、名称、图标、版本、能力

	Navigation(ctx context.Context) ([]NavItem, error)
	Collection(ctx context.Context, r CollectionRequest) (*CollectionPage, error)
	Media(ctx context.Context, id string) (*Media, error)
	Play(ctx context.Context, r PlayRequest) (*Playback, error)

	// 可选能力；Info().Has 为 false 时宿主不会调用，实现返回 ErrUnsupported。
	Search(ctx context.Context, r SearchRequest) (*CollectionPage, error)
	SearchHome(ctx context.Context) (*CollectionPage, error)
	Suggest(ctx context.Context, query string) ([]string, error)
	Danmaku(ctx context.Context, r DanmakuRequest) (*DanmakuPage, error)
	Refresh(ctx context.Context, ids []string) ([]Card, error)
	Account(ctx context.Context) (*Account, error) // 没登录时返回 nil
	SignIn(ctx context.Context) (*Account, error)
	SignOut(ctx context.Context) error
}
```

插件和测试用的假片源都实现这个接口。界面一律用 `Info().Has(能力)` 决定显示什么，不做类型断言。

## 3. 片源和身份

- 每个片源有全局唯一的 `id`，就是清单里的 `id`。
- 插件给出的媒体、剧集、集合 ID 只在它自己的片源内有意义，对宿主不透明。宿主内部的引用总是 `(片源 ID, ID)`，插件看不到其他片源的 ID。
- 观看记录、追剧、列表缓存都按片源区分。缓存文件名用 `sha256(片源 ID, 媒体 ID, 剧集 ID)`，不直接用插件给的 ID 拼路径。
- 界面一次浏览一个片源，在侧栏顶部切换。“继续观看”和“追剧”跨片源列在一起，卡片上标出片源；片源被停用或卸载时，记录保留，点开提示“片源不可用”，并给出安装或启用的入口。

## 4. 插件包

插件是一个 zip，根目录放 `plugin.json`，入口是 ES module，用 JavaScript 或 TypeScript 写：

```text
plugin.zip
├── plugin.json
├── index.js        # main 指向的入口，也可以是 index.ts
├── lib/*.js        # 或 lib/*.ts；只能用 ./ 或 ../ 相对导入，不能导入包外的模块
├── icon.png        # 可选，正方形 PNG/JPEG/WebP，边长 128–4096，不超过 1 MiB
└── LICENSE
```

- zip 不超过 8 MiB，解压后不超过 32 MiB。路径不能含 `..`、反斜杠、控制字符、符号链接；只差大小写的同名文件算冲突。
- 不能用 `eval`、`new Function` 和动态 `import()`。要用 npm 包，先用打包工具打成一个文件。
- `.js`、`.mjs` 是 JavaScript，`.ts`、`.mts` 是 TypeScript，可以混用，代码文件合计不超过 4 MiB。

### TypeScript

`main` 和它导入的模块可以直接是 `.ts` 文件，不用构建：一集编译时擦掉类型（和 Node 的类型擦除一样），不做类型检查，运行的是剩下的 JavaScript。报错和调用栈里的行号、列号就是 `.ts` 源码里的，不需要 source map。

- 擦掉的：类型标注、类型参数和类型实参、`as`、`satisfies`、`x!`、`interface`、`type`、`declare`、只含类型的 `namespace`、`import type`、`export type`，以及类成员的 `public`、`private`、`readonly` 等修饰符。只被当作类型用的导入随之去掉，和 tsc 一样。
- 有运行时语义的 TypeScript 写法编译失败，报出所在行：`enum`、`const enum`、含值的 `namespace`、构造函数的参数属性（`constructor(private x: T)`）、`import x = require()`、`export =`。装饰器和 TSX 不支持。
- `.ts` 模块导入时，写 `.js`（`.mjs`）的先找同名的 `.ts`（`.mts`），没有再找写的文件（`./util.js` 在 `util.ts`、`util.js` 都有时是 `util.ts`，和 tsc 一样）；别的写法先按写的找，没有再依次加上 `.ts`、`.js` 找（`./util` 找 `util.ts`，`./http.client` 找 `http.client.ts`）。`.js` 模块只按写的文件名找。
- 和 tsc 不同、不支持的：导入目录（`./lib` 不会找 `lib/index.ts`，要写 `./lib/index.ts`）；只有 `.d.ts` 的模块（`types.d.ts` 只能用 `import type` 导入，被擦掉；`export * from "./types"` 这类留下来的导入找不到它，编译失败）。`.d.ts` 不能当 `main`。
- `ichiwa-plugin check`、`call`、`pack`、开发者模式、发布 workflow 和插件索引都直接用 `.ts` 源码，和 `.js` 的规则一样。

### plugin.json

```json
{
  "id": "example",
  "name": "示例视频",
  "description": "一句话介绍，显示在插件列表里。",
  "kind": "source",
  "version": "1.2.0",
  "apiVersion": 1,
  "minAppVersion": "2026.1201.1",
  "main": "index.js",
  "icon": "icon.png",
  "license": "MIT",
  "homepage": "https://github.com/someone/ichiwa-example",
  "permissions": {
    "network": ["api.example.com", "*.cdn-example.com", "{setting:server}"]
  },
  "requestHeaders": [
    { "hosts": ["img.example.com"], "kinds": ["image"], "headers": { "Referer": "https://www.example.com/" } },
    { "hosts": ["{setting:server}"], "headers": { "Authorization": "Bearer {storage:token}" } }
  ],
  "settings": [
    { "key": "server", "label": "服务器地址", "type": "url", "placeholder": "http://192.168.1.10:8096", "required": true },
    { "key": "quality", "label": "默认清晰度", "type": "select",
      "options": [{ "value": "", "label": "自动" }, { "value": "720", "label": "720P" }] }
  ]
}
```

| 字段 | 规则 |
| --- | --- |
| `id` | `^[a-z0-9][a-z0-9._-]{0,62}[a-z0-9]$` 或单个字符 `^[a-z0-9]$`：不能以 `.`、`-`、`_` 结尾（Windows 会去掉目录名末尾的点）。安装后不能变，和发布它的 GitHub 仓库绑定 |
| `name`、`description` | 显示给用户，分别不超过 32 和 200 字 |
| `kind` | 目前只有 `source` |
| `version` | 语义化版本，和 Release 标签 `v<version>` 一致 |
| `apiVersion` | 协议大版本，目前是 `1`。宿主不支持的大版本拒绝安装 |
| `minAppVersion` | 可选。插件需要的最低一集版本，格式同一集的版本号 `YYYY.MDD.N`，逐段按数字比较；一集比它旧时拒绝安装，提示更新一集 |
| `permissions.network` | 插件能访问的主机，三种写法：精确域名或 `*.example.com`（必须是可注册域名的子域），只能是 ASCII（国际化域名写 punycode），不能写 IP（包括 `0x08.0x08.0x08.0x08` 这类变形写法）、`localhost`、端口；`*` 表示任何公网主机，只能单独写；`{setting:<key>}` 表示用户在设置项 `<key>`（`type` 必须是 `url`）里填的那台服务器，见第 11 节 |
| `requestHeaders` | 可选，最多 16 项。宿主替插件请求图片（`image`）和媒体（`media`：`mp4` 下载、`hls` 代理的全部请求）时附带的请求头，见第 11 节 |
| `settings` | 可选，最多 16 项。用户在片源管理里填的设置，插件用 `host.setting(key)` 读，见下 |

`settings` 的每一项：

| 字段 | 规则 |
| --- | --- |
| `key` | `^[a-zA-Z][a-zA-Z0-9_]{0,31}$`，不能重复 |
| `label` | 必需，≤ 16 字（去掉换行、控制字符和看不见的格式字符后数） |
| `help` | 可选，显示在控件下面的一句说明，≤ 80 字 |
| `link` | 可选，`https` 地址，显示成 `help` 后面的“获取”链接（比如申请 API 密钥的页面） |
| `type` | `text`（默认）、`password`、`boolean`、`select`、`url`。不认识的类型、`options` 不合格的 `select` 按 `text` 处理 |
| `placeholder` | 可选，≤ 40 字 |
| `options` | `select` 必需：`{ value, label }` 的数组，1 到 32 项；`value` 可以为空串，不能有首尾空白（用户选的值会去掉首尾空白，这样的选项永远选不中）；`label` ≤ 64 字；`value` 和 `label` 都不能重复 |
| `required` | 可选。必填项没填时，片源不能浏览，见第 14 节 |

设置的值都是字符串，`boolean` 存 `"true"` 或 `"false"`，没填时 `host.setting` 返回 `undefined`；空串等于没填（`select` 选了 `value` 为空串的项也是）。每个值不超过 2048 字节、不能有换行和控制字符（值可能进请求头），一个插件的全部设置共 64 KiB。插件更新后，存着的值不再合格（设置项没了、`select` 没了这个选项）时按没填处理。`url` 必须是 `http` 或 `https` 的绝对地址，可以带端口和路径，不能带用户名密码；保存时去掉末尾的 `/`。`password` 的值在界面上遮住，和其他设置一样存在插件自己的数据里，不进系统钥匙串。值改了以后，进行中的调用不受影响，之后的调用读到新值；宿主清掉这个片源的全部列表缓存（包括这次启动还没打开过的页面）和缓存的剧集，停掉正在播放的 HLS 流，从导航的第一项重新加载。

清单里不认识的字段忽略。

## 5. 导出函数

每个插件必须导出四个函数：

| 函数 | 作用 |
| --- | --- |
| `navigation()` | 侧栏里这个片源的导航项，每项打开一个集合 |
| `collection(req)` | 集合的一页：列表、分区、筛选、排行、演员页都是集合 |
| `media(req)` | 媒体详情：简介、演职人员、季、全部剧集、相关推荐 |
| `play(req)` | 一集的播放地址 |

可选能力由导出的函数决定：导出了哪个函数，就有对应的能力；没导出的，界面上不出现相关入口。安装时只编译不执行就能检查。清单里没有声明能力的字段。

| 能力 | 函数 | 界面 |
| --- | --- | --- |
| `search` | `search(req)` | 侧栏的搜索、⌘F |
| `search.suggest` | `suggest(req)` | 输入时的联想词，需要 `search` |
| `search.home` | `searchHome()` | 搜索框为空时显示的热搜榜等分区，需要 `search` |
| `danmaku` | `danmaku(req)` | 弹幕开关、D 快捷键 |
| `refresh` | `refresh(req)` | 按 ID 批量取卡片：补全缺图的卡片，刷新追剧的更新进度 |
| `account` | `account()`、`signIn()`、`signOut()`，三个都要导出 | 片源管理里的登录、退出登录，侧栏片源切换处显示登录的账号；见第 8 节“登录” |

每个函数接收一个 JSON 对象，返回一个 JSON 对象，或者它的 Promise。

## 6. 数据模型

用 TypeScript 写；插件 SDK 附带同样的 `index.d.ts`，Go 侧结构一一对应。JSON 字段用 camelCase。

约定：时长和弹幕时间用秒，可以有小数；时间点用 Unix 秒；可选字段省略或给 `null` 都行；字符串首尾空白会被去掉；所有 URL 必须是 `http` 或 `https`，主机在 `permissions.network` 内。

图片地址可以用 `{size}` 说明尺寸放在哪里，给能按尺寸出图的图片服务用：`https://img.example.com/cover.jpg?w={size}`、`https://img.example.com/{size}/cover.jpg`。宿主把它换成图片显示宽度的像素数（已乘屏幕倍数，向上取到 80 的倍数，最大 1600），查询串里被 `URL` 写成的 `%7Bsize%7D` 也算。宿主按片源和填好尺寸后的地址缓存图片：查询串保留，但去掉每次获取都变的签名参数（不分大小写：`x-expires`、`x-signature`、`expires`、`signature`、`key-pair-id`，和以 `x-amz-`、`x-goog-` 开头的）和 `#` 后面的部分，所以别用这些名字区分图片。内存里最多留 400 张，磁盘上最多 256 MiB，超出时先丢最久没用的；片源设置改了以后，这个片源内存里的图片（包括加载失败的）重新加载。不用它时，尽量给 800 像素左右的图：宿主要下载并解码整张图。

### 卡片

列表里的每一项都是卡片。卡片打开什么由 `kind` 决定：

```ts
interface Card {
  kind: "media" | "collection"; // media 打开详情页；collection 打开集合页（如演员主页、片单）
  id: string;                   // media 的 ID 或集合的 ID，≤ 1024 字节
  title: string;
  subtitle?: string;            // 第二行：简介摘要、演员的角色、集数
  image?: string;
  shape?: "portrait" | "landscape" | "square" | "circle"; // 图的形状，默认 portrait；人用 circle
  badges?: string[];            // 图上的角标：“完结”“VIP”“更新至 30 集”，最多 2 个，每个 ≤ 8 字
  note?: string;                // 一行附注：热度、评分、上榜理由，≤ 24 字
}
```

### 集合

导航项、频道、排行榜、筛选页、搜索结果、演员主页、相关推荐都是集合。集合 ID 由插件自己编，比如 `"channel:recommend"`、`"rank"`、`"person:123"`、`"related:456"`。

```ts
interface NavItem {
  id: string;        // 集合 ID
  title: string;     // ≤ 8 字
  icon?: Icon;       // 宿主图标名，见下；不认识的显示默认图标
}

type Icon = "home" | "fire" | "star" | "sparkles" | "trophy" | "filter" | "film" | "tv"
  | "drama" | "anime" | "music" | "news" | "sport" | "kids" | "calendar" | "grid";

interface CollectionRequest {
  id: string;
  filters?: Record<string, string>; // 用户选的筛选项；首次打开为空
  cursor?: string;                   // 翻页时原样传回上一页的 cursor
}

interface CollectionPage {
  title?: string;        // 不给就用导航项或卡片的标题
  header?: Header;       // 集合本身的介绍，如演员主页
  filters?: FilterRow[]; // 只在第一页（没有 cursor）时读取
  layout?: "grid" | "list" | "ranked"; // items 的排法，默认 grid；ranked 显示名次
  sections?: Section[];  // 分区，只在第一页读取，排在 items 前面
  items?: Card[];        // 一页最多 200 张
  cursor?: string;       // 为空表示没有下一页；≤ 4096 字节
  error?: PageError;     // 列表部分失败：筛选行、介绍头、分区照常显示，列表处显示错误和重试
}

interface PageError {
  code: ErrorCode;       // 见第 10 节
  message?: string;
  retryAfter?: number;   // 秒
}

interface Header {
  title: string;
  image?: string;
  shape?: Card["shape"];
  description?: string;
  meta?: Meta[];
}

interface Meta { label?: string; value: string }   // “热度 1.2 亿”“2024”“评分 8.9”

interface FilterRow {
  key: string;
  title: string;                                // “题材”
  options: { value: string; title: string }[];  // 第一项通常是“全部”，value 为 ""；省略 value 也按 "" 处理
  value: string;                                // 当前选中的 value
}

interface Section {
  title: string;
  layout?: "row" | "grid" | "ranked";  // 默认 row：横向一行
  items?: Card[];
  collection?: string;  // 不给 items 时，宿主用这个集合 ID 再调用 collection 取第一页
  more?: string;        // 可选，“查看全部”打开的集合 ID
}
```

筛选：用户改了某一行，宿主带着全部当前选择重新调用 `collection`（不带 cursor），插件在返回的 `filters` 里给出新的各行和选中值。如果筛选行拿到了、列表没拿到，返回筛选行并在 `error` 里说明，用户还能改筛选或重试；整页都拿不到才抛错。各行之间的依赖（比如换了体裁，其他行的选项跟着变）由插件处理。排行榜就是带“榜单”筛选行、`layout: "ranked"` 的集合。

### 媒体详情

```ts
interface Media {
  id: string;
  title: string;
  image?: string;          // 竖版海报
  backdrop?: string;       // 横版背景图，可选
  description?: string;
  badges?: string[];
  meta?: Meta[];
  tags?: string[];
  people?: Card[];         // 演职人员，kind 一般是 collection（打开人物页）
  aspect?: "portrait" | "landscape"; // 画面方向，默认 landscape；各集可以单独覆盖
  seasons?: Season[];      // 同一部作品的各季，含本季
  episodes: Episode[];     // 本季全部剧集，按播放顺序；电影、单个视频只有一集；最多 5000
  sections?: Section[];    // 相关推荐等，一般给 collection 让宿主延后加载
}

interface Season {
  id: string;              // 这一季的媒体 ID
  title: string;           // 选季按钮上的短名，如“第二季”
  name?: string;           // 这一季作品的完整名称，如“某某 第二季”；追剧、记录里用它，省略时用 title
  image?: string;          // 这一季的海报
  current?: boolean;       // 当前这一季
  available?: boolean;     // 已上线；默认 true
  note?: string;           // 未上线时显示，如“12 月 1 日上线”
}

interface Episode {
  id: string;
  title?: string;          // 省略时显示“第 N 集”
  duration?: number;
  image?: string;
  badges?: string[];       // “新”“预告”
  aspect?: "portrait" | "landscape";
  lock?: "login" | "vip" | "paid" | "unavailable"; // 省略或 null 表示能播；不认识的值、不是字符串的值按 unavailable 处理
}
```

宿主行为：本季最后一集播完后，如果自动连播开着，接着播 `seasons` 里下一个 `available` 季的第一集。`lock` 的集显示锁，点了提示原因，自动连播跳过。`lock: "login"` 的集在有 `account` 能力的片源里，点了提示登录并给出登录按钮，登录后宿主重新调用 `media`。

### 各函数的输入输出

```ts
navigation(): { items: NavItem[] }                         // 1 到 12 项
collection(req: CollectionRequest): CollectionPage
media(req: { id: string }): Media
play(req: PlayRequest): Playback                           // 见第 7 节

search(req: { query: string; filters?: Record<string, string>; cursor?: string }): CollectionPage
searchHome(): CollectionPage                               // 一般只有 sections
suggest(req: { query: string }): { items: string[] }       // 最多 10 个
danmaku(req: { mediaId: string; episodeId: string; cursor?: string }): DanmakuPage
refresh(req: { ids: string[] }): { items: Card[] }         // media ID，最多 50 个；只返回查到的

interface DanmakuPage {
  items: { id?: string; text: string; time: number }[];   // 按 time 排序
  cursor?: string;  // 一页可以为空；宿主继续翻到 cursor 为空
}
```

### 宿主怎么检查返回值

- 顶层不是对象，或缺必需字段（如 `media` 没有 `episodes`）：这次调用失败，按 `plugin` 错误处理。
- 列表里某一项不合格（不是对象，缺 `id` 或 `title`）：丢掉这一项，其余照常显示。抓取类插件常有个别脏数据，不应该整页报错。
- 可选字段不合格（类型不对、URL 不在白名单、数值为负或不是有限数）：丢掉这个字段。必需字段类型不对，按缺字段处理。
- 数字字段接受小数，需要整数的地方向下取整；`id` 等字符串字段给了数字时转成字符串。
- 同一列表里 `id` 重复的，只保留第一个。
- 不认识的字段和枚举值忽略（枚举值先去掉首尾空白，不认识的按默认处理；`lock` 例外，见上）。超长字符串截断。
- `encryption` 不合格的流整路丢弃，不会当作未加密播放。
- 每次调用最多返回 4 MiB 的 JSON。

## 7. 播放

插件只负责拿到播放地址和密钥；挑哪路流、下载、解密、缓存、交给播放器都由宿主做。

```ts
interface PlayRequest {
  mediaId: string;
  episodeId: string;
  prefer: {
    maxHeight: number;  // 宿主想要的最高分辨率（按短边），目前 1080
    hevc: boolean;      // 这台设备能硬解 HEVC
  };
}

interface Playback {
  streams: Stream[];    // 插件按自己的偏好排序；宿主按设备能力再挑
  expiresAt?: number;   // 地址过期的时间；过期后宿主重新调用 play
}

interface Stream {
  url: string;
  backupUrls?: string[];             // 同一内容的备用地址，主地址失败时依次尝试
  container: "mp4" | "hls";
  headers?: Record<string, string>;  // 请求媒体时附带；不允许 Host、Range、Connection、Content-Length、Transfer-Encoding
  codec?: string;                    // "h264"、"hevc"、"av1"……
  width?: number;
  height?: number;
  bitrate?: number;                  // bit/s
  encryption?: {
    scheme: "cenc";                  // MP4 通用加密，AES-128-CTR
    key: string;                     // 32 位十六进制
  };
}
```

- 媒体地址和跳转后的地址都必须在 `permissions.network` 内。
- `mp4`：宿主下载到缓存后播放；有 `encryption` 时下载完解密。以后可以改成边下边播，协议不变。
- `hls`：宿主起一个只监听 127.0.0.1 的回环代理，替播放器附加请求头。播放列表、分段、HLS 标准 AES-128 的密钥请求都经过代理，同样受白名单约束。
- 请求媒体时，`Stream.headers` 和清单 `requestHeaders` 里 `kinds` 含 `media` 的同时生效，同名的以 `Stream.headers` 为准。
- 挑流：先去掉设备放不了的编码，再选短边不超过 `maxHeight` 里最高的；没有就放宽分辨率。

## 8. 宿主 API

插件运行时提供标准的 `fetch`、`URL`、`URLSearchParams`、`Headers`、`Request`、`Response`、`AbortController`、`TextEncoder`、`TextDecoder`、`atob`、`btoa`、`setTimeout`、`console`，以及全局对象 `host`：

```ts
interface Host {
  storage: {        // 持久化，按插件隔离，总量 64 KiB；存设备号、令牌
    get(key: string): string | undefined;
    set(key: string, value: string): void;   // 超出总量时抛错
    delete(key: string): void;
  };
  cache: {          // 内存，按插件隔离，一集退出即清空；总量 4 MiB（每项另计 64 字节），单项 256 KiB，最多 4096 项，满了先丢最早写入的
    get(key: string): string | undefined;
    set(key: string, value: string, ttlSeconds?: number): void;
    add(key: string, value: string, ttlSeconds?: number): boolean; // 不存在（或已过期）才写，原子操作；写了返回 true。用来在并发的调用之间加锁
    delete(key: string): void;
  };
  crypto: {         // moejs 没有 WebCrypto，由宿主提供
    md5(data: Bytes): string;                       // 十六进制
    sha1(data: Bytes): string;
    sha256(data: Bytes): string;
    hmac(alg: "md5" | "sha1" | "sha256", key: Bytes, data: Bytes): string;
    aes(o: { mode: "ecb" | "cbc" | "ctr" | "gcm"; key: Bytes; iv?: Bytes; data: Bytes;
             decrypt?: boolean; padding?: "pkcs7" | "none"; aad?: Bytes }): Uint8Array;
    rsa(o: { publicKey: string; data: Bytes; padding: "pkcs1" | "oaep-sha1" | "oaep-sha256" }): Uint8Array;
    randomBytes(n: number): Uint8Array;             // n ≤ 1024
    uuid(): string;                                 // v4
  };
  encoding: {
    hex(b: Uint8Array): string;           fromHex(s: string): Uint8Array;
    base64(b: Uint8Array): string;        fromBase64(s: string): Uint8Array;   // 也接受 URL 安全的写法
    utf8(s: string): Uint8Array;          fromUtf8(b: Uint8Array): string;
    gunzip(b: Uint8Array): Uint8Array;    inflate(b: Uint8Array, raw?: boolean): Uint8Array; // 结果 ≤ 4 MiB
  };
  device(): { platform: "macos" | "windows" | "linux" | "ios" | "tvos"; appVersion: string; locale: string };
  error(code: ErrorCode, message?: string, extra?: { retryAfter?: number }): Error;

  setting(key: string): string | undefined;  // 用户填的设置，见第 4 节 settings；清单里没有的 key 返回 undefined
  openURL(url: string): void;                // 在用户的浏览器里打开 https 网页，主机在 permissions.network 内；只在 signIn 里可用，别处调用抛错

  // 以下只在 signIn 调用里可用，别处调用抛错。见下面的“登录”
  signInPrompt(o: { qr?: string; text?: string }): void;
  webSignIn(o: { url: string; cookiesOf: string; until: string[]; userAgent?: string }): Promise<{ cookie: string }>;
  waitForRedirect(o: { port: number; path?: string }): Promise<Record<string, string>>;
}

type Bytes = string | Uint8Array;  // 字符串按 UTF-8 编码
```

### 登录

有 `account` 能力的片源可以登录。账号的凭据由插件自己存在 `host.storage` 里，宿主不经手。

```ts
interface Account { id: string; name: string; image?: string } // name ≤ 32 字
account(): Account | null    // 现在登录的账号；宿主在启用片源、登录、退出登录后调用，结果缓存到下次登录状态变化。没有 id 或 name 的按 plugin 错误处理
signIn(): Account            // 用户点了“登录”；完成登录后返回账号，用户取消时宿主中断这次调用
signOut(): void              // 用户点了“退出登录”；插件清掉自己存的凭据
```

`signIn` 的超时是 5 分钟，期间宿主显示登录窗口，有“取消”按钮。插件用下面三种办法之一让用户完成登录：

- **扫码**：`host.signInPrompt({ qr, text })` 让登录窗口显示二维码（`qr` 是要编码的文本，≤ 1024 字节）和一句说明（≤ 80 字；换行、控制字符、双向控制字符等看不见的字符去掉），然后插件自己轮询平台的扫码状态。可以多次调用来换码。超过限制时抛错。
- **网页登录**：`host.webSignIn({ url, cookiesOf, until })` 在一集自己的窗口里打开平台的登录页（`url` 必须是 `https`，主机在 `permissions.network` 内；写了 `*` 时也不能是 IP（包括 `127.1`、`0x7f.0.0.1` 这类写法）、`localhost`、`.local`、`.lan`、`.internal` 这类本机和局域网的名字，或不带点的名字）。这个窗口的网页数据和别处隔离，关闭后丢弃。页面不能调用一集的任何东西，可以跳转到任何 `http`、`https` 网页（登录常要经过别的域名），打开的新窗口用同一个会话、同样的规则，随登录窗口关闭；窗口标题写着当前网页的域名。登录窗口不经过第 11 节的网络检查：解析到内网的域名、跳转到内网的地址拦不住，所以宿主只对插件给的地址做上面的检查。`until` 列出的 Cookie（1 到 16 个）全部出现后，窗口关闭，返回请求 `cookiesOf`（必须在 `permissions.network` 内）时会带的 `Cookie` 头。用户关掉窗口时以 `name` 为 `AbortError` 的错误拒绝，这次 `signIn` 算用户取消，不管插件怎么处理这个错误：插件 1 秒内没结束就被中断。同时只能开一个。
- **浏览器跳转**（OAuth）：`host.waitForRedirect({ port, path })` 在 `127.0.0.1:<port>` 上等一次跳转，返回跳转地址的查询参数（每个参数取第一个值）；插件先用 `host.openURL` 打开授权页。`port` 在 1024 到 65535 之间；路径不是 `path` 的请求回 404，不算数；等到一次请求或 `signIn` 结束就关闭监听。本机已经有程序在这个端口上（`127.0.0.1` 或 `::1`）时抛错，不替它接收；错误不带系统的原话。同时只能等一个，一次 `signIn` 最多 8 次；`host.openURL` 的主机也要在 `permissions.network` 内（规则同 `webSignIn` 的 `url`），一次 `signIn` 最多 8 次。插件要自己生成并比对 OAuth 的 `state`。

必填设置没填时，宿主不调用这三个函数（第 14 节）。登录或退出登录后，宿主重新加载这个片源的页面，因为登录与否会改变插件返回的内容。

插件抛 `host.error("signIn")` 表示这次请求要先登录：宿主提示登录并给出按钮，登录后重新调用。

`console.log` 等写进这个插件自己的日志（每个插件保留最近 1 MiB），在插件设置里可以查看和导出，方便用户报问题。

## 9. 运行和限制

- 安装和启动时把模块编译一次。每次调用新建一个 moejs 运行时执行，调用结束即销毁：插件不能靠全局变量在调用之间保存状态，要用 `host.storage` 或 `host.cache`。调用返回、出错或被取消后，还没完成的请求、定时器和 `finally` 都不会再执行，所以锁、“进行中”标记这类状态要带过期时间。同一个插件的多个调用会同时运行，各自是独立的运行时。
- 每次调用内存上限 64 MiB；超时默认 15 秒，`media` 和 `play` 30 秒。宿主不再需要结果时（比如用户离开了页面）立即中断调用。
- 同一个插件最多同时运行 4 个调用，其余排队。宿主预热还没打开的页面（包括这些页面的封面和热搜榜）的调用排在用户等着的调用后面，并且最多占 3 个，总给用户的调用留一个。每次调用最多同时有 16 个请求在路上，总共最多发 256 个请求（跳转也算），超过的 `fetch` 直接失败。
- 宿主取消的调用不算错误，不显示任何提示。
- 不会因为连续失败自动停用插件；插件设置里显示最近的错误和日志入口。

## 10. 错误

插件用 `throw host.error(code, message)` 告诉宿主需要区别对待的情况。抛出的其他异常一律当作 `plugin`：

| code | 含义 | 宿主怎么做 |
| --- | --- | --- |
| `unavailable` | 这集或这部作品放不了：下架、锁定、地区限制、匿名用户受限 | 显示原因；自动连播时跳过这一集，连续 3 集都放不了才停。带 `retryAfter` 时，手动重试也要等这么久 |
| `rateLimited` | 被平台限流 | 等 `retryAfter` 秒（默认 30）后才允许重试，显示倒计时 |
| `notFound` | ID 不存在 | 从列表移除；记录里标为“已不存在” |
| `network` | 连不上平台 | 提示检查网络，可以立即重试 |
| `setup` | 设置没填或填得不对（比如服务器地址错了、密钥失效） | 显示原因和“打开设置”按钮，跳到片源管理里这个插件的设置 |
| `signIn` | 要先登录 | 显示原因和“登录”按钮；没有 `account` 能力的片源按 `plugin` 处理 |
| `plugin` | 其他错误、超时、返回的数据不合格 | 提示“片源出错”，带插件日志入口 |

`message` 会显示给用户：写给普通用户看的一句话，不超过 120 字。网络中断、超时、取消由宿主自己判断，插件不用报告。

## 11. 网络和安全

- `fetch` 只能访问 `permissions.network` 里的主机，每次跳转重新检查，最多 10 跳；跳到别的主机时去掉 `Authorization`、`Cookie` 请求头。`*` 放行任何公网主机。
- **建立连接时检查解析出的 IP**：环回、私有网段、链路本地、CGNAT、组播、未指定地址、云服务元数据地址一律拒绝。只比对域名不够：插件作者控制的域名可以解析到内网。`*` 也一样。
- **用户的服务器**：`{setting:<key>}` 放行用户在这个设置里填的地址的协议、主机和端口（没写端口按协议的默认端口），只放行这一个，主机可以是 IP、`localhost`、局域网里的名字，解析出的 IP 不检查，但链路本地、组播、广播、未指定地址不拨：一个名字解析出好几个地址时（mDNS 的 `nas.local` 常常同时有 `fe80::` 和局域网地址），只连能连的，一个都不剩才拒绝；解析出云服务元数据地址（`169.254.169.254`、`fd00:ec2::254` 等，NAT64 包着的也算）时整个拒绝。主机按字面比对：同一个地址换个写法（另一个名字、IPv4 映射的 IPv6）不算这台服务器。到这台服务器的连接单独放一个连接池，不会被别的请求复用。设置没填或不是合格的地址时，什么都不放行。跳转到别的地址时按普通规则检查。
- **`requestHeaders`**：`hosts` 是精确域名、`*.example.com` 或 `{setting:<key>}`，每一项都必须在 `permissions.network` 内（写了 `*` 时任何域名都在内，`{setting:<key>}` 要原样列出），不能写 `*`；`kinds` 是 `image`、`media` 的子集，省略时两种都算，不认识的值忽略，一个认识的都没有的整项不用。允许的请求头：`Referer`、`Origin`、`User-Agent`、`Cookie`、`Authorization` 和 `X-` 开头的，别的拒绝安装。值里的 `{setting:<key>}`（`<key>` 必须是 `settings` 里有的，否则拒绝安装）、`{storage:<key>}` 在发出请求时换成当时的设置值、`host.storage` 值；有占位符没有值的（比如还没登录），或者换完带换行、控制字符的，这个请求头不发。跳转到别的主机、或从 https 跳到 http 之后都不带，跳回来也不带。清单里值带换行的整项丢弃。同一主机上跳转时，调用方没设 `Referer` 的，清单的 `Referer` 替换掉 HTTP 客户端自动加的上一跳地址；跳到别的主机时自动加的 `Referer` 去掉，不把上一跳地址里的东西带过去。只用于宿主替插件发的图片和媒体请求，插件自己的 `fetch` 不加。图片只按给出它的片源（卡片、记录、追剧都记着片源）的规则和请求头下载：别的插件给出的同一个地址，不带这个插件的请求头，也不能借它访问用户的服务器；片源不明或者没加载的，按普通规则下载，不带任何请求头。
- 一个主机同时符合几项 `requestHeaders` 时，按清单里的顺序合并，同名的以后面的为准。
- 每个插件有自己的 Cookie 存储，只在内存里，按标准规则保存响应的 `Set-Cookie`、附加到之后的请求；请求自己带了 `Cookie` 头时（值为空也算），宿主不再附加存储里的，也不发送空的 `Cookie` 头。需要长期保存的令牌放 `host.storage`。
- 图片和媒体地址受同一份白名单约束；宿主请求它们时不带插件 Cookie 存储里的 Cookie，只带 `requestHeaders` 和 `Stream.headers` 给的。
- 插件看不到观看记录、追剧、设置和其他插件的数据，不能读写文件、启动进程、调用系统接口。

插件仍然能做到、安装时要告诉用户的：把用户的搜索词和观看的内容发给它声明的服务器；返回误导性的内容；消耗流量。写了 `*` 的，安装时另外提示“可以访问任何网站”；写了 `{setting:…}` 的，提示“会访问你在设置里填的服务器，可以是局域网里的”。

## 12. 兼容和演进

- 协议大版本 `apiVersion` 只在不兼容时才升。其余改动只加不减：新字段、新能力、新宿主 API。
- 宿主忽略不认识的字段和枚举值，所以插件可以放心多返回东西。
- 插件用到某个版本才有的宿主功能时写 `minAppVersion`，更旧的一集会提示“需要更新一集”，而不是运行到一半出错。
- 留给以后的扩展：`Stream.subtitles`、`Stream.audioTracks`、`Media.live`。

## 13. 发布、安装和更新

发布：插件放在公开的 GitHub 仓库，加 topic `ichiwa-plugin`；Release 标签 `v<version>`，附件 `plugin.zip`。一集的仓库提供可复用的 workflow `.github/workflows/plugin-release.yml`，推送标签时用和 `ichiwa-plugin check`、`pack` 同一套规则检查、打包，核对标签和清单的 `version`，发布 Release，附上 `plugin.zip` 和 `SHA256SUMS`。插件仓库放一个完整的调用文件 `.github/workflows/release.yml`：

```yaml
name: Release

on:
  push:
    tags: ["v*"]

permissions:
  contents: write

jobs:
  release:
    uses: giuem/ichiwa/.github/workflows/plugin-release.yml@main
```

要先构建的插件用输入 `node-version`、`build`（比如 `npm ci && npm run build`），插件不在仓库根目录时用 `directory`。要固定一集的版本，把 `uses:` 后面的 `@main` 和输入 `ichiwa-ref` 一起改成同一个标签或提交。构建和打包在只读权限的 job 里做，检出不保留凭据；发布是另一个 job，只下载打好的包，再检查一遍后发布，插件的构建命令拿不到能写仓库的 token。两个 job 都不用 setup-go、setup-node 的缓存，构建 job 写进缓存的东西到不了发布 job。

发现：

- 一集的仓库每天跑一次 workflow（`.github/workflows/plugin-index.yml`，它调用 `cmd/ichiwa-index`，本地也能跑：`GH_TOKEN=$(gh auth token) go run ./cmd/ichiwa-index`）：搜索 topic `ichiwa-plugin`，下载并校验每个插件的最新 Release，生成插件索引 `plugins.json`，和官网一起发布。一集读索引来列出插件、知道哪些被屏蔽，不直接调 GitHub API（未登录时每小时只能调 60 次）。被举报的恶意插件从索引里移除。
- 索引只是插件列表：装哪个版本、有没有更新，一集都从 GitHub 拿（见下面的“安装”“更新”），不等索引每天更新。
- 也可以直接输入 `owner/repo` 安装不在索引里的插件。
- 官网的插件页（`website/plugins.html`）读同一份索引，列出插件，“安装”按钮用下面的 URL scheme 打开一集。

索引 `plugins.json` 放在官网根目录，图标放在它旁边的 `plugin-icons/`：

```json
{
  "version": 1,
  "generatedAt": "2026-12-01T04:00:00Z",
  "blocked": {
    "repos": ["someone-bad/ichiwa-fake"],
    "ids": ["fake-source"]
  },
  "plugins": [
    {
      "id": "example",
      "name": "示例视频",
      "description": "一句话介绍，显示在插件列表里。",
      "kind": "source",
      "icon": "plugin-icons/example.png",
      "repo": "someone/ichiwa-example",
      "version": "1.2.0",
      "publishedAt": "2026-11-30T09:12:00Z",
      "license": "MIT",
      "apiVersion": 1,
      "minAppVersion": "2026.1201.1",
      "capabilities": ["search", "danmaku"],
      "network": ["api.example.com", "*.cdn-example.com"],
      "url": "https://github.com/someone/ichiwa-example/releases/download/v1.2.0/plugin.zip",
      "sha256": "9f2c…（64 位小写十六进制）",
      "size": 48213
    }
  ]
}
```

| 字段 | 来源和规则 |
| --- | --- |
| `version` | 索引格式的版本，目前是 `1`。只在不兼容时才升；读者先看它，不认识的大版本当作读不了，不再往下解析 |
| `generatedAt` | 生成时间，RFC 3339 UTC |
| `blocked` | 被屏蔽的插件：`repos` 是仓库 `owner/repo`，`ids` 是清单 `id`，各自排好序，没有时是空数组。按 `id` 屏蔽时，登记表里这个 `id` 的仓库也放进 `repos`。见下面的“屏蔽” |
| `plugins` | 按 `id` 排序；没有插件时是空数组 |
| `id`、`name`、`description`、`kind`、`license`、`apiVersion`、`minAppVersion` | 照抄 `plugin.zip` 里的清单。`description`、`license`、`minAppVersion` 清单里没有时省略 |
| `capabilities` | 编译插件包，按导出的函数得出的能力（第 5 节），没有时省略 |
| `network` | 清单的 `permissions.network` 经过检查、去重后的列表（和一集安装时得到的一样）；清单里没有时是 `[]`，从不省略 |
| `icon` | 按下面的图标规则生成的 `plugin-icons/<id>.png`，相对 `plugins.json`；没有合格的图标时省略 |
| `repo` | 发布它的 GitHub 仓库 `owner/repo`，和登记表里这个 `id` 的仓库一致。作者就是 `owner` |
| `version`、`publishedAt` | 收录的 Release 的标签去掉 `v`（必须和清单的 `version` 一致）、发布时间 |
| `url`、`sha256`、`size` | 这个 Release 的附件 `plugin.zip`：地址是 `https://github.com/<repo>/releases/download/v<version>/plugin.zip`，SHA-256 和字节数由 workflow 下载后计算。现在的一集不读这三项，照写是给 2026.1130.2 及更早的一集用的，它们安装索引收录的版本并核对摘要 |

收录规则：

- **`id` 登记表**：一集的仓库里保存一份 `id → repo` 登记表（`.github/plugin-index/registry.json`，`{"<id>": "<owner>/<repo>"}`），由生成索引的 workflow 维护，和索引一起提交。上线时预置 `"hongguo": "giuem/ichiwa-hongguo"`（迁移来的观看记录挂在这个 `id` 上）。
  - 一个 `id` 第一次进索引时登记它的仓库；之后这个 `id` 只收这个仓库，即使它哪天校验失败、搜不到、被删，也不释放给别的仓库。仓库名按 GitHub 的规则不区分大小写。改名、转移由维护者手动改登记表。
  - 同一次运行里有几个仓库第一次用同一个 `id` 时，登记创建时间（GitHub 的 `created_at`）最早的那个，一样早时按 `owner/repo` 的小写字母序取第一个；其余的本次不收。
- **保留旧版本**：只有确定变了才改动一个插件。新 Release 校验没通过（标签和清单对不上、包不合格、没有 `plugin.zip`），或者这次没拿到结果（搜索结果不完整、请求超时、5xx、被限流），都保留上一次收录的条目和图标；从来没有通过的不进索引。只有本次运行完整成功，并且确认仓库已经不存在（404）、改成私有或去掉了 topic `ichiwa-plugin`，才把它移出索引，同时删掉它的图标。
- 读者忽略不认识的字段；`kind` 或 `apiVersion` 不支持的插件照常列出，但不给安装入口。以后要加字段只加不减，不升 `version`。
- 清单的文字字段有长度上限（`name` 32 字、`description` 200 字、`license` 64 字），`permissions.network` 最多 64 项；显示前按下面官网的规则清理。生成器还限制每个条目不超过 32 KiB，整个索引不超过一集读取的上限 4 MiB（超出时去掉最大的条目，屏蔽名单总是保留）。已屏蔽的仓库不下载，也不能登记新 `id`。
- 检查第三方插件包时，编译在子进程里做（限制栈 64 MiB、内存 512 MiB、时间），通过后才在一集或生成器的进程里编译：编译器递归处理运算符，几 KB 的 `1**1**…` 就能让 Go 运行时栈溢出，这种错误恢复不了。插件包里的代码（`.js`、`.mjs`、`.ts`、`.mts`）总共不超过 4 MiB，图标不超过 1 MiB、边长不超过 4096。
- `hongguo` 这个 `id` 一集自己也绑定到 `giuem/ichiwa-hongguo`，索引里没有它或读不到索引时也一样：别的仓库发布的 `hongguo` 装不上。
- 一集不从索引取版本和插件包：安装、更新都取仓库的最新 Release，按第 1 步自己检查。索引只是目录，不是信任的来源；条目里的 `version`、`network` 只用来在列表里显示，可能比 GitHub 上的旧。
- 官网插件页把这些文字都当作第三方内容：只以纯文本显示；换行和控制字符换成空格，双向控制、零宽空格、标签字符这类看不见的格式字符直接删掉（保留 emoji 和一些文字要用的 ZWJ、ZWNJ）；链接只指向 `https://github.com/<repo>`；图标只接受 `plugin-icons/<id>.png` 和作者的 GitHub 头像。`network` 的每一项都照原文列出，`*` 写成“任何网站”，`{setting:<key>}` 写成“你在设置里填的服务器”：页面按一集的规则（`internal/netguard` 的 `ValidPattern`，公共后缀那一条除外）认不出的项排在最前面并标出“无法识别”，不会隐藏，也不会因此显示成“不访问网络”；`network` 不是数组时不给安装入口。

屏蔽：

- 屏蔽名单 `.github/plugin-index/blocklist.json` 由维护者手动维护，可以按仓库或按 `id` 屏蔽，`reason` 只给维护者看，不进索引：

  ```json
  {
    "repos": [{ "repo": "someone-bad/ichiwa-fake", "reason": "冒充红果，收集搜索词" }],
    "ids": [{ "id": "fake-source", "reason": "同上，换了仓库" }]
  }
  ```

- 被屏蔽的插件不进 `plugins`，登记也保留，防止换个仓库再来。生成索引时，`ids` 里每个 `id` 在登记表里的仓库也一起放进 `blocked.repos`。
- 一集按仓库（不区分大小写）和清单 `id` 两样核对 `blocked`：
  - 不能通过链接或 `owner/repo` 安装，提示“这个插件已被移出插件列表，不能安装”；
  - 已经装了的不再检查和安装更新，在片源管理和这个片源的页面上提示“已被移出插件列表，建议卸载”。不自动停用、不自动卸载：观看记录还挂在它上面，由用户决定。

部署：Cloudflare Pages 每次部署替换整个站点，生成的索引不进仓库就会被下一次部署盖掉，所以：

- 生成索引的 workflow 每天 04:00 UTC 运行（避开 `nightly.yml` 的 16:00 UTC，免得两边同时往 `main` 推送，夜间发布被拒）。它把 `website/plugins.json`、`website/plugin-icons/` 和登记表提交到 `main`；除了 `generatedAt` 什么都没变时不提交。推送因为 `main` 变了被拒时，rebase 后重试。
- **只有 `website.yml` 部署官网。** 生成索引的 workflow 自己不部署：每次运行结束都用 `gh workflow run website.yml` 触发一次（`GITHUB_TOKEN` 推送的提交不会触发 `push` 事件，但能触发 `workflow_dispatch`），不管这次有没有提交。这样两个部署不会互相覆盖（`website.yml` 的并发组只留最新的一次），前一天部署失败时第二天也会补上。
- 这些提交只改 `website/` 和 `.github/`，不会触发发布（`scripts/release.sh` 不算它们）。

从网页安装：一集注册 URL scheme `ichiwa`，官网插件页的“安装”按钮链接到

```text
ichiwa://install-plugin?repo=<owner>/<repo>
```

- `install-plugin` 是动作（在 URL 里是 host）。不认识的动作提示“需要更新一集”；不认识的参数忽略。
- 查询串只解码一次，之后 `repo` 必须完全匹配 `^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}$`，仓库名不能是 `.` 或 `..`；`repo` 出现多次、缺少或不合格时都提示“链接不对”，什么也不做。
- 效果和在“管理片源…”里输入 `owner/repo` 一样：一集打开片源管理，照下面的第 2 步列出信息，等用户确认。链接本身从不直接安装。任何网页都能打开这个链接，所以先拿到索引：
  - 一集保存最近一次读到的、认得的索引。这次读不到（断网、出错、版本不认识）时用保存的那份，确认框注明“插件列表不是最新的”；
  - 从来没有读到过索引时，链接和 `owner/repo` 都不安装，提示“暂时读不到插件列表，稍后再试”（版本不认识时提示“需要更新一集”）。没有索引就核对不了 `blocked`，宁可不装。
- 有了索引以后：
  - 仓库或清单 `id` 在 `blocked` 里时，拒绝安装；
  - 都安装仓库的最新 Release（从 `https://github.com/<repo>/releases/latest` 跳转到的标签得知），不管索引收录的是哪个版本；
  - 不在 `plugins` 里时，确认框标出“这个插件不在插件列表里”；如果它的清单 `id` 在 `plugins` 里属于另一个仓库，拒绝安装。
- 插件已经装了时，显示它的详情；同一 `id` 已经绑定别的仓库时，照常拒绝。

安装：

1. 下载 `plugin.zip`，记下 SHA-256；检查清单、路径、导出函数，不执行代码。
2. 告诉用户：名称、来源仓库、版本、许可、要访问的主机，以及第 11 节末尾那段话。
3. 用户确认后原子写入，`id` 和仓库绑定；之后同一 `id` 只接受这个仓库的更新。
4. 装好后切到“已安装”，滚到这个插件，用强调色描边标出，直到用户离开这一页或切换分段。新装的片源打开，侧栏切到它，页面留在片源管理。有必填设置的，光标直接放在第一个没填的必填设置里（打开的插件的设置总是展开在卡片正文里）。

从本机安装（片源管理的“+”菜单里“从文件夹安装…”“从 zip 安装…”）：

- 按第 1 步检查后，同样要用户确认。确认框标出“从本机安装，没有经过插件列表核对”，来源写文件夹或 zip 的路径。
- 读得到索引时照样核对 `blocked` 的 `id`；`id` 在索引里属于某个仓库、或已经装了来自某个仓库的同一 `id` 时，拒绝安装，提示“已有同名的插件来自 <repo>”。
- 装好的插件不绑定仓库，不检查更新，片源管理里写“来自本机”；再从本机装一次就是更新（权限变多时同样先确认）。卸载后可以装来自仓库的同一 `id`。
- 和开发者模式不同：复制一份进插件目录，原来的文件夹改了也不影响。
- 文件夹按 `pack` 的规则读取、打包（不跟随符号链接，路径不能离开文件夹，以 `.` 开头的文件和 `node_modules` 不算，打出的包不超过 8 MiB、解压后不超过 32 MiB），保存打出的 zip；zip 照原样保存。
- 读不到索引、也没有保存的索引时照样能装，只是核对不了 `blocked`。`hongguo` 这类一集自己绑定了仓库的 `id` 同样拒绝。

不在索引里的仓库没有 Release，或者最新 Release 没有 `plugin.zip` 时，取默认分支最新提交的源码包（`https://codeload.github.com/<repo>/zip/<commit>`，提交从 `https://github.com/<repo>/commits/HEAD.atom` 得知），要求仓库根目录有 `plugin.json` 并通过第 1 步的检查。版本号照用清单的 `version`；之后的更新检查也按提交，清单 `version` 变大时才算有新版本。确认框标出“这个仓库没有发布版本，装的是最新的源码”。

- 没有 Release 指 `releases/latest` 跳到的不是 `/releases/tag/…`（GitHub 这时跳到 `/releases`）；没有 `plugin.zip` 指最新 Release 的 `plugin.zip` 是 404。标签不是 `v<版本号>`、下载出错这些情况照常报错，不改装源码。`releases/latest` 跳到别的仓库（改名、转移后 GitHub 跳到 `/<新名字>/releases/latest`）时报错，请用户填新名字，不当作没有 Release：屏蔽是按新名字记的。
- 只有没装过、或者原来就是按源码装的才会改装源码。从 Release 装的插件，更新或重新安装时最新 Release 没有 `plugin.zip`，报“这个仓库的最新发布里没有 plugin.zip”，保留旧版本，不换成源码。
- `commits/HEAD.atom` 跳到别的仓库时同样当作改名、转移，不跟着装。更新时遇到改名、转移，提示先卸载，再用新名字安装。
- 源码包和 `plugin.zip` 一样不超过 8 MiB。去掉 GitHub 加的那一层顶级目录（所有文件必须在同一个顶级目录里），再按 `pack` 的规则去掉以 `.` 开头的文件和 `node_modules`，有符号链接就拒绝；剩下的重新打成 zip 保存、检查。
- 这样装的插件记下仓库和提交。仓库之后进了索引，就按它的最新 Release 更新；不在索引里时一直按提交检查，即使仓库后来发了 Release 也不换成 Release。被屏蔽的同样不更新。

更新：

- 每天检查一次，片源管理的“检查更新”和单个插件“⋯”菜单里的“检查更新”随时检查。在不在索引里都一样，看仓库的最新 Release，版本比装着的大才算新版本；按源码装的、不在索引里的按提交检查（见上）。索引只是不是最新的时候照样检查，屏蔽按保存的那份核对。要访问的主机没有增加时自动更新；增加了就在插件卡片上提示，用户确认后才更新。从具体的主机变成 `*`、新加 `{setting:…}`、新加 `requestHeaders` 里带 `Cookie` 或 `Authorization` 的主机，都算增加。单个插件检查的结果写在它的卡片上：“正在检查…”“已是最新”“检查失败”。
- 被屏蔽的插件（索引的 `blocked`）不再更新，见上面的“屏蔽”。
- 先写到暂存位置，检查通过再替换；失败保留旧版本。
- 插件可以停用、卸载。卸载删掉插件包和它的 `host.storage`；观看记录和追剧保留，片源显示不可用，重新安装后接上。
- 一集读索引的地址是 `https://ichiwa.giuem.com/plugins.json`（`internal/plugin.IndexURL`），开发版（版本号不是 `YYYY.MDD.N` 时）可以用环境变量 `ICHIWA_PLUGIN_INDEX` 换成别的地址或本地文件，发布版不认这个变量。从索引和 Release 下载只走 HTTPS，一集不调 GitHub API：插件的最新版本从 `https://github.com/<repo>/releases/latest` 跳转到的标签得知。

开发：

- 插件设置里的“开发者模式”可以从本地文件夹加载插件，文件变化后自动重新加载，日志实时显示。开发中的插件和装好的插件 `id` 相同时，片源列表、切换和播放都用开发中的；装好的照常更新、卸载，但不打断开发中的那个，卸载也不删两者共用的 `host.storage`。关闭开发者模式后换回装好的。
- 命令行工具 `go run github.com/giuem/ichiwa/cmd/ichiwa-plugin@latest`：`check <目录>` 检查清单和导出；`call <目录> <函数> '<JSON>'` 在同样的沙箱里调用一个函数，打印结果和日志；`pack <目录>` 打出 `plugin.zip`。
- `sdk/index.d.ts` 是协议的类型定义，[plugin-development.md](plugin-development.md) 是写给插件作者的上手指南。

## 14. 界面

侧栏从上到下：

1. **片源切换**：当前片源的图标和名称，点开列出所有已启用的片源，底部是“管理片源…”。一个片源都没有时，这里显示“添加片源”。
2. 当前片源的导航项（`navigation()`），第一项是进入片源时的默认页面。
3. 搜索（有 `search` 能力时）。
4. 继续观看、追剧：本地记录，跨片源。
5. 设置。

页面模板：

| 模板 | 用于 |
| --- | --- |
| 集合页 | 导航项、排行、筛选、演员主页、搜索结果：可选的介绍头、筛选行、分区、卡片网格或名次列表，滚动到底自动翻页 |
| 详情播放页 | 播放器、选集（长剧按 50 集分段）、选季、简介、演职人员、相关推荐分区 |
| 搜索页 | 输入框、联想词、`searchHome` 的分区、结果 |
| 记录页 | 继续观看、追剧，跨片源，卡片上标出片源 |
| 片源管理 | 见下 |

没有某项能力时，相关入口、按钮和快捷键全部隐藏，不显示灰掉的按钮。

侧栏的片源切换：登录了的片源在名称下面小字写账号名；有必填设置没填的，名称旁有强调色圆点。必填设置没填时，这个片源的页面不调用插件，显示“填好设置后才能浏览”和“打开设置”按钮（跳到片源管理里这个插件的卡片，展开设置）。别处（继续观看、追剧、播放）要调用它时也一样不调用，按 `setup` 错误处理。

### 片源管理

标题行：标题“片源”，右边是分段控件“已安装 | 发现”和“+”按钮。切换分段不新增返回历史：返回回到进入片源管理之前的页面。“+”菜单：

- 从 GitHub 安装…：弹出对话框，一个输入框（`owner/repo` 或仓库地址），回车或“安装”开始检查，出错写在输入框下面。`ichiwa://install-plugin` 链接打开的也是这个对话框，仓库已经填好、已经开始检查。
- 从文件夹安装…、从 zip 安装…：系统的打开对话框，选好后弹出确认框。
- 开发者模式…：打开开发者模式的对话框（选文件夹、重新加载、关闭、加载错误）。开着时，“已安装”最上面是开发中的插件的卡片，标着“开发者模式”。

**已安装**：每个插件一张卡片，按片源切换里的顺序。卡片头部一行：

- 左：图标（插件没给图标时，来自仓库的用仓库主人的 GitHub 头像，来自本机的用名称首字和按 `id` 定的颜色）。
- 中：名称和版本；下一行“来自 owner/repo”（点了在浏览器里打开仓库）或“来自本机”，登录了的接着写“· 已登录：<账号名>”。再下面按需要显示一行提示，强调色加圆点：必填设置没填（“填好设置后才能浏览”）、被移出插件列表、新版本要更多权限、加载失败、更新失败的原因，或者检查更新失败；“正在检查…”“已是最新”用次要文字色，不加圆点。
- 右：按需要显示“更新到 <版本>”、“登录”（主按钮）或“退出登录”；然后是“⋯”菜单（检查更新（来自本机的没有）、日志、在访达中显示、卸载…；开发者模式的卡片是日志、在访达中显示、重新加载、开发者模式…、关闭开发者模式）；最后是开关。窗口窄时这些控件排到名称下面一行。

卡片列表上方一行说明“打开的片源会出现在侧栏顶部，可以随时切换。”和检查全部插件更新的“检查更新”。从本机安装正在检查、出错，以及不是在对话框里发起的安装出错时，标题行下面有一行状态，可以关掉。

关掉的插件，卡片除了右边的控件都变淡。打开的插件，头部下面隔一条细线是卡片的正文，和名称左对齐：

- 权限：地球图标加一行字，“可以访问 a.com、b.com”（超过 3 个写“可以访问 a.com、b.com 等 N 个网站”，点了展开全部）、“可以访问任何网站”或“会访问你在设置里填的服务器”。
- 设置：按清单顺序，窗口够宽时两列。`text`、`url`、`password` 是输入框，回车或离开输入框时保存；`password` 遮住内容，旁边有“显示”按钮；`boolean` 是开关、`select` 是下拉菜单，改了马上保存。`url` 不合格时不保存，输入框下面写原因。`help` 写在控件下面，有 `link` 时后面跟“获取”链接。保存失败时控件恢复原来的值，下面写原因。

加载失败的插件也有卡片，正文只有原因，“⋯”菜单里多一项“重新安装”（来自本机的没有），没有开关。被开发者模式的同 `id` 插件顶替的已装插件也有卡片，正文说明这一个暂时不用。

卸载前确认：“卸载 <名称>？插件和它保存的数据会删掉；观看记录和追剧保留，重新安装后接上。”

**发现**：插件索引里的插件，卡片网格（每张至少 260 宽）。上方一行说明“片源插件是别人写的，只装你信任的。”和搜索框；搜索在本地按名称、描述、仓库过滤，边输入边过滤。卡片：图标、名称、“owner”，两行描述，底部是版本和右边的“安装”（正在下载时写“正在下载…”）、“已安装”或“需要更新一集”。点名称在浏览器里打开仓库。索引读不到、正在读、不是最新的时候，网格的位置显示对应的说明和“重试”。

确认框（安装和要更多权限的更新共用）：标题“安装 <名称> <版本>？”或“更新 <名称> 到 <版本>？”；一行来源；先是宿主的提醒（第 11 节末尾那段话，`*`、`{setting:…}` 的额外提示，从本机安装、不在插件列表里、装的是源码的标注），再是权限列表（更新新增的排在前面并标出“新增”），最后才是插件自己写的描述，每段限一两行，免得插件的文字冒充一集的话。窗口小时权限列表滚动，按钮始终看得见。

## 15. 红果插件

红果插件 `hongguo` 在 [giuem/ichiwa-hongguo](https://github.com/giuem/ichiwa-hongguo)，把 [openhongguo](https://github.com/beilunyang/openhongguo) 的 Go SDK 改写成纯 JavaScript（openhongguo 的 npm 包是 WebAssembly，moejs 不支持），许可证沿用 Apache-2.0。

| 一集现在的功能 | 插件里的写法 |
| --- | --- |
| 推荐、真人剧、漫剧 | 三个导航项，各是一个 grid 集合 |
| 排行（内容 → 榜单，含演员榜） | 导航项“排行”：`ranked` 集合，两个筛选行；演员榜的卡片是 `collection`（人物页） |
| 筛选（换体裁后其他行跟着变） | 导航项“筛选”：带筛选行的集合 |
| 搜索、热搜榜 | `search`、`searchHome` |
| 详情、分集、多季、未上线的季 | `media`，含 `seasons` |
| 相关推荐 | `media` 的 `sections`，集合 `related:<id>` |
| 演员主页、参演作品 | 集合 `person:<id>`：`header` 加作品 |
| 弹幕（表情代码转 emoji） | `danmaku`；表情转换在插件里做 |
| 搜索结果补封面、追剧更新集数 | `refresh` |
| 播放地址、CENC 密钥 | `play`；下载、解密、缓存由宿主完成 |
| 匿名设备注册、换设备重试 | 插件内部，设备信息存 `host.storage` |
| 匿名播放受限、限流 | 错误码 `unavailable`、`rateLimited` |

一集以前的版本自带红果，观看记录迁移时归到片源 `hongguo` 名下。插件的媒体、分集、季的 ID 和以前的版本完全一样（都是红果原始的剧集 ID，分集顺序也一样），所以按序号记的分集进度在第一次打开时对上分集 ID，不需要另外迁移；以前的版本留下的频道缓存（`feeds/recommend.json` 等）对到插件的 `channel:recommend`、`channel:live`、`channel:comic`。以前保存的页面不再对应：升级后第一次启动没有片源，装好红果插件后从它的第一页开始（在继续观看或追剧页装的，留在那一页）。迁移前，schema 2 的 `library.db` 另存为 `library.db.schema2-backup`（连同 WAL 里的内容，存成一个文件），退回旧版本时可以换回去。

升级上来的用户有 `hongguo` 的记录、又没装红果插件时，一集在启动时自己弹出红果插件的安装确认框（和别的插件一样列出要访问的网站和风险，确认才装），确认框出现过一次就不再自己弹；当时读不到索引的，索引读到时再弹。用启动链接打开一集时不弹，留给链接要装的插件。索引屏蔽了红果时不弹，引导页说明暂时不能安装。引导页和打不开的记录也都给出安装入口；装了但加载失败的，记录对话框指向“管理片源”。安装仍然要读到索引：索引里没有红果时也能装，但确认框会标出“不在插件列表里”，所以发布前索引最好已经收录红果。
