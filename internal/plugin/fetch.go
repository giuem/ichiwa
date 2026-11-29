package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// IndexURL is the plugin index on the website, which the app reads
// (§13). In a development build ICHIWA_PLUGIN_INDEX replaces it (see
// DevIndex): a URL, or the path of a file.
const IndexURL = "https://ichiwa.giuem.com/plugins.json"

// githubURL is where releases are downloaded from, codeloadURL source
// archives.
const (
	githubURL   = "https://github.com"
	codeloadURL = "https://codeload.github.com"
)

// Fetcher downloads the index and plugin packages: over HTTPS only, every
// redirect included, and never from the GitHub API, whose quota for
// anonymous clients is small.
type Fetcher struct {
	// Client makes the requests; nil is a client with a timeout.
	Client *http.Client
	// Index is the index's URL or file path; "" is IndexURL.
	Index string
	// GitHub replaces https://github.com, and Codeload
	// https://codeload.github.com, for tests.
	GitHub   string
	Codeload string
}

// DevIndex is where a development build of version appVersion reads the
// index from instead of IndexURL: ICHIWA_PLUGIN_INDEX, "" when unset or
// in a release.
func DevIndex(appVersion string) string {
	if appVerPattern.MatchString(appVersion) {
		return ""
	}
	return os.Getenv("ICHIWA_PLUGIN_INDEX")
}

// fetchTimeout bounds one download.
const fetchTimeout = 60 * time.Second

func (f *Fetcher) github() string {
	if f != nil && f.GitHub != "" {
		return f.GitHub
	}
	return githubURL
}

// IndexLocation is where the index is read from.
func (f *Fetcher) IndexLocation() string {
	if f != nil && f.Index != "" {
		return f.Index
	}
	return IndexURL
}

// IconURL is the URL of an index entry's icon, which is relative to the
// index; "" when it has none or the index is a file.
func (f *Fetcher) IconURL(e *IndexEntry) string {
	if e.Icon == "" || e.Icon != "plugin-icons/"+e.ID+".png" {
		return ""
	}
	base, err := url.Parse(f.IndexLocation())
	if err != nil || base.Scheme != "https" && base.Scheme != "http" {
		return ""
	}
	return base.ResolveReference(&url.URL{Path: e.Icon}).String()
}

// client returns the client, which refuses to leave HTTPS on a redirect.
func (f *Fetcher) client() *http.Client {
	c := &http.Client{Timeout: fetchTimeout}
	if f != nil && f.Client != nil {
		cc := *f.Client
		c = &cc
	}
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("跳转太多次")
		}
		if req.URL.Scheme != "https" {
			return errors.New("下载地址跳到了不安全的连接")
		}
		return nil
	}
	return c
}

// get downloads u, at most max bytes. Only https URLs are fetched, but
// the index of development may be any URL.
func (f *Fetcher) get(ctx context.Context, u string, max int64, insecure bool) ([]byte, error) {
	data, _, err := f.getFrom(ctx, u, max, insecure)
	return data, err
}

