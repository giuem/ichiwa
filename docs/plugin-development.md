# 写一个片源插件

这份指南带你从零写一个一集的片源插件，在本机调试，最后打包发布。协议的完整规范在 [plugin-design.md](plugin-design.md)，遇到这里没说清的地方以它为准；类型定义在 [sdk/index.d.ts](../sdk/index.d.ts)；一个覆盖全部函数的示例插件在 [internal/plugin/testdata/example](../internal/plugin/testdata/example)。

## 插件是什么

插件是一个文件夹（发布时打成 zip），里面一个 `plugin.json` 和一个 JavaScript 或 TypeScript 入口。一集在沙箱里调用它导出的函数，函数从视频平台取数据，返回 JSON：导航、列表、详情、播放地址。界面由一集按固定模板画，插件只管数据。

插件运行在 [moejs](https://github.com/MoeForge/moejs) 里，不是 Node.js，也不是浏览器：

- 有标准的 `fetch`、`URL`、`URLSearchParams`、`Headers`、`Request`、`Response`、`AbortController`、`TextEncoder`、`TextDecoder`、`atob`、`btoa`、`setTimeout`、`console`，以及一集提供的全局对象 `host`（见下文）。
- 没有 `require`、`process`、文件系统、WebCrypto、WebAssembly。加解密用 `host.crypto`。
- 不能用 `eval`、`new Function` 和动态 `import()`。

## 准备

需要 Go 1.27 或更高版本，用来运行命令行工具 `ichiwa-plugin`：

```sh
go run github.com/giuem/ichiwa/cmd/ichiwa-plugin@latest help
```

下文简写成 `ichiwa-plugin`。也可以 `go install github.com/giuem/ichiwa/cmd/ichiwa-plugin@latest` 装到 `$GOPATH/bin`。

## 第一个插件

新建一个文件夹，放两个文件。

`plugin.json`：

```json
{
  "id": "hello",
  "name": "你好视频",
  "description": "一个最小的插件。",
  "kind": "source",
  "version": "0.1.0",
  "apiVersion": 1,
  "main": "index.js",
  "license": "MIT",
  "permissions": { "network": ["api.example.com", "*.img.example.com"] }
}
```

`index.js`：

```js
/// <reference path="./index.d.ts" />

export function navigation() {
  return { items: [{ id: "home", title: "推荐", icon: "home" }] };
}

export async function collection(req) {
  const res = await fetch(`https://api.example.com/list?page=${req.cursor ?? 1}`);
  if (!res.ok) throw host.error("network", "列表加载失败");
  const data = await res.json();
  return {
    items: data.list.map((v) => ({ kind: "media", id: v.id, title: v.name, image: v.cover })),
    cursor: data.hasMore ? String(Number(req.cursor ?? 1) + 1) : undefined,
  };
}

export async function media(req) {
  const v = await (await fetch(`https://api.example.com/video/${encodeURIComponent(req.id)}`)).json();
  return {
    id: v.id,
    title: v.name,
    image: v.cover,
    description: v.intro,
    episodes: v.episodes.map((e) => ({ id: e.id, title: e.name, duration: e.seconds })),
  };
}

export async function play(req) {
  const p = await (await fetch(`https://api.example.com/play/${encodeURIComponent(req.episodeId)}`)).json();
  return { streams: [{ url: p.url, container: "mp4", codec: "h264", width: p.w, height: p.h }] };
}
```

把 [sdk/index.d.ts](../sdk/index.d.ts) 复制到文件夹里，编辑器就能补全 `host` 和返回值的字段。

检查，再调用试试（TypeScript 写法见下一节）：

```sh
ichiwa-plugin check ./hello
ichiwa-plugin call ./hello navigation
ichiwa-plugin call ./hello collection '{"id":"home"}'
ichiwa-plugin call ./hello media '{"id":"123"}'
ichiwa-plugin call ./hello play '{"mediaId":"123","episodeId":"e1"}'
```

`call` 在和一集相同的沙箱里运行：同样的网络白名单、内存和时间限制。它打印一集实际收到的结果（经过检查和清洗，不合格的项已经丢掉），插件的 `console.log` 和宿主的日志打印在标准错误上。加 `-raw` 看插件返回的原始 JSON。

## 用 TypeScript 写

`main` 可以直接是 `.ts` 文件，不用构建、不用 `tsc`：一集编译时擦掉类型（不做类型检查），`check`、`call`、`pack`、开发者模式和发布 workflow 都直接用源码。报错里的行号就是 `.ts` 文件里的行号。把上面的例子改成 TypeScript：

`plugin.json` 里写 `"main": "index.ts"`，把 [sdk/index.d.ts](../sdk/index.d.ts) 复制成文件夹里的 `ichiwa.d.ts`（入口叫 `index.ts` 时，`./index` 指的是入口自己），`lib/api.ts`：

```ts
import type { Card } from "../ichiwa";

