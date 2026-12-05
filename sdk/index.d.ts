// 一集（Ichiwa）片源插件协议的类型定义，协议大版本 1。
// 规范见 https://github.com/giuem/ichiwa/blob/main/docs/plugin-design.md ，
// 上手指南见 docs/plugin-development.md。
//
// 用法：把这个文件放进插件目录，在 index.js 或 index.ts 顶部写
//   /// <reference path="./index.d.ts" />
// 或者在 jsconfig.json / tsconfig.json 里引用它，编辑器就能补全和检查。
// 用 TypeScript 写时把它存成 ichiwa.d.ts（入口叫 index.ts 时，"./index" 指的是入口自己），
// 直接导入类型（一集编译时擦掉类型，不用构建）：
//   import type { CollectionRequest, CollectionPage } from "./ichiwa";
//   export async function collection(req: CollectionRequest): Promise<CollectionPage> { ... }
// 用 JavaScript 写时用 JSDoc 标注类型，例如：
//   /** @param {import("./index").CollectionRequest} req @returns {Promise<import("./index").CollectionPage>} */
//   export async function collection(req) { ... }

// ---------- 清单 plugin.json（第 4 节） ----------

export interface Manifest {
  /** ^[a-z0-9](?:[a-z0-9._-]{0,62}[a-z0-9])?$：不能以 . - _ 结尾，安装后不能变 */
  id: string;
  /** 不超过 32 字 */
  name: string;
  /** 不超过 200 字 */
  description?: string;
  kind: "source";
  /** 语义化版本，和 Release 标签 v<version> 一致 */
  version: string;
  apiVersion: 1;
  /** 插件需要的最低一集版本，格式 YYYY.MDD.N；更旧的一集拒绝安装 */
  minAppVersion?: string;
  /** 入口 ES module：JavaScript（.js、.mjs）或 TypeScript（.ts、.mts，不能是 .d.ts），如 "index.js"、"index.ts" */
  main: string;
  /** 正方形 PNG/JPEG/WebP，至少 128×128 */
  icon?: string;
  license?: string;
  homepage?: string;
  permissions?: {
    /**
     * 插件能访问的主机，最多 64 项，三种写法：
     * - 精确域名，或 "*.example.com"（不含 example.com 本身）。不能写 IP、localhost、端口；
     * - "*"：任何公网主机，只能单独写；
     * - "{setting:<key>}"：用户在设置项 <key>（type 必须是 url）里填的那台服务器，
     *   只放行它的协议、主机和端口，可以在局域网里。
     */
    network?: string[];
  };
  /** 宿主请求图片和媒体时附带的请求头，最多 16 项；同一个主机符合几项时按顺序合并，后面的为准 */
  requestHeaders?: RequestHeaderRule[];
  /** 用户在片源管理里填的设置，最多 16 项；插件用 host.setting(key) 读 */
  settings?: Setting[];
  // 能力不在清单里声明：宿主按导出的函数判断（见 Plugin）。
}

export interface RequestHeaderRule {
  /** 精确域名、"*.example.com" 或 "{setting:<key>}"，每一项都必须在 permissions.network 内；不能写 "*" */
  hosts: string[];
  /** 省略时两种都算。media 是 mp4 下载和 hls 代理的全部请求 */
  kinds?: ("image" | "media")[];
  /**
   * 只允许 Referer、Origin、User-Agent、Cookie、Authorization 和 X- 开头的。
   * 值里的 {setting:<key>}、{storage:<key>} 在发请求时换成当时的设置值、host.storage 值；
   * 有占位符没有值时这个请求头不发。跳转到别的主机时不带。值里带换行的整项丢弃
   */
  headers: Record<string, string>;
}

export interface Setting {
  /** ^[a-zA-Z][a-zA-Z0-9_]{0,31}$，不能重复 */
  key: string;
  /** 必需，≤ 16 字 */
  label: string;
  /** 控件下面的一句说明，≤ 80 字 */
  help?: string;
  /** https 地址，显示成 help 后面的“获取”链接 */
  link?: string;
  /** 默认 text。不认识的类型、options 不合格的 select 按 text 处理 */
  type?: "text" | "password" | "boolean" | "select" | "url";
  /** ≤ 40 字 */
  placeholder?: string;
  /**
   * select 必需：1 到 32 项，value 和 label 都不能重复。value 可以是空串（选它等于没填），
   * 不能有首尾空白；label ≤ 64 字
   */
  options?: { value: string; label: string }[];
  /** 必填项没填时，片源不能浏览，宿主也不调用插件 */
  required?: boolean;
}

/** 插件导出了对应的函数就有这个能力；account 要 account、signIn、signOut 三个都导出 */
export type Capability = "search" | "search.suggest" | "search.home" | "danmaku" | "refresh" | "account";

