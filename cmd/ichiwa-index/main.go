// Command ichiwa-index builds the plugin index, website/plugins.json
// (docs/plugin-design.md §13): it searches GitHub for the repositories of
// topic ichiwa-plugin, downloads and checks the plugin.zip of each one's
// latest release, keeps the registry of ids and the icons, and writes the
// index. The plugin-index workflow runs it every day; it runs the same on
// a laptop:
//
//	GH_TOKEN=$(gh auth token) go run ./cmd/ichiwa-index
//
// Run from the root of the repository, it reads and writes
// .github/plugin-index/ and website/. What it could not find out this run
// (a timeout, a 5xx, a rate limit) keeps what the index had.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

func main() {
	var cfg config
	flag.StringVar(&cfg.Website, "website", "website", "the website folder: plugins.json and plugin-icons/ go there")
	flag.StringVar(&cfg.Registry, "registry", ".github/plugin-index/registry.json", "the registry of ids")
	flag.StringVar(&cfg.Blocklist, "blocklist", ".github/plugin-index/blocklist.json", "the blocklist")
	flag.Parse()
	cfg.Token = os.Getenv("GH_TOKEN")
	if cfg.Token == "" {
		cfg.Token = os.Getenv("GITHUB_TOKEN")
	}
	if cfg.Token == "" {
		log.Print("warning: no GH_TOKEN: the GitHub API allows 60 requests an hour without one")
	}
	cfg.API, cfg.GitHub = "https://api.github.com", "https://github.com"
	cfg.Client = &http.Client{Timeout: 60 * time.Second}
	cfg.Now = time.Now().UTC().Truncate(time.Second)
	cfg.Log = func(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	res, err := run(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(res)
}
