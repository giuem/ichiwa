import type { Card, Show } from "./types";

export function cardOf(s: Show): Card {
  return { kind: "media", id: s.id, title: s.title satisfies string };
}
