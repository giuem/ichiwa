package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/giuem/ichiwa/internal/source"
)

// A plugin written in TypeScript runs without a build: its types are
// erased, its .ts modules import each other as tsc lets them, and a
// JavaScript module beside them; errors name the TypeScript lines.
func TestTypeScriptPlugin(t *testing.T) {
	if _, err := Check("testdata/typescript", ""); err != nil {
		t.Fatal(err)
	}
	p := open(t, "typescript", Options{})
	if !p.Info().Has(source.CapSearch) {
		t.Error("search is exported but not a capability")
	}
	ctx := context.Background()
	nav, err := p.Navigation(ctx)
	if err != nil || len(nav) != 1 || nav[0].Title != "首页" {
		t.Fatalf("navigation = %v, %v", nav, err)
	}
	page, err := p.Collection(ctx, source.CollectionRequest{ID: "home"})
	if err != nil || page.Title != "纯 JS" || len(page.Items) != 1 || page.Items[0].Title != "甲" {
		t.Fatalf("collection = %+v, %v", page, err)
	}
	_, err = p.Collection(ctx, source.CollectionRequest{ID: "throw"})
	if err == nil {
		t.Fatal("no error")
	}
	if logs := p.Logs().Text(); !strings.Contains(logs, "index.ts:19") {
		t.Errorf("the error does not name its TypeScript line: %v\n%s", err, logs)
	}
}

func TestTypeScriptErrors(t *testing.T) {
	man := `{"id":"ts","name":"ts","kind":"source","version":"0.0.1","apiVersion":1,"main":"index.ts"}`
	stub := "export function navigation() {}\nexport function collection() {}\nexport function media() {}\nexport function play() {}\n"
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		// TypeScript with run-time semantics is refused, on its line.
		"enum":    {map[string]string{"index.ts": stub + "\nenum Color { Red }\n"}, "index.ts:6"},
		"missing": {map[string]string{"index.ts": `import { x } from "./nope";` + "\n" + stub + "export const y = x;\n"}, "nope"},
		// A JavaScript module imports a file by its name only.
		"js extensionless": {map[string]string{"index.ts": `import { x } from "./a.js";` + "\n" + stub + "export const y = x;\n",
			"a.js": `import { z } from "./b"; export const x = z;`, "b.ts": "export const z: number = 1;"}, "b"},
		// Unlike tsc: no folder imports, and no module of a .d.ts only.
		"folder": {map[string]string{"index.ts": `import { x } from "./lib";` + "\n" + stub + "export const y = x;\n",
			"lib/index.ts": "export const x = 1;"}, "lib"},
		"export star d.ts": {map[string]string{"index.ts": `export * from "./types";` + "\n" + stub,
			"types.d.ts": "export interface T { a: string }"}, "types"},
	} {
		files := map[string]string{"plugin.json": man}
		for k, v := range c.files {
			files[k] = v
		}
		_, err := Check(writeDir(t, files), "")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A type exported from a .d.ts is erased.
	if _, err := Check(writeDir(t, map[string]string{"plugin.json": man, "index.ts": `export type { T } from "./types";` + "\n" + stub,
		"types.d.ts": "export interface T { a: string }"}), ""); err != nil {
		t.Errorf("export type from a .d.ts: %v", err)
	}
	if _, err := ParseManifest([]byte(strings.Replace(man, "index.ts", "types.d.ts", 1)), ""); err == nil {
		t.Error("a .d.ts main accepted")
	}
}

// The developer mode reloads a TypeScript plugin as it is: a change to
// a .ts module it imports shows at the next reload.
func TestTypeScriptReload(t *testing.T) {
	man := `{"id":"ts","name":"ts","kind":"source","version":"0.0.1","apiVersion":1,"main":"index.ts"}`
	index := `import { name } from "./lib/name";
export function navigation(): { items: { id: string; title: string }[] } { return { items: [{ id: "a", title: name }] }; }
export function collection() { return { items: [] }; }
export function media() { return {}; }
export function play() { return {}; }
`
	dir := writeDir(t, map[string]string{"plugin.json": man, "index.ts": index, "lib/name.ts": `export const name: string = "一";`})
	p, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "lib", "name.ts"), []byte(`export const name: string = "二";`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.ReloadDir(dir); err != nil {
		t.Fatal(err)
	}
	if nav, err := p.Navigation(context.Background()); err != nil || nav[0].Title != "二" {
		t.Fatalf("after the reload: %v, %v", nav, err)
	}
}