export interface Video {
  id: string;
  name: string;
  cover?: string;
}

export async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(`https://api.example.com${path}`);
  if (!res.ok) throw host.error("network", "加载失败");
  return (await res.json()) as T;
}

export function card(v: Video): Card {
  return { kind: "media", id: v.id, title: v.name, image: v.cover };
}
```

`index.ts`：

```ts
import type { CollectionPage, CollectionRequest, NavItem } from "./ichiwa";
import { getJSON, card, type Video } from "./lib/api"; // 也可以写 "./lib/api.js" 或 "./lib/api.ts"

export function navigation(): { items: NavItem[] } {
  return { items: [{ id: "home", title: "推荐", icon: "home" }] };
}

export async function collection(req: CollectionRequest): Promise<CollectionPage> {
  const page = Number(req.cursor ?? 1);
  const data = await getJSON<{ list: Video[]; hasMore: boolean }>(`/list?page=${page}`);
  return { items: data.list.map(card), cursor: data.hasMore ? String(page + 1) : undefined };
}

// media、play 同上，加上类型即可。
```

- `.ts` 和 `.js` 可以混用。`.ts` 文件导入别的模块时，可以写 `./lib/api.ts`、`./lib/api.js`（先找 `api.ts`，tsc 的写法）或不带扩展名的 `./lib/api`（依次找 `api`、`api.ts`、`api.js`，所以 `./http.client` 能找到 `http.client.ts`）；`.js` 文件只按写的文件名找。
- 和 tsc 不同的两处：不能导入目录（`./lib` 不会找 `lib/index.ts`，写全 `./lib/index.ts`）；只有 `.d.ts` 的模块只能 `import type`，`export * from "./types"`（只有 `types.d.ts`）这样的导入会编译失败，改成 `export type { … } from "./types"`。
- 只用类型的导入会被去掉，和 tsc 一样；`import type` 也行。
- 有运行时语义的 TypeScript 写法不支持，`check` 会报出所在行：`enum`、`const enum`、含值的 `namespace`、构造函数的参数属性（`constructor(private x: T)`）、`import x = require()`、`export =`，以及装饰器、TSX。用对象常量和普通的类字段代替。
- `.d.ts` 不能当 `main`。在编辑器里做类型检查时，`tsconfig.json` 用 `"module": "esnext"`、`"moduleResolution": "bundler"`、`"allowImportingTsExtensions": true`、`"noEmit": true`。

## plugin.json

| 字段 | 说明 |
| --- | --- |
| `id` | 小写字母、数字和 `.` `_` `-`，以字母或数字开头和结尾，不超过 64 个字符。发布后不能改 |
| `name` | 不超过 32 字；`description` 不超过 200 字 |
| `version` | 语义化版本，如 `1.2.0`，和 Release 标签 `v1.2.0` 一致 |
| `apiVersion` | 写 `1` |
| `minAppVersion` | 可选。插件需要的最低一集版本，如 `2026.1201.1`；更旧的一集装不上，会提示更新 |
| `main` | 入口文件，`.js` 或 `.ts` |
| `icon` | 可选，正方形 PNG/JPEG/WebP，至少 128×128 |
| `permissions.network` | 插件能访问的主机，见下面的“网络权限” |
| `requestHeaders` | 可选。一集替插件请求图片和视频时带的请求头，见下面的“图片和视频的请求头” |
| `settings` | 可选。用户在片源管理里填的设置，见下面的“设置” |

### 网络权限

`permissions.network` 有三种写法：

- 精确域名，或 `*.example.com` 表示 example.com 的所有子域（不含 example.com 本身，要的话另写一项）。只能写 ASCII，国际化域名写 punycode（`xn--…`）。不能写 IP（包括 `0x08.0x08.0x08.0x08` 这类变形写法）、`localhost`、端口，也不能写 `*.com` 这样的公共后缀。
- `"*"`：任何公网主机，只能单独写。给聚合类、要按用户输入的地址抓取的插件用；安装时用户会看到“可以访问任何网站”。
- `"{setting:server}"`：用户在设置项 `server`（`type` 必须是 `url`）里填的那台服务器，比如局域网里的媒体服务器。只放行这个地址的协议、主机和端口（没写端口按协议的默认端口），主机可以是 IP、`localhost`、局域网里的名字；设置没填时什么都不放行。安装时用户会看到“会访问你在设置里填的服务器，可以是局域网里的”。

图片、视频、播放列表里的地址也要在这里面，否则一集不显示、不播放。用户安装时会看到这份列表，写得越少越好。

### 图片和视频的请求头

一集替插件下载图片、视频（`mp4` 下载和 `hls` 代理的全部请求）时，不带插件 `fetch` 存下的 Cookie。平台要求 `Referer`、令牌这类请求头时，在 `requestHeaders` 里写：

```json
"requestHeaders": [
  { "hosts": ["*.img.example.com"], "kinds": ["image"], "headers": { "Referer": "https://www.example.com/" } },
  { "hosts": ["{setting:server}"], "headers": { "Authorization": "Bearer {storage:token}", "X-Api-Key": "{setting:apiKey}" } }
]
```

- 最多 16 项。`hosts` 是精确域名、`*.example.com` 或 `{setting:<key>}`，每一项都要在 `permissions.network` 里（写了 `*` 时任何域名都算在里面），不能写 `*`。
- `kinds` 是 `image`、`media` 里的一个或两个，省略时两种都算。
- 请求头只能是 `Referer`、`Origin`、`User-Agent`、`Cookie`、`Authorization` 和 `X-` 开头的。
- 值里的 `{setting:<key>}`、`{storage:<key>}` 在发请求时换成当时的设置值和 `host.storage` 里的值；有占位符没有值时（比如还没存令牌），这个请求头不发。值里带换行的那一项整项不用。
- 一个地址同时符合几项时，按清单里的顺序合并，同名的以后面的为准；`play` 返回的 `Stream.headers` 和它们同时生效，同名的以 `Stream.headers` 为准。
- 跳转到别的主机（或从 https 跳到 http）后不再带这些请求头。
- 更新时新加了带 `Cookie` 或 `Authorization` 的主机，一集会先问用户。

`fetch` 不受 `requestHeaders` 影响：插件自己的请求要带什么就自己写。

### 设置

需要用户填点什么（服务器地址、API 密钥、清晰度偏好）时，在 `settings` 里声明，用户在片源管理里填，插件用 `host.setting(key)` 读：

```json
"settings": [
  { "key": "server", "label": "服务器地址", "type": "url", "placeholder": "http://192.168.1.10:8096", "required": true },
  { "key": "apiKey", "label": "API 密钥", "type": "password", "help": "在服务器的控制台里生成", "link": "https://example.com/docs/api-key" },
  { "key": "quality", "label": "默认清晰度", "type": "select",
    "options": [{ "value": "", "label": "自动" }, { "value": "720", "label": "720P" }] }
]
```

| 字段 | 说明 |
| --- | --- |
| `key` | 字母开头，只用字母、数字和 `_`，不超过 32 个字符，不能重复 |
| `label` | 必需，不超过 16 字 |
| `help` | 可选，控件下面的一句说明，不超过 80 字 |
| `link` | 可选，`https` 地址，显示成 `help` 后面的“获取”链接 |
| `type` | `text`（默认）、`password`、`boolean`、`select`、`url`。不认识的类型、`options` 不合格的 `select` 当作 `text` |
| `placeholder` | 可选，不超过 40 字 |
| `options` | `select` 必需：1 到 32 项 `{ value, label }`，`value` 可以是空串、不能有首尾空格，`label` 不超过 64 字，`value` 和 `label` 都不能重复；不合格时这一项按 `text` 显示 |
| `required` | 可选。必填项没填时，片源不能浏览，一集也不调用插件，页面上显示“填好设置后才能浏览” |

最多 16 项。值都是字符串：`boolean` 是 `"true"` 或 `"false"`；`url` 是 `http` 或 `https` 的绝对地址，可以带端口和路径，不能带用户名密码，末尾的 `/` 会去掉；没填（或填了空串）时 `host.setting` 返回 `undefined`。值存在插件自己的数据里，卸载插件时一起删掉；`password` 只是在界面上遮住，不进系统钥匙串。

用户改了设置，正在进行的调用不受影响，之后的调用读到新值；一集清掉这个片源的页面，从导航的第一项重新加载。设置填得不对（服务器连不上、密钥失效）时，抛 `host.error("setup", "服务器地址不对")`，一集显示原因和“打开设置”。

`ichiwa-plugin call` 用 `-setting key=value` 给设置，可以写多次，和一集一样检查：

```sh
ichiwa-plugin call -setting server=http://192.168.1.10:8096 -setting apiKey=xxx ./nas navigation
```

## 导航和集合

导航项、频道、排行榜、筛选页、搜索结果、演员主页、相关推荐都是“集合”。集合 ID 你自己编，比如 `"channel:recommend"`、`"rank"`、`"person:123"`，一集只会原样传回给 `collection`。

```js
export function collection(req) {
  // req = { id, filters?, cursor? }
}
```

返回一页（字段见 [index.d.ts](../sdk/index.d.ts) 的 `CollectionPage`）。卡片、海报的 `image` 可以写 `{size}`，比如 `https://img.example.com/cover.jpg?w={size}` 或 `https://img.example.com/{size}/cover.jpg`：一集换成图片显示宽度的像素数（已乘屏幕倍数，向上取到 80 的倍数，最大 1600），给能按尺寸出图的图片服务用。不用它时，尽量给 800 像素左右的图。

