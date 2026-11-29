import type { Show } from "./types.ts";

export const shows: Show[] = [
  { id: "a", title: "甲" },
  { id: "hidden", title: "藏起来的" },
];

export function title<T extends string>(s: T): T {
  return s;
}