// A .ts module imports as tsc finds files: "./u.js" is u.ts when both
// are there, and a name with a dot in it is a name, not an extension.
func TestTypeScriptImportResolution(t *testing.T) {
	files := map[string][]byte{"u.ts": nil, "u.js": nil, "http.client.ts": nil, "v.mjs": nil, "v.mts": nil, "only.js": nil, "lib/index.ts": nil}
	for _, c := range []struct{ from, name, want string }{
		{"index.ts", "u.js", "u.ts"},
		{"index.ts", "u.ts", "u.ts"},
		{"index.ts", "u", "u.ts"},
		{"index.ts", "only.js", "only.js"},
		{"index.ts", "only", "only.js"},
		{"index.ts", "http.client", "http.client.ts"},
		{"index.ts", "v.mjs", "v.mts"},
		{"index.ts", "lib", "lib"}, // a folder is not imported as its index
		{"index.js", "u", "u"},
		{"index.js", "http.client", "http.client"},
		{"index.js", "u.js", "u.js"},
	} {
		if got := tsFile(files, c.from, c.name); got != c.want {
			t.Errorf("%s imports %q: %q, want %q", c.from, c.name, got, c.want)
		}
	}
	man := `{"id":"ts","name":"ts","kind":"source","version":"0.0.1","apiVersion":1,"main":"index.ts"}`
	index := `import { name } from "./u.js";
import { client } from "./http.client";
export function navigation() { return { items: [{ id: name, title: client }] }; }
export function collection() { return { items: [] }; }
export function media() { return {}; }
export function play() { return {}; }
`
	dir := writeDir(t, map[string]string{"plugin.json": man, "index.ts": index,
		"u.ts": `export const name: string = "ts";`, "u.js": `export const name = "js";`,
		"http.client.ts": `export const client: string = "客户端";`})
	p, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	nav, err := p.Navigation(context.Background())
	if err != nil || nav[0].ID != "ts" || nav[0].Title != "客户端" {
		t.Fatalf("navigation = %v, %v", nav, err)
	}
}

// TypeScript runs in the same sandbox: no eval, Function or import().
func TestTypeScriptDynamicCodeRefused(t *testing.T) {
	man := `{"id":"ts","name":"ts","kind":"source","version":"0.0.1","apiVersion":1,"main":"index.ts"}`
	index := `export function navigation() { return { items: [{ id: "x", title: "x" }] }; }
export function media() { return {}; }
export function play() { return {}; }
export async function collection(req: { id: string }): Promise<{ title: string }> {
  if (req.id === "eval") return { title: eval("'evaluated'") as string };
  if (req.id === "function") return { title: new Function("return 'constructed'")() as string };
  if (req.id === "indirect") return { title: (0, eval)("'evaluated'") as string };
  if (req.id === "async-function") { const AF = (async () => {}).constructor as FunctionConstructor; return { title: await AF("return 'constructed'")() }; }
  if (req.id === "import") { const m = await import("./index.ts"); return { title: typeof m }; }
  return { title: "none" };
}
`
	p, err := Open(writeDir(t, map[string]string{"plugin.json": man, "index.ts": index}), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"eval", "function", "indirect", "async-function", "import"} {
		page, err := p.Collection(context.Background(), source.CollectionRequest{ID: id})
		if err == nil {
			t.Errorf("%s ran: %+v", id, page)
		} else if code(err) != source.ErrPlugin {
			t.Errorf("%s: %v", id, err)
		}
	}
	if page, err := p.Collection(context.Background(), source.CollectionRequest{ID: "none"}); err != nil || page.Title != "none" {
		t.Fatalf("the plugin itself runs: %+v, %v", page, err)
	}
}