- `items`：卡片，一页最多 200 张。`kind: "media"` 点开是详情页，`kind: "collection"` 点开是另一个集合（演员主页、片单）。
- `cursor`：还有下一页时给一个字符串，一集翻页时原样传回；不给就是没有了。
- `layout`：`"grid"`（默认）、`"list"`、`"ranked"`（显示名次）。
- `filters`：筛选行，只在第一页（没有 `cursor`）时读取。用户改了某一行，一集带着全部当前选择重新调用 `collection`，你在返回的 `filters` 里给出新的各行和选中值；行之间的依赖（换了体裁，年份跟着变）由你处理。
- `sections`：分区，排在 `items` 前面，只在第一页读取。分区可以直接给 `items`，也可以只给 `collection`，让一集再去取（适合慢的接口）。
- `header`：集合本身的介绍，比如演员主页的头像和简介。
- `error`：筛选行拿到了、列表没拿到时，返回筛选行和 `error: { code: "network", message: "列表暂时取不到" }`，用户还能改筛选或重试。整页都拿不到才抛错。

排行榜就是带“榜单”筛选行、`layout: "ranked"` 的集合。

## 详情和播放

`media({ id })` 返回一部作品：标题、海报、简介、演职人员、各季、全部剧集。`episodes` 必须有，按播放顺序，最多 5000 集；电影和单个视频只有一集。

