const tryIt = (f) => { try { f(); return "ok"; } catch (e) { return String(e.message || e); } };

export function navigation() { return { items: [{ id: "home", title: "首页" }] }; }

export function collection(req) {
  if (req.id === "needLogin") throw host.error("signIn", "登录后才能看");
  if (req.id === "misuse") {
    return {
      items: [],
      title: [
        tryIt(() => host.signInPrompt({ text: "x" })),
        tryIt(() => host.openURL("https://example.test/")),
        tryIt(() => host.webSignIn({ url: "https://example.test/", cookiesOf: "https://example.test/", until: ["a"] })),
        tryIt(() => host.waitForRedirect({ port: 40000 })),
      ].join("|"),
    };
  }
  return { items: [] };
}
export function media(req) { return { id: req.id, title: "t", episodes: [] }; }
export function play() { return { streams: [] }; }

export function account() {
  const name = host.storage.get("name");
  return name ? { id: "u1", name } : null;
}

export async function signIn() {
  const mode = host.storage.get("mode");
  switch (mode) {
    case "qr":
      host.signInPrompt({ qr: "https://example.test/qr?code=1", text: "用手机扫码" });
      await new Promise((r) => setTimeout(r, 10));
      host.signInPrompt({ qr: "https://example.test/qr?code=2", text: "换了一个码" });
      break;
    case "longQR":
      host.signInPrompt({ qr: "x".repeat(1025) });
      break;
    case "longText":
      host.signInPrompt({ text: "字".repeat(81) });
      break;
    case "web": {
      const { cookie } = await host.webSignIn({ url: "https://www.example.test/login", cookiesOf: "https://api.example.test/", until: ["SESSION"], userAgent: "UA" });
      host.storage.set("cookie", cookie);
      break;
    }
    case "webAbort":
      try {
        await host.webSignIn({ url: "https://www.example.test/login", cookiesOf: "https://api.example.test/", until: ["SESSION"] });
      } catch (e) {
        host.storage.set("abort", e.name);
        throw e;
      }
      break;
    case "webBad":
      return { id: "x", name: tryIt(() => host.webSignIn({ url: host.storage.get("url"), cookiesOf: host.storage.get("cookiesOf") || "https://api.example.test/", until: JSON.parse(host.storage.get("until") || '["a"]') })) };
    case "redirect": {
      host.openURL("https://www.example.test/oauth");
      const q = await host.waitForRedirect({ port: Number(host.storage.get("port")), path: "/cb" });
      host.storage.set("code", q.code);
      break;
    }
    case "webSwallow":
      try {
        await host.webSignIn({ url: "https://www.example.test/login", cookiesOf: "https://api.example.test/", until: ["SESSION"] });
      } catch (e) {
        if (host.storage.get("wait")) await new Promise((r) => setTimeout(r, 1e9));
      }
      break;
    case "openOutside":
      return { id: "x", name: tryIt(() => host.openURL("https://evil.test/")) };
    case "openMany": {
      let last = "ok";
      for (let i = 0; i < 9; i++) last = tryIt(() => host.openURL("https://www.example.test/" + i));
      return { id: "x", name: last };
    }
    case "twoRedirects": {
      const port = Number(host.storage.get("port"));
      host.waitForRedirect({ port }).catch(() => {});
      return { id: "x", name: tryIt(() => host.waitForRedirect({ port: port + 1 })) };
    }
    case "busyPort":
      return { id: "x", name: tryIt(() => host.waitForRedirect({ port: Number(host.storage.get("port")) })) };
    case "bidi":
      host.signInPrompt({ text: "扫码\u202e登录\u0085了\u2066" });
      break;
    case "badPort":
      return { id: "x", name: tryIt(() => host.waitForRedirect({ port: 80 })) };
    case "hang":
      host.signInPrompt({ text: "等着" });
      await new Promise((r) => setTimeout(r, 1e9));
      break;
  }
  host.storage.set("name", "小明");
  return { id: "u1", name: "小明", image: "https://img.example.test/a.png" };
}

export function signOut() { host.storage.delete("name"); }