// ---------- 数据模型（第 6 节） ----------
// 可选字段省略或给 null 都行；字符串首尾空白会被去掉；URL 必须是 http/https，
// 主机在 permissions.network 内，否则这个字段被丢掉。
// 图片地址里可以写 {size}（如 "https://img.example.com/c.jpg?w={size}"），宿主换成图片显示宽度的
// 像素数（乘屏幕倍数，向上取到 80 的倍数，最大 1600）。

export type Shape = "portrait" | "landscape" | "square" | "circle";

export interface Card {
  /** media 打开详情页；collection 打开集合页（演员主页、片单） */
  kind: "media" | "collection";
  /** ≤ 1024 字节；给数字会转成字符串 */
  id: string;
  title: string;
  subtitle?: string;
  image?: string;
  /** 默认 portrait；人用 circle */
  shape?: Shape;
  /** 最多 2 个，每个 ≤ 8 字 */
  badges?: string[];
  /** ≤ 24 字 */
  note?: string;
}

export type Icon =
  | "home" | "fire" | "star" | "sparkles" | "trophy" | "filter" | "film" | "tv"
  | "drama" | "anime" | "music" | "news" | "sport" | "kids" | "calendar" | "grid";

export interface NavItem {
  /** 集合 ID */
  id: string;
  /** ≤ 8 字 */
  title: string;
  icon?: Icon;
}

export interface CollectionRequest {
  id: string;
  /** 用户选的筛选项；首次打开为空 */
  filters?: Record<string, string>;
  /** 翻页时原样传回上一页的 cursor */
  cursor?: string;
}

export interface CollectionPage {
  title?: string;
  header?: Header;
  /** 只在第一页（没有 cursor）时读取 */
  filters?: FilterRow[];
  /** 默认 grid；ranked 显示名次 */
  layout?: "grid" | "list" | "ranked";
  /** 只在第一页读取，排在 items 前面 */
  sections?: Section[];
  /** 一页最多 200 张 */
  items?: Card[];
  /** 为空表示没有下一页；≤ 4096 字节 */
  cursor?: string;
  /** 列表部分失败：筛选行、介绍头、分区照常显示，列表处显示错误和重试 */
  error?: PageError;
}

export interface PageError {
  code: ErrorCode;
  message?: string;
  /** 秒 */
  retryAfter?: number;
}

export interface Header {
  title: string;
  image?: string;
  shape?: Shape;
  description?: string;
  meta?: Meta[];
}

export interface Meta {
  label?: string;
  value: string;
}

export interface FilterRow {
  key: string;
  title: string;
  /** 第一项通常是“全部”，value 为 ""；省略 value 也按 "" 处理 */
  options: { value?: string; title: string }[];
  /** 当前选中的 value */
  value: string;
}

export interface Section {
  title: string;
  /** 默认 row：横向一行 */
  layout?: "row" | "grid" | "ranked";
  items?: Card[];
  /** 不给 items 时，宿主用这个集合 ID 再调用 collection 取第一页 */
  collection?: string;
  /** “查看全部”打开的集合 ID */
  more?: string;
}

export interface Media {
  id: string;
  title: string;
  /** 竖版海报 */
  image?: string;
  /** 横版背景图 */
  backdrop?: string;
  description?: string;
  badges?: string[];
  meta?: Meta[];
  tags?: string[];
  /** 演职人员，kind 一般是 collection */
  people?: Card[];
  /** 默认 landscape；各集可以单独覆盖 */
  aspect?: "portrait" | "landscape";
  /** 同一部作品的各季，含本季 */
  seasons?: Season[];
  /** 本季全部剧集，按播放顺序；最多 5000 */
  episodes: Episode[];
  /** 相关推荐等，一般给 collection 让宿主延后加载 */
  sections?: Section[];
}

export interface Season {
  /** 这一季的媒体 ID */
  id: string;
  /** 选季按钮上的短名，如“第二季” */
  title: string;
  /** 这一季作品的完整名称 */
  name?: string;
  image?: string;
  current?: boolean;
  /** 已上线；默认 true */
  available?: boolean;
  /** 未上线时显示，如“12 月 1 日上线” */
  note?: string;
}

export interface Episode {
  id: string;
  /** 省略时显示“第 N 集” */
  title?: string;
  /** 秒 */
  duration?: number;
  image?: string;
  badges?: string[];
  aspect?: "portrait" | "landscape";
  /** 省略或 null 表示能播；不认识的值、不是字符串的值按 unavailable 处理 */
  lock?: "login" | "vip" | "paid" | "unavailable" | null;
}

export interface SearchRequest {
  query: string;
  filters?: Record<string, string>;
  cursor?: string;
}