- 放不了的集写 `lock`：`"vip"`、`"paid"`、`"login"`、`"unavailable"`。一集显示锁，自动连播时跳过。
- 多季作品在 `seasons` 里列出各季（含本季，本季 `current: true`），没上线的季写 `available: false` 和 `note`。
- 相关推荐放在 `sections`，一般只给 `collection`，比如 `"related:123"`。

`play({ mediaId, episodeId, prefer })` 返回播放地址：

```js
return {
  streams: [
    { url, container: "mp4", codec: "h264", width: 1280, height: 720, headers: { Referer: "https://www.example.com/" } },
    { url: hlsUrl, container: "hls", codec: "h264", width: 1920, height: 1080 },
  ],
  expiresAt: Math.floor(Date.now() / 1000) + 3600,
};
```

- `mp4`：一集下载到缓存后播放，有 `encryption: { scheme: "cenc", key }` 时下载完解密。
- `hls`：一集在本机起一个只监听 127.0.0.1 的代理，播放列表、分段、HLS 标准 AES-128 的密钥都经过它，带上你给的 `headers`，同样只能访问白名单里的主机。加密的 HLS 只支持 HLS 自己的 AES-128，不支持 `encryption` 字段。
- 一集先去掉设备放不了的流，再挑短边不超过 `prefer.maxHeight` 里最高的。现在的规则：H.264 都能放；HEVC 只在 `prefer.hevc` 为 true 时（目前只有 macOS）；AV1、VP8、VP9 都不放；Linux 上不放 HLS。`codec` 不写时一集照样试。分辨率相同时按你给的顺序。
- 苹果的播放器只认 `hvc1` 标记的 HEVC MP4，不认 `hev1`。拿不准的话把 H.264 放在前面。
- 请求头不能有 `Host`、`Range`、`Connection`、`Content-Length`、`Transfer-Encoding`。下载媒体时一集不带插件的 Cookie，需要的话写进 `headers`，或者在清单的 `requestHeaders` 里写（同名的以 `headers` 为准）。

