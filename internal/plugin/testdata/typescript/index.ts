// TypeScript 写的插件：类型在编译时擦掉，不用构建。
import type { Show } from "./lib/types";
import { shows, title } from "./lib/catalog"; // 不写扩展名：catalog.ts
import { cardOf } from "./lib/card.js"; // 写 .js：card.ts，和 tsc 的写法一样
import { plain } from "./lib/plain.js"; // JavaScript 模块

interface Page<T> {
  items: T[];
  title?: string;
}

export function navigation(): { items: { id: string; title: string }[] } {
  return { items: [{ id: "home", title: title("首页") }] };
}

export function collection(req: { id: string }): Page<ReturnType<typeof cardOf>> {
  if (req.id === "throw") {
    // 报错的行号是 TypeScript 源码里的行号（第 19 行）。
    throw new Error("出错了");
  }
  const list = shows.filter((s: Show) => s.id !== "hidden") as Show[];
  return { title: plain(), items: list.map(cardOf) };
}

export function media(req: { id: string }) {
  const s = shows.find((x) => x.id === req.id)!;
  return { id: s.id, title: s.title, episodes: [{ id: "1", title: "第1集" }] };
}

export function play() {
  return { streams: [] };
}

export function search(req: { query: string }) {
  return { items: shows.filter((s) => s.title.includes(req.query)).map(cardOf) };
}
