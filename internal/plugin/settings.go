package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/giuem/ichiwa/internal/netguard"
	"github.com/giuem/ichiwa/internal/source"
)

// SettingType is how a setting is filled in (§4).
type SettingType string

const (
	SettingText     SettingType = "text"
	SettingPassword SettingType = "password"
	SettingBoolean  SettingType = "boolean"
	SettingSelect   SettingType = "select"
	SettingURL      SettingType = "url"
)

// SettingOption is a choice of a select setting.
type SettingOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Setting is an item of the manifest's settings: what the user fills in
// on the sources page, and the plugin reads with host.setting (§4).
type Setting struct {
	Key         string          `json:"key"`
	Label       string          `json:"label"`
	Help        string          `json:"help,omitempty"`
	Link        string          `json:"link,omitempty"`
	Type        SettingType     `json:"type"`
	Placeholder string          `json:"placeholder,omitempty"`
	Options     []SettingOption `json:"options,omitempty"`
	Required    bool            `json:"required,omitempty"`
}

// Limits of settings (§4).
const (
	maxSettings         = 16
	maxSettingLabel     = 16
	maxSettingHelp      = 80
	maxSettingHolder    = 40
	maxSettingOptions   = 32
	maxSettingOptionLen = 64
	maxSettingLink      = 512
	// MaxSettingValue bounds the bytes of one value, and
	// MaxSettingsBytes those of all the values of a plugin.
	MaxSettingValue  = 2048
	MaxSettingsBytes = 64 << 10
)

var settingKeyPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,31}$`)

func parseSettings(raw json.RawMessage) ([]Setting, error) {
	if len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, errors.New("settings 必须是数组")
	}
	if len(items) > maxSettings {
		return nil, fmt.Errorf("settings 最多 %d 项", maxSettings)
	}
	var out []Setting
	seen := map[string]bool{}
	for i, item := range items {
		s, err := parseSetting(item)
		if err != nil {
			return nil, fmt.Errorf("settings 第 %d 项：%w", i+1, err)
		}
		if seen[s.Key] {
			return nil, fmt.Errorf("settings 的 key %q 重复", s.Key)
		}
		seen[s.Key] = true
		out = append(out, s)
	}
	return out, nil
}

func parseSetting(item json.RawMessage) (Setting, error) {
	var raw struct {
		Key         any             `json:"key"`
		Label       any             `json:"label"`
		Help        any             `json:"help"`
		Link        any             `json:"link"`
		Type        any             `json:"type"`
		Placeholder any             `json:"placeholder"`
		Options     json.RawMessage `json:"options"`
		Required    any             `json:"required"`
	}
	trimmed := bytes.TrimSpace(item)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return Setting{}, errors.New("不是对象")
	}
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return Setting{}, errors.New("格式错误")
	}
	var s Setting
	key, ok := raw.Key.(string)
	if !ok || !settingKeyPattern.MatchString(key) {
		return Setting{}, errors.New("key 只能用字母、数字和 _，以字母开头，不超过 32 个字符")
	}
	s.Key = key
	text := func(field string, v any, required bool, max int) (string, error) {
		if v == nil {
			if required {
				return "", fmt.Errorf("缺少 %s", field)
			}
			return "", nil
		}
		str, ok := v.(string)
		if !ok {
			return "", fmt.Errorf("%s 必须是字符串", field)
		}
		str = CleanText(str, 0)
		if required && str == "" {
			return "", fmt.Errorf("%s 不能为空", field)
		}
		if utf8.RuneCountInString(str) > max {
			return "", fmt.Errorf("%s 不能超过 %d 个字", field, max)
		}
		return str, nil
	}
	var err error
	if s.Label, err = text("label", raw.Label, true, maxSettingLabel); err != nil {
		return Setting{}, err
	}
	if s.Help, err = text("help", raw.Help, false, maxSettingHelp); err != nil {
		return Setting{}, err
	}
	if s.Placeholder, err = text("placeholder", raw.Placeholder, false, maxSettingHolder); err != nil {
		return Setting{}, err
	}
	if raw.Link != nil {
		link, ok := raw.Link.(string)
		if !ok {
			return Setting{}, errors.New("link 必须是字符串")
		}
		u, err := url.Parse(strings.TrimSpace(link))
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(link) > maxSettingLink {
			return Setting{}, errors.New("link 必须是 https 地址")
		}
		s.Link = u.String()
	}
	s.Required = raw.Required == true
	typ, _ := raw.Type.(string)
	s.Type = SettingType(strings.TrimSpace(typ))
	switch s.Type {
	case SettingText, SettingPassword, SettingBoolean, SettingURL:
	case SettingSelect:
		if s.Options = parseOptions(raw.Options); s.Options == nil {
			s.Type = SettingText // options not fit: a text (§4)
		}
	default:
		s.Type = SettingText
	}
	return s, nil
}

// parseOptions reads the options of a select, nil when they are not fit:
// 1 to 32 items, values and labels strings, neither repeated, labels not
// empty, values without spaces around.
func parseOptions(raw json.RawMessage) []SettingOption {
	var items []struct {
		Value any `json:"value"`
		Label any `json:"label"`
	}
	if json.Unmarshal(raw, &items) != nil || len(items) == 0 || len(items) > maxSettingOptions {
		return nil
	}
	var out []SettingOption
	values, labels := map[string]bool{}, map[string]bool{}
	for _, it := range items {
		v, ok1 := it.Value.(string)
		l, ok2 := it.Label.(string)
		if !ok1 || !ok2 {
			return nil
		}
		l = CleanText(l, 0)
		// A value is kept as given; what the user picks is trimmed
		// (CheckValue), so a value with spaces around could never be.
		if l == "" || utf8.RuneCountInString(l) > maxSettingOptionLen || len(v) > MaxSettingValue || !singleLine(v) ||
			v != strings.TrimSpace(v) ||
			values[v] || labels[l] {
			return nil
		}
		values[v], labels[l] = true, true
		out = append(out, SettingOption{Value: v, Label: l})
	}
	return out
}

// singleLine reports whether s has no control characters: a value may go
// into a request header.
func singleLine(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// SettingByKey is the setting key of the manifest.
func (m *Manifest) SettingByKey(key string) (Setting, bool) {
	for _, s := range m.Settings {
		if s.Key == key {
			return s, true
		}
	}
	return Setting{}, false
}

// CheckValue checks v as the value of s and returns it as kept: "" for
// none; a url without its trailing "/" (§4).
func (s Setting) CheckValue(v string) (string, error) {
	if s.Type != SettingPassword {
		v = strings.TrimSpace(v)
	}
	if v == "" {
		return "", nil
	}
	if len(v) > MaxSettingValue {
		return "", fmt.Errorf("不能超过 %d 个字节", MaxSettingValue)
	}
	if !singleLine(v) {
		return "", errors.New("不能有换行或控制字符")
	}
	switch s.Type {
	case SettingBoolean:
		if v != "true" && v != "false" {
			return "", errors.New("只能是 true 或 false")
		}
	case SettingSelect:
		for _, o := range s.Options {
			if o.Value == v {
				return v, nil
			}
		}
		return "", errors.New("不是可选的值")
	case SettingURL:
		if _, err := netguard.ParseServer(v); err != nil {
			return "", err
		}
		u, err := url.Parse(v)
		if err != nil || u.Opaque != "" {
			return "", errors.New("不是有效的地址")
		}
		v = strings.TrimRight(v, "/")
		if strings.HasSuffix(v, ":") { // "http://" alone
			return "", errors.New("地址里没有有效的主机名")
		}
	}
	return v, nil
}

// Settings keeps the values of a plugin's settings, the plugin's own data
// (§4): with a path saved there as JSON after every change, without one
// in memory. It is safe for concurrent use.
type Settings struct {
	mu     sync.Mutex
	path   string
	values map[string]string
}

// OpenSettings loads the settings saved at path, or none; "" keeps them
// in memory only.
func OpenSettings(path string) *Settings {
	return &Settings{path: path, values: readSettings(path)}
}

// readSettings reads the values saved at path, none when there are none
// or they do not read.
func readSettings(path string) map[string]string {
	values := map[string]string{}
	if path == "" {
		return values
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return values
	}
	var m map[string]string
	if json.Unmarshal(data, &m) != nil {
		return values
	}
	size := 0
	for k, v := range m {
		if !settingKeyPattern.MatchString(k) || len(v) > MaxSettingValue || size+len(k)+len(v) > MaxSettingsBytes {
			continue
		}
		values[k] = v
		size += len(k) + len(v)
	}
	return values
}

// Get is the value kept for key, "" for none.
func (s *Settings) Get(key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.values[key]
}

// Values is a copy of the values kept.
func (s *Settings) Values() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(s.values))
	for k, v := range s.values {
		out[k] = v
	}
	return out
}

// Set keeps value for key, "" taking it away, and saves. What is saved
// is read again first: the developer mode's plugin and the installed one
// of its id share the file, and neither loses what the other kept.
func (s *Settings) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		if _, err := os.Stat(s.path); err == nil {
			s.values = readSettings(s.path)
		}
	}
	old, had := s.values[key]
	if value == "" {
		delete(s.values, key)
	} else {
		s.values[key] = value
	}
	size := 0
	for k, v := range s.values {
		size += len(k) + len(v)
	}
	var err error
	if size > MaxSettingsBytes {
		err = fmt.Errorf("设置总共不能超过 %d KiB", MaxSettingsBytes>>10)
	} else {
		err = s.save()
	}
	if err != nil {
		if had {
			s.values[key] = old
		} else {
			delete(s.values, key)
		}
	}
	return err
}

// Detach stops saving, as Storage.Detach.
func (s *Settings) Detach() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = ""
}

func (s *Settings) save() error {
	if s.path == "" {
		return nil
	}
	data, err := json.Marshal(s.values)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return errors.New("设置保存失败")
	}
	return nil
}

// settingOf is the value of the setting key of the plugin of manifest m:
// "" when m has no such setting, or the value kept is not fit for it
// now, as after an update changed the setting.
func (p *Plugin) settingOf(m *Manifest, key string) string {
	s, ok := m.SettingByKey(key)
	if !ok {
		return ""
	}
	v, err := s.CheckValue(p.settings.Get(key))
	if err != nil {
		return ""
	}
	return v
}

// Setting is the value of the plugin's setting key, "" when it has none.
func (p *Plugin) Setting(key string) string { return p.settingOf(p.Manifest(), key) }

// SettingValues are the values of the plugin's settings, by key: those
// filled in and fit.
func (p *Plugin) SettingValues() map[string]string { return p.settingValues(p.Manifest()) }

func (p *Plugin) settingValues(m *Manifest) map[string]string {
	out := map[string]string{}
	for _, s := range m.Settings {
		if v := p.settingOf(m, s.Key); v != "" {
			out[s.Key] = v
		}
	}
	return out
}

// SetSetting keeps value for the plugin's setting key, "" for none, once
// it is fit (§4); it returns the value as kept. The calls under way go
// on with the values they started with.
func (p *Plugin) SetSetting(key, value string) (string, error) {
	s, ok := p.Manifest().SettingByKey(key)
	if !ok {
		return "", fmt.Errorf("插件没有设置 %q", key)
	}
	v, err := s.CheckValue(value)
	if err != nil {
		return "", fmt.Errorf("%s：%w", s.Label, err)
	}
	if err := p.settings.Set(key, v); err != nil {
		return "", err
	}
	return v, nil
}

// MissingSettings are the required settings of the plugin not filled in.
func (p *Plugin) MissingSettings() []Setting {
	m := p.Manifest()
	var out []Setting
	for _, s := range m.Settings {
		if s.Required && p.settingOf(m, s.Key) == "" {
			out = append(out, s)
		}
	}
	return out
}

// NeedsSetup reports whether a required setting of the plugin is not
// filled in: until it is, the host calls none of its functions (§14).
func (p *Plugin) NeedsSetup() bool { return len(p.MissingSettings()) > 0 }

// SetupMessage is what the user reads of a source whose required
// settings are not filled in.
const SetupMessage = "填好设置后才能浏览"

// ready is the error of a call the plugin cannot take yet: a setup error
// while a required setting is not filled in.
func (p *Plugin) ready() error {
	if p.NeedsSetup() {
		return source.NewError(source.ErrSetup, SetupMessage, nil)
	}
	return nil
}