## 可选能力

导出对应的函数就有这项能力，不用另外声明：

| 能力 | 函数 | 返回 |
| --- | --- | --- |
| `search` | `search({ query, filters?, cursor? })` | 和 `collection` 一样的一页 |
| `search.suggest` | `suggest({ query })` | `{ items: string[] }`，最多 10 个；需要 `search` |
| `search.home` | `searchHome()` | 一页，一般只有 `sections`（热搜榜等）；需要 `search` |
| `danmaku` | `danmaku({ mediaId, episodeId, cursor? })` | `{ items: [{ id?, text, time }], cursor? }`，一页可以为空，一集翻到 `cursor` 为空 |
| `refresh` | `refresh({ ids })` | `{ items: Card[] }`，按 media ID 批量取卡片，最多 50 个，只返回查到的 |
| `account` | `account()`、`signIn()`、`signOut()`，三个都要导出 | 登录，见下面的“登录” |

没导出的，一集不显示对应的入口。清单里不用声明能力。

## 登录

平台要登录才能看全部内容时，导出 `account`、`signIn`、`signOut` 三个函数。片源管理里出现“登录”和“退出登录”，侧栏片源名称下面显示登录的账号名。账号的凭据由插件自己存在 `host.storage` 里，一集不经手。

```js
export function account() {                 // 现在登录的账号，没登录返回 null
  const name = host.storage.get("name");
  return name ? { id: host.storage.get("uid"), name } : null;   // name ≤ 32 字，可以带 image
}

export async function signIn() {            // 用户点了“登录”，完成后返回账号
  const { code, url } = await (await fetch("https://api.example.com/qr")).json();
  host.signInPrompt({ qr: url, text: "用示例视频 App 扫码登录" });
  for (;;) {
    await new Promise((r) => setTimeout(r, 2000));
    const s = await (await fetch(`https://api.example.com/qr/${code}`)).json();
    if (s.token) {
      host.storage.set("token", s.token);
      host.storage.set("uid", s.uid);
      host.storage.set("name", s.name);
      return { id: s.uid, name: s.name };
    }
    if (s.expired) return signIn();          // 换一个码
  }
}

