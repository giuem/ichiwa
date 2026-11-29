package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const example = "../../internal/plugin/testdata/example"

func TestCheck(t *testing.T) {
	var out bytes.Buffer
	if err := check([]string{example}, &out); err != nil || !strings.Contains(out.String(), "检查通过") {
		t.Fatalf("check: %v\n%s", err, out.String())
	}
	if err := check([]string{"../../internal/plugin/testdata/hostile/missing"}, &out); err == nil {
		t.Fatal("a plugin missing an export passed")
	}
}

// Every function of the example plugin can be called.
func TestCallEveryFunction(t *testing.T) {
	calls := [][]string{
		{"navigation"},
		{"collection", `{"id":"home"}`},
		{"collection", `{"id":"filter","filters":{"genre":"奇幻"}}`},
		{"media", `{"id":"bunny"}`},
		{"play", `{"mediaId":"bunny","episodeId":"bunny-1","prefer":{"maxHeight":1080,"hevc":true}}`},
		{"search", `{"query":"兔子"}`},
		{"searchHome"},
		{"suggest", `{"query":"兔"}`},
		{"danmaku", `{"mediaId":"bunny","episodeId":"bunny-1"}`},
		{"refresh", `{"ids":["bunny","sintel"]}`},
	}
	for _, c := range calls {
		var out, logs bytes.Buffer
		if err := call(append([]string{example}, c...), &out, &logs); err != nil {
			t.Errorf("%v: %v\n%s", c, err, logs.String())
			continue
		}
		var v any
		if err := json.Unmarshal(out.Bytes(), &v); err != nil || v == nil {
			t.Errorf("%v printed %q", c, out.String())
		}
		if !strings.Contains(logs.String(), "[host] "+c[0]+" 用时") {
			t.Errorf("%v: the log is not printed:\n%s", c, logs.String())
		}
	}
	// The raw JSON, as the plugin returned it.
	var out, logs bytes.Buffer
	if err := call([]string{"-raw", example, "suggest", `{"query":"辛"}`}, &out, &logs); err != nil || !strings.Contains(out.String(), `"辛特尔"`) {
		t.Fatalf("raw: %v %s", err, out.String())
	}
	// An error code reaches the developer.
	if err := call([]string{example, "media", `{"id":"nope"}`}, &out, &logs); err == nil || !strings.Contains(err.Error(), "notFound") {
		t.Fatalf("error: %v", err)
	}
}

func TestCallKeepsStorage(t *testing.T) {
	file := filepath.Join(t.TempDir(), "storage.json")
	for range 2 {
		var out, logs bytes.Buffer
		if err := call([]string{"-storage", file, example, "navigation"}, &out, &logs); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), `"launches":"2"`) {
		t.Fatalf("storage = %s", data)
	}
}

// -cache keeps host.cache, with its expiry, between runs: a lock taken
// in one run is still held in the next.
func TestCallKeepsCache(t *testing.T) {
	file := filepath.Join(t.TempDir(), "cache.json")
	hostapi := filepath.Join("..", "..", "internal", "plugin", "testdata", "hostapi")
	run := func() map[string]any {
		t.Helper()
		var out, logs bytes.Buffer
		if err := call([]string{"-raw", "-cache", file, hostapi, "collection", `{"id":"cache"}`}, &out, &logs); err != nil {
			t.Fatalf("call: %v\n%s", err, logs.String())
		}
		var v map[string]any
		if err := json.Unmarshal(out.Bytes(), &v); err != nil {
			t.Fatalf("%v: %s", err, out.String())
		}
		return v
	}
	if v := run(); v["before"] != nil || v["first"] != true {
		t.Fatalf("first run = %v", v)
	}
	if v := run(); v["before"] != "cached" || v["first"] != false || v["lock"] != "a" {
		t.Fatalf("second run = %v", v)
	}
}

// A cache that can't be saved fails the run, after printing its result.
func TestCallFailsUnsavedCache(t *testing.T) {
	file := filepath.Join(t.TempDir(), "missing", "cache.json")
	hostapi := filepath.Join("..", "..", "internal", "plugin", "testdata", "hostapi")
	var out, logs bytes.Buffer
	err := call([]string{"-raw", "-cache", file, hostapi, "collection", `{"id":"cache"}`}, &out, &logs)
	if err == nil || !strings.Contains(err.Error(), "保存 host.cache 失败") {
		t.Fatalf("call = %v", err)
	}
	if !strings.Contains(out.String(), `"first": true`) {
		t.Fatalf("output = %s", out.String())
	}
}

func TestPack(t *testing.T) {
	zip := filepath.Join(t.TempDir(), "plugin.zip")
	var out bytes.Buffer
	if err := pack([]string{"-o", zip, example}, &out); err != nil {
		t.Fatal(err)
	}
	if err := check([]string{zip}, &out); err != nil {
		t.Fatalf("the packed zip: %v", err)
	}
}

const userserver = "../../internal/plugin/testdata/userserver"

// check tells the settings, the network and the capabilities the exports
// give.
func TestCheckSettings(t *testing.T) {
	var out bytes.Buffer
	if err := check([]string{userserver}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"能力：search", "你在设置里填的服务器（服务器地址）", "设置：server（服务器地址，url），必填", "请求头："} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
}