export interface DanmakuRequest {
  mediaId: string;
  episodeId: string;
  cursor?: string;
}

export interface DanmakuPage {
  /** 按 time（秒）排序 */
  items: { id?: string; text: string; time: number }[];
  /** 一页可以为空；宿主继续翻到 cursor 为空 */
  cursor?: string;
}

// ---------- 播放（第 7 节） ----------

export interface PlayRequest {
  mediaId: string;
  episodeId: string;
  prefer: {
    /** 宿主想要的最高分辨率（按短边），目前 1080 */
    maxHeight: number;
    /** 这台设备能硬解 HEVC */
    hevc: boolean;
  };
}

export interface Playback {
  /** 插件按自己的偏好排序；宿主去掉设备放不了的，再按分辨率挑 */
  streams: Stream[];
  /** Unix 秒；过期后宿主重新调用 play */
  expiresAt?: number;
}

export interface Stream {
  url: string;
  /** 同一内容的备用地址，主地址失败时依次尝试 */
  backupUrls?: string[];
  container: "mp4" | "hls";
  /** 请求媒体时附带，和清单 requestHeaders 里 kinds 含 media 的同时生效，同名的以这里为准；不允许 Host、Range、Connection、Content-Length、Transfer-Encoding */
  headers?: Record<string, string>;
  /** "h264"、"hevc"、"av1"…… */
  codec?: string;
  width?: number;
  height?: number;
  /** bit/s */
  bitrate?: number;
  /** 不合格的流整路丢弃，不会当作未加密播放 */
  encryption?: {
    /** MP4 通用加密，AES-128-CTR */
    scheme: "cenc";
    /** 32 位十六进制 */
    key: string;
  };
}

// ---------- 导出函数（第 5、6 节） ----------
// 每个函数接收一个 JSON 对象，返回一个 JSON 对象或它的 Promise。

export interface Plugin {
  navigation(): Result<{ items: NavItem[] }>;
  collection(req: CollectionRequest): Result<CollectionPage>;
  media(req: { id: string }): Result<Media>;
  play(req: PlayRequest): Result<Playback>;
  /** 导出了就有 search 能力 */
  search?(req: SearchRequest): Result<CollectionPage>;
  /** 导出了就有 search.home 能力，需要 search */
  searchHome?(): Result<CollectionPage>;
  /** 导出了就有 search.suggest 能力，需要 search；最多 10 个 */
  suggest?(req: { query: string }): Result<{ items: string[] }>;
  /** 导出了就有 danmaku 能力 */
  danmaku?(req: DanmakuRequest): Result<DanmakuPage>;
  /** 导出了就有 refresh 能力；最多 50 个 ID，只返回查到的 */
  refresh?(req: { ids: string[] }): Result<{ items: Card[] }>;
  /**
   * account、signIn、signOut 三个都导出才有 account 能力（登录，第 8 节“登录”）。
   * 现在登录的账号，没登录返回 null；宿主在启用片源、登录、退出登录后调用，结果缓存到下次登录状态变化
   */
  account?(): Result<Account | null>;
  /**
   * 用户点了“登录”：完成登录后返回账号。超时 5 分钟，期间宿主显示登录窗口，用户点“取消”时宿主中断这次调用。
   * 只有这里能用 host.signInPrompt、host.webSignIn、host.waitForRedirect、host.openURL。凭据存在 host.storage 里
   */
  signIn?(): Result<Account>;
  /** 用户点了“退出登录”：清掉自己存的凭据 */
  signOut?(): Result<void>;
}

export interface Account {
  id: string;
  /** ≤ 32 字 */
  name: string;
  image?: string;
}

export type Result<T> = T | Promise<T>;

// ---------- 错误（第 10 节） ----------

/**
 * setup：设置没填或填得不对（服务器地址错了、密钥失效），宿主显示原因和“打开设置”。
 * signIn：这次请求要先登录，宿主显示原因和“登录”按钮，登录后重新调用；没有 account 能力的插件按 plugin 处理
 */
export type ErrorCode = "unavailable" | "rateLimited" | "notFound" | "network" | "setup" | "signIn" | "plugin";

// ---------- 宿主 API（第 8 节） ----------

export type Bytes = string | Uint8Array;

