package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/giuem/ichiwa/internal/netguard"
	"github.com/giuem/ichiwa/internal/source"
)

// APIVersion is the protocol major version this host runs (§12).
const APIVersion = 1

// Manifest is plugin.json (§4).
type Manifest struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	Kind          string `json:"kind"`
	Version       string `json:"version"`
	APIVersion    int    `json:"apiVersion"`
	MinAppVersion string `json:"minAppVersion,omitempty"`
	Main          string `json:"main"`
	Icon          string `json:"icon,omitempty"`
	License       string `json:"license,omitempty"`
	Homepage      string `json:"homepage,omitempty"`
	// Network is permissions.network: hosts, AnyHost, {setting:<key>}.
	Network []string `json:"-"`
	// RequestHeaders are the rules of requestHeaders, or the one
	// images.headers stands for.
	RequestHeaders []HeaderRule `json:"-"`
	Settings       []Setting    `json:"-"`
	// Capabilities are those the legacy capabilities field declares:
	// each must be exported. A plugin has those it exports (§5).
	Capabilities []source.Capability `json:"capabilities,omitempty"`
}

// Hosts returns the names and wildcards of the network the plugin may
// reach, without AnyHost and the user's servers.
func (m *Manifest) Hosts() netguard.Hosts {
	var out netguard.Hosts
	for _, h := range m.Network {
		if _, ok := netguard.SettingKey(h); !ok && h != netguard.AnyHost {
			out = append(out, h)
		}
	}
	return out
}

// AnyHost reports whether the plugin may reach any public host.
func (m *Manifest) AnyHost() bool { return slices.Contains(m.Network, netguard.AnyHost) }

// UserServers are the keys of the settings whose server the plugin may
// reach ({setting:<key>}).
func (m *Manifest) UserServers() []string {
	var out []string
	for _, h := range m.Network {
		if k, ok := netguard.SettingKey(h); ok {
			out = append(out, k)
		}
	}
	return out
}

// Policy is where the plugin's requests may go with setting the values
// of its settings now: a {setting:<key>} whose value is not a fit
// address reaches nothing (§11).
func (m *Manifest) Policy(setting func(string) string) netguard.Policy {
	p := netguard.Policy{Hosts: m.Hosts(), Any: m.AnyHost()}
	for _, k := range m.UserServers() {
		if s, err := netguard.ParseServer(setting(k)); err == nil {
			p.Servers = append(p.Servers, s)
		}
	}
	return p
}

// CredentialPrefix marks, among Permissions, a host the plugin's request
// headers send a Cookie or an Authorization header to.
const CredentialPrefix = "credentials:"

// Permissions are what the user agrees to at an install: the network
// entries, and the hosts that get credentials from requestHeaders, as
// CredentialPrefix and the host. An update that adds to them asks again
// (§13).
func (m *Manifest) Permissions() []string {
	out := append([]string{}, m.Network...)
	for _, h := range credentialHosts(m.RequestHeaders) {
		out = append(out, CredentialPrefix+h)
	}
	return out
}