// call takes the settings with -setting, checked as the app checks them;
// without a required one it calls nothing.
func TestCallSettings(t *testing.T) {
	var out, logs bytes.Buffer
	err := call([]string{userserver, "collection", `{"id":"settings"}`}, &out, &logs)
	if err == nil || !strings.Contains(err.Error(), "setup") {
		t.Fatalf("without the server: %v", err)
	}
	if err := call([]string{"-raw", userserver, "collection", `{"id":"settings"}`}, &out, &logs); err == nil || !strings.Contains(err.Error(), "setup") {
		t.Fatalf("-raw without the server: %v", err)
	}
	out.Reset()
	err = call([]string{"-setting", "server=http://192.168.1.10:8096/", "-setting", "hd=true", userserver, "collection", `{"id":"settings"}`}, &out, &logs)
	if err != nil {
		t.Fatalf("%v\n%s", err, logs.String())
	}
	if !strings.Contains(out.String(), `\"server\":\"http://192.168.1.10:8096\"`) || !strings.Contains(out.String(), `\"hd\":\"true\"`) {
		t.Errorf("settings = %s", out.String())
	}
	for _, bad := range []string{"server=ftp://x", "nope=1", "server"} {
		if err := call([]string{"-setting", bad, userserver, "navigation"}, &out, &logs); err == nil {
			t.Errorf("-setting %s accepted", bad)
		}
	}
}

// A plugin written in TypeScript checks, runs and packs as it is.
func TestTypeScript(t *testing.T) {
	const ts = "../../internal/plugin/testdata/typescript"
	var out, logs bytes.Buffer
	if err := check([]string{ts}, &out); err != nil || !strings.Contains(out.String(), "能力：search") {
		t.Fatalf("check: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := call([]string{ts, "search", `{"query":"甲"}`}, &out, &logs); err != nil || !strings.Contains(out.String(), `"甲"`) {
		t.Fatalf("call: %v %s\n%s", err, out.String(), logs.String())
	}
	zip := filepath.Join(t.TempDir(), "plugin.zip")
	if err := pack([]string{"-o", zip, ts}, &out); err != nil {
		t.Fatal(err)
	}
	if err := check([]string{zip}, &out); err != nil {
		t.Fatalf("the packed zip: %v", err)
	}
}

// signIn runs in the terminal: its QR code and what it says are printed,
// and the account is kept in the storage file for the next call.
func TestCallSignIn(t *testing.T) {
	dir := t.TempDir()
	plugDir := filepath.Join(dir, "p")
	os.MkdirAll(plugDir, 0o755)
	os.WriteFile(filepath.Join(plugDir, "plugin.json"), []byte(`{"id":"acc","name":"账号","kind":"source","version":"0.0.1","apiVersion":1,"main":"index.js","permissions":{"network":["example.test"]}}`), 0o644)
	os.WriteFile(filepath.Join(plugDir, "index.js"), []byte(`export function navigation() { return { items: [] }; }
export function collection() { return { items: [] }; }
export function media() {} export function play() {}
export function account() { const n = host.storage.get("n"); return n ? { id: "1", name: n } : null; }
export async function signIn() {
  host.signInPrompt({ qr: "https://example.test/qr", text: "用手机扫码" });
  host.openURL("https://example.test/auth");
  if (host.storage.get("web")) await host.webSignIn({ url: "https://example.test/", cookiesOf: "https://example.test/", until: ["s"] });
  host.storage.set("n", "小明");
  return { id: "1", name: "小明" };
}
export function signOut() { host.storage.delete("n"); }
`), 0o644)
	store := filepath.Join(dir, "storage.json")
	var out, logs bytes.Buffer
	if err := call([]string{"-storage", store, plugDir, "signIn"}, &out, &logs); err != nil {
		t.Fatalf("signIn: %v\n%s", err, logs.String())
	}
	if !strings.Contains(logs.String(), "用手机扫码") || !strings.Contains(logs.String(), "█") || !strings.Contains(logs.String(), "https://example.test/auth") {
		t.Errorf("logs:\n%s", logs.String())
	}
	out.Reset()
	if err := call([]string{"-storage", store, plugDir, "account"}, &out, &logs); err != nil || !strings.Contains(out.String(), "小明") {
		t.Fatalf("account: %v %s", err, out.String())
	}
	if err := call([]string{"-storage", store, plugDir, "signOut"}, &out, &logs); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := call([]string{"-storage", store, plugDir, "account"}, &out, &logs); err != nil || strings.TrimSpace(out.String()) != "null" {
		t.Fatalf("account after sign-out: %v %q", err, out.String())
	}
	os.WriteFile(store, []byte(`{"web":"1"}`), 0o644)
	logs.Reset()
	if err := call([]string{"-storage", store, plugDir, "signIn"}, &out, &logs); err == nil || !strings.Contains(logs.String(), "命令行不支持") {
		t.Fatalf("webSignIn in the terminal: %v\n%s", err, logs.String())
	}
}
