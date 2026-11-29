// 用户服务器：地址来自设置；collection 按 id 去取，或者返回设置的值。
export function navigation() { return { items: [{ id: "home", title: "首页" }] }; }
export function media() { return {}; }
export function play(req) {
  return { streams: [{ url: host.setting("server") + "/v.mp4", container: "mp4", headers: { "X-Stream": "1" } }] };
}
export function search() { return { items: [] }; }
export async function collection(req) {
  if (req.id === "settings") {
    const out = {};
    for (const k of ["server", "key", "hd", "quality", "nope"]) out[k] = host.setting(k) ?? null;
    return { title: JSON.stringify(out), items: [] };
  }
  if (req.id === "setup") throw host.error("setup", "服务器地址不对");
  if (req.id === "token") { host.storage.set("token", req.filters.token); return { title: "ok", items: [] }; }
  if (req.id === "cover") {
    return { title: "cover", items: [{ kind: "media", id: "1", title: "一", image: host.setting("server") + "/img/{size}.jpg" }] };
  }
  const res = await fetch(req.id);
  return { title: await res.text(), items: [] };
}