export interface Host {
  /** 持久化，按插件隔离，总量 64 KiB（键和值的字节数之和）；存设备号、令牌 */
  storage: {
    get(key: string): string | undefined;
    /** 超出总量时抛错 */
    set(key: string, value: string): void;
    delete(key: string): void;
  };
  /** 内存，按插件隔离，一集退出即清空；总量 4 MiB（每项另计 64 字节），单项 256 KiB，最多 4096 项，满了先丢最早写入的 */
  cache: {
    get(key: string): string | undefined;
    set(key: string, value: string, ttlSeconds?: number): void;
    /** 键不存在或已过期才写入，原子操作；写了返回 true。用来在同时运行的调用之间加锁，锁要带过期时间 */
    add(key: string, value: string, ttlSeconds?: number): boolean;
    delete(key: string): void;
  };
  crypto: {
    /** 十六进制 */
    md5(data: Bytes): string;
    sha1(data: Bytes): string;
    sha256(data: Bytes): string;
    hmac(alg: "md5" | "sha1" | "sha256", key: Bytes, data: Bytes): string;
    /** ecb、cbc 默认 pkcs7 填充；ctr、gcm 不填充；gcm 的密文末尾带 16 字节标签 */
    aes(o: {
      mode: "ecb" | "cbc" | "ctr" | "gcm";
      key: Bytes;
      iv?: Bytes;
      data: Bytes;
      decrypt?: boolean;
      padding?: "pkcs7" | "none";
      aad?: Bytes;
    }): Uint8Array;
    /** publicKey：PEM（PKIX 或 PKCS #1），或不带头尾的 base64 DER */
    rsa(o: { publicKey: string; data: Bytes; padding: "pkcs1" | "oaep-sha1" | "oaep-sha256" }): Uint8Array;
    /** n ≤ 1024 */
    randomBytes(n: number): Uint8Array;
    /** v4 */
    uuid(): string;
  };
  encoding: {
    hex(b: Bytes): string;
    fromHex(s: string): Uint8Array;
    base64(b: Bytes): string;
    /** 也接受 URL 安全的写法，有无填充都行 */
    fromBase64(s: string): Uint8Array;
    utf8(s: string): Uint8Array;
    fromUtf8(b: Uint8Array): string;
    /** 结果 ≤ 4 MiB */
    gunzip(b: Bytes): Uint8Array;
    /** zlib；raw 为 true 时是不带头的 deflate。结果 ≤ 4 MiB */
    inflate(b: Bytes, raw?: boolean): Uint8Array;
  };
  device(): { platform: "macos" | "windows" | "linux" | "ios" | "tvos"; appVersion: string; locale: string };
  /** throw host.error("rateLimited", "请求太频繁", { retryAfter: 60 }) */
  error(code: ErrorCode, message?: string, extra?: { retryAfter?: number }): Error;
  /**
   * 用户填的设置（清单 settings）。值都是字符串，boolean 是 "true" 或 "false"，
   * url 去掉了末尾的 "/"；没填、或者清单里没有这个 key 时返回 undefined
   */
  setting(key: string): string | undefined;

  // 以下只在 signIn 调用里可用，别处调用抛错（第 8 节“登录”）。

  /**
   * 在用户的浏览器里打开 https 网页，比如 OAuth 的授权页。主机必须在 permissions.network 内
   * （写了 "*" 时也不能是 IP、localhost、.local 这类本机和局域网的名字）；一次 signIn 最多 8 次
   */
  openURL(url: string): void;
  /**
   * 让登录窗口显示二维码（qr 是要编码的文本，≤ 1024 字节）和一句说明（≤ 80 字；换行、控制字符和双向控制字符会被去掉）。
   * 可以多次调用来换码；插件自己轮询平台的扫码状态
   */
  signInPrompt(o: { qr?: string; text?: string }): void;
  /**
   * 在一集自己的窗口里打开登录页（url 必须是 https，主机在 permissions.network 内，写了 "*" 时规则同 openURL）。
   * 窗口的网页数据和别处隔离，关闭后丢弃；页面可以跳转到任何 http/https 网页、打开同一会话的新窗口。until 列出的 Cookie（1 到 16 个）全部出现后窗口关闭，返回请求 cookiesOf（必须在 permissions.network 内）
   * 时会带的 Cookie 头。用户关掉窗口时以 name 为 "AbortError" 的错误拒绝，这次登录算取消（插件接住了也一样，1 秒后中断）。
   * 同时只能开一个
   */
  webSignIn(o: { url: string; cookiesOf: string; until: string[]; userAgent?: string }): Promise<{ cookie: string }>;
  /**
   * 在 127.0.0.1:<port> 上等一次跳转（path 不同的请求回 404），返回跳转地址的查询参数（每个参数取第一个值）。
   * port 在 1024 到 65535 之间；本机已经有程序在这个端口上（127.0.0.1 或 ::1）时抛错。同时只能等一个，一次 signIn 最多 8 次；
   * 等到一次请求或 signIn 结束就关闭监听。先调用它，再用 openURL 打开授权页；返回的 state 要和发出去的比对
   */
  waitForRedirect(o: { port: number; path?: string }): Promise<Record<string, string>>;
}

declare global {
  const host: Host;
}