export function signOut() {                 // 用户点了“退出登录”
  host.storage.delete("token");
  host.storage.delete("name");
}
```

一集在打开片源、登录、退出登录后调用 `account()`，结果缓存起来，直到登录状态再次变化。`signIn` 最多运行 5 分钟，期间一集显示登录窗口，用户点“取消”时这次调用被中断。只有 `signIn` 里能用下面四个 API，别处调用会抛错：

- `host.signInPrompt({ qr, text })`：登录窗口显示二维码（`qr` 是要编码的文本，不超过 1024 字节）和一句说明（不超过 80 字，换行和看不见的字符会被去掉）。可以多次调用来换码。
- `host.webSignIn({ url, cookiesOf, until, userAgent? })`：在一集自己的窗口里打开平台的登录页（`url` 必须是 `https`，主机在 `permissions.network` 内）。这个窗口的网页数据和别处隔离，关掉就丢弃；登录页可以跳转到别的网站，也可以开新窗口。`until` 列出的 Cookie 全都有了以后，窗口关闭，返回 `{ cookie }`：请求 `cookiesOf`（也要在 `permissions.network` 内）时会带的 `Cookie` 头。用户关掉窗口时抛 `name` 为 `"AbortError"` 的错误，这次登录算取消：接住它也没用，1 秒后调用被中断。
- `host.waitForRedirect({ port, path? })`：在 `127.0.0.1:<port>` 上等一次跳转（OAuth 的回调），返回跳转地址的查询参数。`port` 在 1024 到 65535 之间，本机已经有程序在用时抛错；同时只能等一个；收到一次请求或 `signIn` 结束时关闭监听。
- `host.openURL(url)`：在用户的浏览器里打开 `https` 网页，比如授权页，主机要在 `permissions.network` 内。先调用 `waitForRedirect`（不用 `await`），再 `openURL`。授权地址里带一个随机的 `state`（`host.crypto.uuid()`），跳转回来时比对，不一样就当作失败：本机别的程序也能往这个端口发请求。

`openURL`、`waitForRedirect` 一次 `signIn` 各最多 8 次。

登录后才能请求的数据，在请求时带上存着的令牌；令牌失效或者没登录时抛 `host.error("signIn", "登录后才能看")`，一集显示原因和“登录”按钮，登录后重新调用。需要登录才能看的集写 `lock: "login"`，用户点了会提示登录，登录后一集重新调用 `media`。图片和视频要带登录的 Cookie 或令牌时，用 `requestHeaders` 里的 `{storage:<key>}`。

用 `ichiwa-plugin call` 调试时加 `-storage <文件>`，登录状态就能留到下一次调用：

```sh
ichiwa-plugin call -storage s.json ./hello signIn    # 二维码和说明打印在终端里
ichiwa-plugin call -storage s.json ./hello account
```

命令行里 `host.openURL` 只打印网址，`host.webSignIn` 不能用，网页登录要在一集的开发者模式里试。

## 宿主 API：host

```js
host.storage.get("deviceId");              // 持久保存，总量 64 KiB，超出时 set 抛错
host.storage.set("deviceId", id);
host.cache.set("token", t, 600);           // 内存缓存，一集退出就没了，总量 4 MiB、单项 256 KiB、最多 4096 项
host.cache.add("lock", id, 5);             // 键不存在或已过期才写，原子操作，写了返回 true：用来加锁
host.crypto.md5("abc");                    // 也有 sha1、sha256、hmac
host.crypto.aes({ mode: "cbc", key, iv, data, decrypt: true });   // ecb、cbc、ctr、gcm
host.crypto.rsa({ publicKey: pem, data, padding: "oaep-sha256" }); // 公钥加密，公钥最多 16384 位
host.crypto.randomBytes(16); host.crypto.uuid();
host.encoding.base64(bytes); host.encoding.fromBase64(s);         // 也有 hex、utf8、gunzip、inflate
host.device();                              // { platform, appVersion, locale }
host.setting("server");                     // 用户填的设置，没填时 undefined，见上面的“设置”
throw host.error("rateLimited", "请求太频繁", { retryAfter: 60 });
```

`Bytes` 参数可以是字符串（按 UTF-8）或 `Uint8Array`，返回的字节都是 `Uint8Array`。完整签名见 [index.d.ts](../sdk/index.d.ts)。

**每次调用都是一个新的运行时**，调用结束就销毁，全局变量留不到下一次。要跨调用保存的东西放 `host.storage`（设备号、长期令牌）或 `host.cache`（短期令牌、接口结果）。

同一个插件的多个调用会**同时**运行，各是各的运行时，只共享 `host.storage` 和 `host.cache`。调用返回、出错或被取消后，还没完成的请求、定时器和 `finally` 都不会再执行，所以锁和“进行中”这类标记一定要带过期时间。在调用之间加锁用 `host.cache.add`：

```js
const token = host.crypto.uuid();
if (host.cache.add("register-lock", token, 5)) {
  // 拿到了锁；耗时长就定期 host.cache.set 续期，做完 host.cache.delete
} else {
  // 别的调用正在注册：等一会儿再读结果
}
```

`ichiwa-plugin call` 默认每次都从空的缓存开始；加 `-cache <文件>` 可以让 `host.cache` 在多次调用之间保留，复现这类跨调用的行为。

## 网络

- `fetch` 只能访问 `permissions.network` 里的主机，每次跳转都重新检查，最多 10 跳；跳到别的主机、或从 https 跳到 http 时去掉 `Authorization` 和 `Cookie`。
- 连接时一集检查域名解析出的 IP：本机（包括本机的公网地址和它所在的 IPv6 网段）、局域网、链路本地、CGNAT、组播等地址一律拒绝，域名在白名单里也不行，写了 `*` 也一样。插件的请求不走系统代理。
- 例外是 `{setting:<key>}`：用户填的那台服务器（只限它的协议、主机和端口）可以在本机或局域网里。链路本地和云服务的元数据地址（`169.254.169.254` 这类）任何时候都拒绝。从这台服务器跳转到别的地址时，按上面的普通规则检查。
- 每个插件有自己的 Cookie，只在内存里：响应的 `Set-Cookie` 会保存，之后的请求自动带上。请求自己写了 `Cookie` 头时（值为空也算），一集不再附加保存的，也不发出空的 `Cookie` 头；跳转后也一样。想不带任何 Cookie 发请求，就写 `Cookie: ""`。
- 一次调用最多同时有 16 个请求在路上，多的排队；一共最多发 256 个请求（跳转也算），之后的 `fetch` 直接失败。
- 被拒绝的请求在插件日志里有一行说明。

## 出错

用 `throw host.error(code, message)` 告诉一集需要区别对待的情况：

| code | 什么时候用 |
| --- | --- |
| `unavailable` | 这集或这部作品放不了：下架、锁定、地区限制、匿名用户受限 |
| `rateLimited` | 被平台限流；带上 `retryAfter`（秒），一集倒计时后才允许重试 |
| `notFound` | ID 不存在 |
| `network` | 连不上平台 |
| `setup` | 设置没填或填得不对：服务器地址错了、密钥失效。一集显示原因和“打开设置” |
| `signIn` | 要先登录。一集显示原因和“登录”按钮，登录后重新调用；没有 `account` 能力的插件按 `plugin` 处理 |
| `plugin` | 其他错误 |

`message` 会显示给用户，写一句普通人看得懂的话，不超过 120 字。抛出的其他异常（包括带 `code` 属性的普通 `Error`）一律算 `plugin`，异常的堆栈记进插件日志。`fetch` 因为网络断了失败、你又没接住时，一集按 `network` 处理；超时、用户离开页面由一集自己判断，不用报告。

## 一集怎么检查返回值

一集对数据很宽容，丢掉坏的、留下好的，所以抓取类插件不用为个别脏数据整页报错：

- 顶层不是对象、缺必需字段（比如 `media` 没有 `episodes`）：这次调用失败。
- 列表里某一项不合格（不是对象、缺 `id` 或 `title`）：丢掉这一项。同一列表里 `id` 重复的只留第一个。
- 可选字段不合格（类型不对、URL 不在白名单、负数）：丢掉这个字段。
- `id` 给了数字会转成字符串；不认识的字段和枚举值忽略；超长的字符串截断。
- 每次调用最多返回 4 MiB 的 JSON。

用 `ichiwa-plugin call` 看到的就是检查后的结果，和 `-raw` 的输出对比，就知道哪些被丢掉了。

## 限制

| 项 | 限制 |
| --- | --- |
| 每次调用的内存 | 64 MiB，超过时调用被中断 |
| 每次调用的时间 | 15 秒；`media` 和 `play` 30 秒，`signIn` 5 分钟 |
| 同一插件同时运行的调用 | 4 个，其余排队 |
| 返回的 JSON | 4 MiB |
| `host.cache` | 总量 4 MiB（每项另计 64 字节），单项 256 KiB，最多 4096 项；满了先丢最早写入的 |
| 插件包 | zip 不超过 8 MiB，解压后不超过 32 MiB；路径不能有 `..`、反斜杠、控制字符、符号链接，只差大小写的文件名算冲突 |
| 导入 | 只能用 `./`、`../` 相对导入包里的文件 |
| 代码 | 包里的 `.js`、`.mjs`、`.ts`、`.mts` 总共不超过 4 MiB；太长的表达式（比如几十万项的 `a || b || …`）检查不了 |
| 清单 | `name` 32 字，`description` 200 字，`license` 64 字，`permissions.network` 最多 64 项，`requestHeaders` 最多 16 项（请求头的值 512 字节），`settings` 最多 16 项（`label` 16 字、`help` 80 字、`placeholder` 40 字，选项的 `label` 64 字）；文字里的换行和看不见的字符会被去掉 |
| 设置的值 | 每个 2048 字节，一个插件的全部设置共 64 KiB |
| 图标 | PNG、JPEG 或 WebP，正方形，边长 128–4096，不超过 1 MiB |

要用 npm 包，先用打包工具打成一个文件，比如（`src/index.ts` 也一样）：

```sh
npx esbuild src/index.js --bundle --format=esm --platform=neutral --target=es2022 --outfile=index.js
```

不用 npm 包的 TypeScript 插件不用打包。

文件夹里以 `.` 开头的文件和 `node_modules` 不算插件的一部分，`pack` 也不会打进去。

## 在一集里调试

1. 运行一集，点侧栏顶部的片源名称，选“管理片源…”，在“开发者模式”里点“选择文件夹…”，选插件文件夹。
2. 一集加载插件并切换过去。之后文件一变就自动重新加载；改坏了会提示，仍用上一次能用的代码。
3. 片源页上这个插件的“日志”实时显示 `console.log` 和一集记下的每次调用、耗时、被拒绝的请求和错误。
4. 片源菜单里可以切回别的片源；片源页上可以重新加载，或者关闭开发者模式。开发中的插件和装好的同 `id` 插件同时存在时，用开发中的。

一集记住加载过的文件夹，下次启动自动加载。也可以用环境变量 `ICHIWA_PLUGIN_DIR=<文件夹>` 启动一集，直接加载并切换到那个插件。

## 从本机安装测试

开发者模式跟着文件夹走；要试插件装好以后的样子（安装确认框、权限、更新时要不要再问），或者把插件发给别人试，用“从本机安装”：

1. 在“管理片源…”的“添加片源”里点“从文件夹安装…”选插件文件夹，或者先 `ichiwa-plugin pack` 打出 `plugin.zip`，再点“从 zip 安装…”。
2. 一集按安装 `plugin.zip` 的同一套规则检查（文件夹按 `pack` 的规则打包：不能有符号链接，以 `.` 开头的文件和 `node_modules` 不算，大小限制和 `plugin.zip` 一样），然后弹出确认框，标着“从本机安装，没有经过插件列表核对”。
3. 装好的是一份拷贝，之后文件夹改了也不影响；片源管理里写“来自本机”，不检查更新。改了以后再从本机装一次就是更新，要访问的网站变多时一样先问。

`id` 已经在插件列表里、或者已经装了来自某个仓库的同一 `id` 时装不上（“已有同名的插件来自 <repo>”）；先卸载那个才行。反过来，从本机装的卸载后，可以装来自仓库的同一 `id`。

## 打包和发布

```sh
ichiwa-plugin pack ./hello -o plugin.zip
```

`pack` 先做和 `check` 一样的检查，再打包。发布时：

1. 把插件放在公开的 GitHub 仓库，加上 topic `ichiwa-plugin`。
2. 在仓库里加上 `.github/workflows/release.yml`：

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

   插件要先构建时，在 `uses:` 下面加上 `with:`，填 `node-version: "22"` 和 `build: npm ci && npm run build`；插件不在仓库根目录时填 `directory`。要固定一集的版本，把 `@main` 和 `ichiwa-ref` 一起改成同一个标签或提交。
3. 改好 `plugin.json` 的 `version`，打标签 `v<version>` 并推送（`git tag v1.2.0 && git push origin v1.2.0`）。workflow 检查、打包，核对标签和 `version`，发布 Release，附上 `plugin.zip` 和 `SHA256SUMS`。

插件列表每天 04:00 UTC 更新一次，通过检查的插件会出现在[官网的插件页](https://ichiwa.giuem.com/plugins.html)和一集的“管理片源…”里。列表只决定插件出不出现在里面：已经装了的，一集直接看仓库的最新 Release 检查更新，发布以后不用等列表更新。一集的用户也可以直接填仓库 `owner/repo` 安装不在列表里的插件，确认框会标出“不在插件列表里”。这样的仓库还没有 Release，或者最新的 Release 没有 `plugin.zip` 时，一集装默认分支最新提交的源码：仓库根目录要有 `plugin.json`，要先构建的插件就装不上。之后一集按提交检查更新，`version` 变大才算新版本。

- 第一次收录时，插件的 `id` 和仓库绑定，之后这个 `id` 只收这个仓库的发布。
- 更新要多访问别的网站时，一集会先问用户；`permissions.network` 没有增加的更新会自动装上。从具体的主机变成 `*`、新加 `{setting:…}`、新加 `requestHeaders` 里带 `Cookie` 或 `Authorization` 的主机，都算增加。

## 发布前检查

- [ ] `ichiwa-plugin check` 通过。
- [ ] 每个函数都用 `ichiwa-plugin call` 试过，包括翻页、筛选、出错的情况。
- [ ] `permissions.network` 只有必须的主机，图片和视频的主机也在里面。
- [ ] 用到某个版本的一集才有的功能时写了 `minAppVersion`。
- [ ] 平台限流、内容下架时抛了对应的 `host.error`，`message` 是用户看得懂的话。
- [ ] 没有在全局变量里存跨调用的状态。
- [ ] `version` 改了，和标签一致。