// getFrom is get, which also returns the URL the data came from, after
// the redirects.
func (f *Fetcher) getFrom(ctx context.Context, u string, max int64, insecure bool) ([]byte, *url.URL, error) {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "https" && !(insecure && pu.Scheme == "http") {
		return nil, nil, fmt.Errorf("下载地址 %q 不是 https", u)
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, nil, err
	}
	res, err := f.client().Do(req)
	if err != nil {
		return nil, nil, errNetwork(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, nil, &StatusError{Code: res.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return nil, nil, errNetwork(err)
	}
	if int64(len(data)) > max {
		return nil, nil, fmt.Errorf("下载的文件超过 %d MiB", max>>20)
	}
	return data, res.Request.URL, nil
}

// ErrMoved is a repository GitHub redirects to another, renamed or
// moved: it is not taken for the other, which may be blocked.
var ErrMoved = errors.New("这个仓库改名或转移了，请填它的新名字")

// inRepo tells the path p is of repo: /<repo>/...
func inRepo(p, repo string) bool {
	prefix := "/" + repo + "/"
	return len(p) >= len(prefix) && strings.EqualFold(p[:len(prefix)], prefix)
}

// StatusError is a download answered with another status than 200.
type StatusError struct{ Code int }

func (e *StatusError) Error() string {
	if e.Code == http.StatusNotFound {
		return "找不到要下载的文件"
	}
	return fmt.Sprintf("下载失败（HTTP %d）", e.Code)
}

// NetworkError is a download that did not get through; what the user
// reads of it is short, the cause goes to the log.
type NetworkError struct{ Err error }

func (e *NetworkError) Error() string {
	if errors.Is(e.Err, context.DeadlineExceeded) {
		return "连接超时，稍后再试"
	}
	return "网络连接失败，稍后再试"
}
func (e *NetworkError) Unwrap() error { return e.Err }

func errNetwork(err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	return &NetworkError{Err: err}
}

// FetchIndex reads the index.
func (f *Fetcher) FetchIndex(ctx context.Context) (*Index, []byte, error) {
	loc := f.IndexLocation()
	var data []byte
	var err error
	if strings.Contains(loc, "://") {
		data, err = f.get(ctx, loc, MaxIndexBytes, loc != IndexURL)
	} else {
		data, err = readFileMax(loc, MaxIndexBytes)
	}
	if err != nil {
		return nil, nil, err
	}
	idx, err := ParseIndex(data)
	if err != nil {
		return nil, nil, err
	}
	return idx, data, nil
}

func readFileMax(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err == nil && int64(len(data)) > max {
		err = fmt.Errorf("%s 太大", path)
	}
	return data, err
}

// Download downloads a plugin.zip.
func (f *Fetcher) Download(ctx context.Context, u string) ([]byte, error) {
	return f.get(ctx, u, MaxZipBytes, false)
}

// ReleaseURL is the plugin.zip of the release v<version> of repo.
func (f *Fetcher) ReleaseURL(repo, version string) string {
	return f.github() + "/" + repo + "/releases/download/v" + version + "/plugin.zip"
}

// LatestVersion is the version of the latest release of repo, read from
// where https://github.com/<repo>/releases/latest redirects to, so that
// no API is called.
func (f *Fetcher) LatestVersion(ctx context.Context, repo string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, f.github()+"/"+repo+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	c := f.client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Do(req)
	if err != nil {
		return "", errNetwork(err)
	}
	res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return "", errors.New("找不到这个仓库，或者它不是公开的")
	case res.StatusCode/100 != 3:
		return "", &StatusError{Code: res.StatusCode}
	}
	loc, err := res.Location()
	if err != nil {
		return "", errors.New("读不到这个仓库最新的发布")
	}
	// With no release, GitHub redirects to the list of releases; a
	// repository renamed or moved redirects to its new name, which is
	// not taken for it: it may be blocked under that name.
	base := "/" + repo + "/releases"
	p := strings.TrimSuffix(loc.Path, "/")
	if strings.EqualFold(p, base) {
		return "", errNoRelease
	}
	prefix := base + "/tag/"
	if len(p) <= len(prefix) || !strings.EqualFold(p[:len(prefix)], prefix) {
		return "", ErrMoved
	}
	tag := p[len(prefix):]
	if !strings.HasPrefix(tag, "v") || !semverPattern.MatchString(tag[1:]) {
		return "", fmt.Errorf("最新发布的标签 %q 不是 v<版本号>", tag)
	}
	return tag[1:], nil
}

// SourceURL is the source archive of commit of repo.
func (f *Fetcher) SourceURL(repo, commit string) string {
	base := codeloadURL
	if f != nil && f.Codeload != "" {
		base = f.Codeload
	}
	return base + "/" + repo + "/zip/" + commit
}

// maxFeedBytes bounds the feed of commits.
const maxFeedBytes = 1 << 20

// commitPattern is a commit of a feed of commits: in the id of an entry,
// tag:github.com,2008:Grit::Commit/<sha>.
var commitPattern = regexp.MustCompile(`<id>tag:github\.com,2008:Grit::Commit/([0-9a-f]{40})</id>`)

// HeadCommit is the latest commit of the default branch of repo, read
// from its feed of commits, https://github.com/<repo>/commits/HEAD.atom,
// so that no API is called.
func (f *Fetcher) HeadCommit(ctx context.Context, repo string) (string, error) {
	data, final, err := f.getFrom(ctx, f.github()+"/"+repo+"/commits/HEAD.atom", maxFeedBytes, false)
	if err == nil && !inRepo(final.Path, repo) {
		return "", ErrMoved
	}
	if err != nil {
		var se *StatusError
		if errors.As(err, &se) && se.Code == http.StatusNotFound {
			return "", errors.New("找不到这个仓库，或者它不是公开的")
		}
		return "", err
	}
	m := commitPattern.FindSubmatch(data)
	if m == nil {
		return "", errors.New("读不到这个仓库最新的提交")
	}
	return string(m[1]), nil
}