var (
	// An id ends in a letter or digit: Windows drops a trailing dot of a
	// folder name, so "foo." would share the data of "foo".
	idPattern     = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9._-]{0,62}[a-z0-9])?$`)
	semverPattern = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)
	appVerPattern = regexp.MustCompile(`^\d{4}\.\d{3,4}\.\d+$`)
)

// knownCapabilities are the optional capabilities this host knows, with
// the functions each needs (§5). Others are ignored.
var knownCapabilities = map[source.Capability][]string{
	source.CapSearch:        {"search"},
	source.CapSearchSuggest: {"suggest"},
	source.CapSearchHome:    {"searchHome"},
	source.CapDanmaku:       {"danmaku"},
	source.CapRefresh:       {"refresh"},
	source.CapAccount:       {"account", "signIn", "signOut"},
}

// capabilityOrder is the order capabilities are listed in.
var capabilityOrder = []source.Capability{
	source.CapSearch, source.CapSearchSuggest, source.CapSearchHome, source.CapDanmaku, source.CapRefresh, source.CapAccount,
}

// capabilitiesOf are the capabilities a module with exports has: those
// whose functions it all exports.
func capabilitiesOf(exports []string) []source.Capability {
	var out []source.Capability
	for _, c := range capabilityOrder {
		all := true
		for _, fn := range knownCapabilities[c] {
			all = all && slices.Contains(exports, fn)
		}
		if all {
			out = append(out, c)
		}
	}
	return out
}

// Limits of plugin.json (§4): what the app and the index show stays
// small, and an index of many plugins stays under MaxIndexBytes.
const (
	maxName         = 32
	maxDescription  = 200
	maxLicense      = 64
	maxHomepage     = 200
	maxVersion      = 64
	maxPath         = 256
	maxHosts        = 64
	maxCapabilities = 32
	maxCapability   = 64
	maxHeaderValue  = 512
)

// windowsReserved are names Windows keeps for devices: a folder of the
// plugin's data cannot have them, whatever follows a dot.
var windowsReserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}

func init() {
	for i := 1; i <= 9; i++ {
		windowsReserved["com"+strconv.Itoa(i)] = true
		windowsReserved["lpt"+strconv.Itoa(i)] = true
	}
}

// requiredFunctions every plugin exports.
var requiredFunctions = []string{"navigation", "collection", "media", "play"}

// ParseManifest reads and checks plugin.json. appVersion is this host's
// version, for minAppVersion; "" or a development version skips that
// check.
func ParseManifest(data []byte, appVersion string) (*Manifest, error) {
	var raw struct {
		ID             any             `json:"id"`
		Name           any             `json:"name"`
		Description    any             `json:"description"`
		Kind           any             `json:"kind"`
		Version        any             `json:"version"`
		APIVersion     any             `json:"apiVersion"`
		MinAppVersion  any             `json:"minAppVersion"`
		Main           any             `json:"main"`
		Icon           any             `json:"icon"`
		License        any             `json:"license"`
		Homepage       any             `json:"homepage"`
		Permissions    json.RawMessage `json:"permissions"`
		Images         json.RawMessage `json:"images"`
		RequestHeaders json.RawMessage `json:"requestHeaders"`
		Settings       json.RawMessage `json:"settings"`
		Capabilities   json.RawMessage `json:"capabilities"`
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("plugin.json 不是 JSON 对象")
	}
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return nil, fmt.Errorf("plugin.json 格式错误：%w", err)
	}
	str := func(field string, v any, required bool) (string, error) {
		if v == nil {
			if required {
				return "", fmt.Errorf("plugin.json 缺少 %s", field)
			}
			return "", nil
		}
		s, ok := v.(string)
		if !ok {
			return "", fmt.Errorf("plugin.json 的 %s 必须是字符串", field)
		}
		s = strings.TrimSpace(s)
		if required && s == "" {
			return "", fmt.Errorf("plugin.json 的 %s 不能为空", field)
		}
		return s, nil
	}
	m := &Manifest{}
	var err error
	if m.ID, err = str("id", raw.ID, true); err != nil {
		return nil, err
	}
	if !idPattern.MatchString(m.ID) {
		return nil, fmt.Errorf("id %q 不合格：只能用小写字母、数字和 . _ -，以字母或数字开头和结尾，不超过 64 个字符", CleanText(m.ID, 80))
	}
	if base, _, _ := strings.Cut(m.ID, "."); windowsReserved[base] {
		return nil, fmt.Errorf("id %q 是 Windows 保留的名字", m.ID)
	}
	// Text shown to the user: on one line, without invisible characters.
	text := func(field string, v any, required bool, max int) (string, error) {
		s, err := str(field, v, required)
		if err != nil {
			return "", err
		}
		s = CleanText(s, 0)
		if required && s == "" {
			return "", fmt.Errorf("plugin.json 的 %s 不能为空", field)
		}
		if utf8.RuneCountInString(s) > max {
			return "", fmt.Errorf("%s 不能超过 %d 个字", field, max)
		}
		return s, nil
	}
	if m.Name, err = text("name", raw.Name, true, maxName); err != nil {
		return nil, err
	}
	if m.Description, err = text("description", raw.Description, false, maxDescription); err != nil {
		return nil, err
	}
	if m.Kind, err = str("kind", raw.Kind, true); err != nil {
		return nil, err
	}
	if m.Kind != "source" {
		return nil, fmt.Errorf("不支持的插件种类 %q，目前只有 source", m.Kind)
	}
	if m.Version, err = str("version", raw.Version, true); err != nil {
		return nil, err
	}
	if len(m.Version) > maxVersion || !semverPattern.MatchString(m.Version) {
		return nil, fmt.Errorf("version %q 不是语义化版本", CleanText(m.Version, 80))
	}
	api, ok := raw.APIVersion.(float64)
	if !ok {
		return nil, errors.New("plugin.json 缺少数字 apiVersion")
	}
	if api != APIVersion {
		return nil, fmt.Errorf("插件需要协议版本 %v，这个一集支持 %d", api, APIVersion)
	}
	m.APIVersion = APIVersion
	if m.MinAppVersion, err = str("minAppVersion", raw.MinAppVersion, false); err != nil {
		return nil, err
	}
	if m.MinAppVersion != "" {
		if len(m.MinAppVersion) > 32 || !appVerPattern.MatchString(m.MinAppVersion) {
			return nil, fmt.Errorf("minAppVersion %q 的格式应为 YYYY.MDD.N", m.MinAppVersion)
		}
		if appVerPattern.MatchString(appVersion) && compareAppVersions(appVersion, m.MinAppVersion) < 0 {
			return nil, fmt.Errorf("插件需要一集 %s 或更新的版本，请先更新一集", m.MinAppVersion)
		}
	}
	if m.Main, err = str("main", raw.Main, true); err != nil {
		return nil, err
	}
	if len(m.Main) > maxPath {
		return nil, errors.New("main 太长")
	}
	if err := checkPath(m.Main); err != nil {
		return nil, fmt.Errorf("main：%w", err)
	}
	if !strings.HasSuffix(m.Main, ".js") && !strings.HasSuffix(m.Main, ".mjs") {
		return nil, fmt.Errorf("main %q 必须是 .js 文件", m.Main)
	}
	if m.Icon, err = str("icon", raw.Icon, false); err != nil {
		return nil, err
	}
	if m.Icon != "" {
		if len(m.Icon) > maxPath {
			return nil, errors.New("icon 太长")
		}
		if err := checkPath(m.Icon); err != nil {
			return nil, fmt.Errorf("icon：%w", err)
		}
	}
	if m.License, err = text("license", raw.License, false, maxLicense); err != nil {
		return nil, err
	}
	if m.Homepage, err = text("homepage", raw.Homepage, false, maxHomepage); err != nil {
		return nil, err
	}
	if m.Settings, err = parseSettings(raw.Settings); err != nil {
		return nil, err
	}
	if m.Network, err = parseNetwork(raw.Permissions, m.Settings); err != nil {
		return nil, err
	}
	// requestHeaders replaces images.headers, which goes unread beside
	// it (§4).
	if len(raw.RequestHeaders) > 0 && string(bytes.TrimSpace(raw.RequestHeaders)) != "null" {
		if m.RequestHeaders, err = parseRequestHeaders(raw.RequestHeaders, m.Network, m.Settings); err != nil {
			return nil, err
		}
	} else {
		legacy, err := legacyImageRule(raw.Images, m.Network)
		if err != nil {
			return nil, err
		}
		if legacy != nil {
			m.RequestHeaders = []HeaderRule{*legacy}
		}
	}
	if m.Capabilities, err = parseCapabilities(raw.Capabilities); err != nil {
		return nil, err
	}
	return m, nil
}

func parseNetwork(raw json.RawMessage, settings []Setting) ([]string, error) {
	out := []string{}
	if len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return out, nil
	}
	var perms struct {
		Network json.RawMessage `json:"network"`
	}
	if err := json.Unmarshal(raw, &perms); err != nil {
		return nil, errors.New("permissions 必须是对象")
	}
	if len(perms.Network) == 0 || string(bytes.TrimSpace(perms.Network)) == "null" {
		return out, nil
	}
	var hosts []string
	if err := json.Unmarshal(perms.Network, &hosts); err != nil {
		return nil, errors.New("permissions.network 必须是字符串数组")
	}
	if len(hosts) > maxHosts {
		return nil, fmt.Errorf("permissions.network 最多 %d 项", maxHosts)
	}
	seen := map[string]bool{}
	for _, h := range hosts {
		if err := netguard.ValidEntry(h); err != nil {
			return nil, fmt.Errorf("permissions.network：%w", err)
		}
		if key, ok := netguard.SettingKey(h); ok {
			s, ok := settingIn(settings, key)
			if !ok {
				return nil, fmt.Errorf("permissions.network 的 %s 用到的设置不在 settings 里", h)
			}
			if s.Type != SettingURL {
				return nil, fmt.Errorf("permissions.network 的 %s 用到的设置的 type 必须是 url", h)
			}
		}
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	if seen[netguard.AnyHost] && len(out) > 1 {
		return nil, errors.New("permissions.network 写了 * 就不能再写别的")
	}
	return out, nil
}

func parseCapabilities(raw json.RawMessage) ([]source.Capability, error) {
	var list []any
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, nil
	}
	if len(list) > maxCapabilities {
		return nil, fmt.Errorf("capabilities 最多 %d 项", maxCapabilities)
	}
	var out []source.Capability
	seen := map[source.Capability]bool{}
	for _, v := range list {
		s, ok := v.(string)
		if !ok || len(s) > maxCapability {
			continue
		}
		c := source.Capability(strings.TrimSpace(s))
		if _, known := knownCapabilities[c]; !known || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out, nil
}

// Functions returns the exports the plugin must have: the four every
// plugin has and those of each capability the legacy capabilities field
// declares.
func (m *Manifest) Functions() []string {
	out := append([]string(nil), requiredFunctions...)
	for _, c := range m.Capabilities {
		for _, fn := range knownCapabilities[c] {
			if !slices.Contains(out, fn) {
				out = append(out, fn)
			}
		}
	}
	return out
}

// compareAppVersions compares YYYY.MDD.N versions segment by segment.
func compareAppVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(as), len(bs)) {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}
