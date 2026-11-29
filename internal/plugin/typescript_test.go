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
