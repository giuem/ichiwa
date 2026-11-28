package plugin

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestCleanText(t *testing.T) {
	for in, want := range map[string]string{
		"MIT\n\n要访问的网站\napi.hongguo.com": "MIT 要访问的网站 api.hongguo.com",
		"红果‮短剧​":                         "红果短剧",
		"a\tb\x00c d":                    "a b c d",
		"👨‍👩‍👧 家庭":                       "👨‍👩‍👧 家庭",
		"tag\U000E0041s":                 "tags",
		"  spaced  ":                     "spaced",
	} {
		if got := CleanText(in, 0); got != want {
			t.Errorf("CleanText(%q) = %q, want %q", in, got, want)
		}
	}
	if got := CleanText("一二三四五", 3); got != "一二三…" {
		t.Errorf("cut: %q", got)
	}
	if got := CleanText("一二三", 3); got != "一二三" {
		t.Errorf("not cut: %q", got)
	}
}

func manifestWith(t *testing.T, extra map[string]any) []byte {
	m := map[string]any{"id": "x", "name": "x", "kind": "source", "version": "1.0.0", "apiVersion": 1, "main": "index.js"}
	for k, v := range extra {
		m[k] = v
	}
	data, _ := json.Marshal(m)
	return data
}

// What plugin.json shows is cleaned, and every field is bounded, so that
// neither the dialog nor the index can be swamped by one plugin.
func TestManifestTextAndLimits(t *testing.T) {
	m, err := ParseManifest(manifestWith(t, map[string]any{
		"name":    "红果‮短剧\n",
		"license": "MIT\n\n要访问的网站\napi.hongguo.com" + strings.Repeat("\n", 25),
	}), "")
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "红果短剧" || strings.ContainsAny(m.License, "\n‮") {
		t.Errorf("not cleaned: %q %q", m.Name, m.License)
	}
	hosts := make([]string, 5000)
	for i := range hosts {
		hosts[i] = fmt.Sprintf("h%d.example.com", i)
	}
	caps := make([]string, 100)
	for i := range caps {
		caps[i] = "search"
	}
	for name, extra := range map[string]map[string]any{
		"license":      {"license": strings.Repeat("x", 5<<20)},
		"version":      {"version": "1.0.0-" + strings.Repeat("a", 100)},
		"minApp":       {"minAppVersion": "2026.1201." + strings.Repeat("1", 100)},
		"hosts":        {"permissions": map[string]any{"network": hosts}},
		"capabilities": {"capabilities": caps},
		"homepage":     {"homepage": "https://" + strings.Repeat("x", 300)},
		"header":       {"images": map[string]any{"headers": map[string]string{"Referer": strings.Repeat("x", 1000)}}},
		"con":          {"id": "con"},
		"nul.x":        {"id": "nul.x"},
		"com1":         {"id": "com1"},
		"blank name":   {"name": "​\n"},
	} {
		if _, err := ParseManifest(manifestWith(t, extra), ""); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if _, err := ParseManifest(manifestWith(t, map[string]any{"id": "console"}), ""); err != nil {
		t.Errorf("console: %v", err)
	}
}

// pngHeader is a PNG that says it is w×h: enough for DecodeConfig.
func pngHeader(t *testing.T, w, h int) []byte {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1)))
	data := buf.Bytes()
	// IHDR starts at 8: length, type, then width and height.
	binary.BigEndian.PutUint32(data[16:], uint32(w))
	binary.BigEndian.PutUint32(data[20:], uint32(h))
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	return data
}

// An icon of 20000×20000 would take gigabytes to decode: refused.
func TestIconSideLimit(t *testing.T) {
	if err := checkIcon(pngHeader(t, 256, 256)); err != nil {
		t.Fatal(err)
	}
	if err := checkIcon(pngHeader(t, 20000, 20000)); err == nil {
		t.Fatal("a 20000×20000 icon passed")
	}
	if err := checkIcon(append(pngHeader(t, 256, 256), make([]byte, 2<<20)...)); err == nil {
		t.Fatal("a 2 MiB icon passed")
	}
}
