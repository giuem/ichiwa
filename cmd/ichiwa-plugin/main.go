// Command ichiwa-plugin helps write source plugins for 一集 (Ichiwa):
//
//	ichiwa-plugin check <folder|zip>             check the manifest, the files and the exports
//	ichiwa-plugin call <folder|zip> <function> [JSON]
//	                                             call a function in the same sandbox as the app,
//	                                             print what the app gets and the log
//	ichiwa-plugin pack <folder> [-o plugin.zip]  check and pack the folder
//
// See docs/plugin-development.md.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"strings"

	"rsc.io/qr"

	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

const usage = `用法：
  ichiwa-plugin check <目录或 zip>
      检查清单、文件和导出的函数，不运行代码。
  ichiwa-plugin call [-raw] [-setting key=value]… [-storage 文件] [-cache 文件] <目录或 zip> <函数> ['<JSON 参数>']
      在和一集相同的沙箱里调用一个函数，打印一集收到的结果和插件日志。
      -raw 打印插件返回的原始 JSON，不经过一集的检查和清洗。
      -setting 设置项的值，和用户在片源管理里填的一样检查；可以写多次。
               必填的设置没给时，一集不调用插件，这里也一样。
      -storage 把 host.storage 存到这个文件，多次调用之间保留；不给就只在内存里。
      -cache   把 host.cache 存到这个文件（连同过期时间），多次调用之间保留，
               用来复现锁、续页这类跨调用的行为；不给就每次都是空的。
  ichiwa-plugin pack [-o plugin.zip] <目录>
      检查并打包成 plugin.zip。

函数：navigation collection media play search searchHome suggest danmaku refresh account signIn signOut
      signIn 的二维码和说明打印在终端里，host.openURL 打印要打开的网址；
      host.webSignIn 在命令行里不能用，请在一集的开发者模式里试。
      登录要保留到下一次调用时，给 -storage。
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "check":
		err = check(os.Args[2:], os.Stdout)
	case "call":
		err = call(os.Args[2:], os.Stdout, os.Stderr)
	case "pack":
		err = pack(os.Args[2:], os.Stdout)
	case "help", "-h", "--help":
		fmt.Print(usage)
		return
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(1)
	}
}

// appVersion is empty: the tool checks no minAppVersion against itself.
const appVersion = ""

func check(args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("用法：ichiwa-plugin check <目录或 zip>")
	}
	pkg, err := plugin.Check(args[0], appVersion)
	if err != nil {
		return err
	}
	m := pkg.Manifest
	fmt.Fprintf(out, "%s %s（%s）\n", m.Name, m.Version, m.ID)
	if m.Description != "" {
		fmt.Fprintln(out, m.Description)
	}
	p, err := plugin.New(pkg, plugin.Options{AppVersion: appVersion})
	if err != nil {
		return err
	}
	var caps []string
	for _, c := range p.Info().Capabilities {
		caps = append(caps, string(c))
	}
	fmt.Fprintf(out, "能力：%s\n", strings.Join(orNone(caps), "、"))
	var hosts []string
	for _, h := range m.Network {
		hosts = append(hosts, plugin.PermissionLabel(h, m))
	}
	fmt.Fprintf(out, "能访问的主机：%s\n", strings.Join(orNone(hosts), "、"))
	for _, r := range m.RequestHeaders {
		var names []string
		for _, h := range r.Headers {
			names = append(names, h.Name)
		}
		fmt.Fprintf(out, "请求头：%s 的 %s 带 %s\n", strings.Join(r.Hosts, "、"), strings.Join(r.Kinds, "、"), strings.Join(names, "、"))
	}
	for _, st := range m.Settings {
		line := fmt.Sprintf("设置：%s（%s，%s）", st.Key, st.Label, st.Type)
		if st.Required {
			line += "，必填"
		}
		fmt.Fprintln(out, line)
	}
	fmt.Fprintln(out, "检查通过")
	return nil
}

// settingFlags are the -setting key=value of call, in order.
type settingFlags []string

func (s *settingFlags) String() string { return strings.Join(*s, ",") }
func (s *settingFlags) Set(v string) error {
	if !strings.Contains(v, "=") {
		return fmt.Errorf("-setting 要写成 key=value：%q", v)
	}
	*s = append(*s, v)
	return nil
}

func orNone(s []string) []string {
	if len(s) == 0 {
		return []string{"（无）"}
	}
	return s
}

func call(args []string, out, logOut io.Writer) (callErr error) {
	fs := flag.NewFlagSet("call", flag.ContinueOnError)
	fs.SetOutput(logOut)
	raw := fs.Bool("raw", false, "")
	storage := fs.String("storage", "", "")
	cacheFile := fs.String("cache", "", "")
	var settings settingFlags
	fs.Var(&settings, "setting", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) < 2 || len(rest) > 3 {
		return errors.New("用法：ichiwa-plugin call <目录或 zip> <函数> ['<JSON 参数>']")
	}
	opts := plugin.Options{AppVersion: appVersion}
	var dataDir string
	if *storage != "" {
		dataDir = filepath.Dir(*storage)
	}
	p, err := plugin.Open(rest[0], opts)
	if err != nil {
		return err
	}
	if dataDir != "" {
		p.UseStorage(plugin.OpenStorage(*storage))
	}
	// The settings live in memory only: they are given each time.
	p.UseSettings(plugin.OpenSettings(""))
	for _, kv := range settings {
		k, v, _ := strings.Cut(kv, "=")
		if _, err := p.SetSetting(k, v); err != nil {
			return err
		}
	}
	if *cacheFile != "" {
		c, err := plugin.LoadCache(*cacheFile)
		if err != nil {
			return err
		}
		p.UseCache(c)
		// A cache not saved fails the run, so that the next doesn't
		// silently start without it.
		defer func() {
			if err := c.Save(*cacheFile); err != nil {
				err = fmt.Errorf("保存 host.cache 失败：%w", err)
				if callErr != nil {
					fmt.Fprintln(logOut, err)
				} else {
					callErr = err
				}
			}
		}()
	}
	fn := rest[1]
	var arg json.RawMessage
	if len(rest) == 3 {
		arg = json.RawMessage(rest[2])
		if !json.Valid(arg) {
			return errors.New("参数不是有效的 JSON")
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx = source.WithSignInHost(ctx, terminalSignIn{out: logOut})
	stopLogs := p.Logs().Watch(func(e plugin.LogEntry) { fmt.Fprintln(logOut, e.String()) })
	defer stopLogs()

	var result any
	if *raw {
		// Raw, the call is not checked, but not made either while a
		// required setting is missing, as in the app (§14).
		var a any
		if arg != nil {
			a = arg
		}
		if p.NeedsSetup() {
			err = source.NewError(source.ErrSetup, plugin.SetupMessage, nil)
		} else {
			result, err = p.Call(ctx, fn, a)
		}
	} else {
		result, err = callSource(ctx, p, fn, arg)
	}
	if err != nil {
		var se *source.Error
		if errors.As(err, &se) {
			msg := fmt.Sprintf("%s：%s", se.Code, se.Error())
			if se.RetryAfter > 0 {
				msg += fmt.Sprintf("（%v 后重试）", se.RetryAfter)
			}
			if !isNil(result) {
				// A page and an error: the list failed (§6).
				printJSON(out, result)
				return fmt.Errorf("列表部分失败 %s", msg)
			}
			return errors.New(msg)
		}
		return err
	}
	return printJSON(out, result)
}

func isNil(v any) bool {
	rv := reflect.ValueOf(v)
	return !rv.IsValid() || rv.Kind() == reflect.Pointer && rv.IsNil() || rv.Kind() == reflect.Slice && rv.IsNil()
}

func printJSON(out io.Writer, v any) error {
	if r, ok := v.(json.RawMessage); ok {
		var a any
		if json.Unmarshal(r, &a) == nil {
			v = a
		}
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// callSource calls fn through the source.Source adapter, so the output
// is what the app gets: checked and cleaned (§6).
func callSource(ctx context.Context, p *plugin.Plugin, fn string, arg json.RawMessage) (any, error) {
	decode := func(v any) error {
		if arg == nil {
			return nil
		}
		return json.Unmarshal(arg, v)
	}
	switch fn {
	case "navigation":
		return p.Navigation(ctx)
	case "collection":
		var r source.CollectionRequest
		if err := decode(&r); err != nil {
			return nil, err
		}
		return p.Collection(ctx, r)
	case "media":
		var r struct {
			ID string `json:"id"`
		}
		if err := decode(&r); err != nil {
			return nil, err
		}
		return p.Media(ctx, r.ID)
	case "play":
		r := source.PlayRequest{Prefer: source.PlayPrefer{MaxHeight: 1080, HEVC: true}}
		if err := decode(&r); err != nil {
			return nil, err
		}
		return p.Play(ctx, r)
	case "search":
		var r source.SearchRequest
		if err := decode(&r); err != nil {
			return nil, err
		}
		return p.Search(ctx, r)
	case "searchHome":
		return p.SearchHome(ctx)
	case "suggest":
		var r struct {
			Query string `json:"query"`
		}
		if err := decode(&r); err != nil {
			return nil, err
		}
		return p.Suggest(ctx, r.Query)
	case "danmaku":
		var r source.DanmakuRequest
		if err := decode(&r); err != nil {
			return nil, err
		}
		return p.Danmaku(ctx, r)
	case "refresh":
		var r struct {
			IDs []string `json:"ids"`
		}
		if err := decode(&r); err != nil {
			return nil, err
		}
		return p.Refresh(ctx, r.IDs)
	case "account":
		return p.Account(ctx)
	case "signIn":
		return p.SignIn(ctx)
	case "signOut":
		return nil, p.SignOut(ctx)
	}
	return nil, fmt.Errorf("不认识的函数 %q", fn)
}

// terminalSignIn shows what signIn asks to in the terminal.
type terminalSignIn struct{ out io.Writer }

func (t terminalSignIn) Prompt(p source.SignInPrompt) {
	if p.QR != "" {
		fmt.Fprintln(t.out, terminalQR(p.QR))
		fmt.Fprintln(t.out, "二维码内容：", p.QR)
	}
	if p.Text != "" {
		fmt.Fprintln(t.out, p.Text)
	}
}

func (t terminalSignIn) OpenURL(url string) error {
	fmt.Fprintln(t.out, "在浏览器里打开：", url)
	return nil
}

func (terminalSignIn) WebSignIn(context.Context, source.WebSignIn) (string, error) {
	return "", errors.New("命令行不支持 host.webSignIn，请在一集的开发者模式里试")
}

// terminalQR draws text as a QR code of half blocks, two modules a
// character high, light modules drawn: for a terminal of light text on
// a dark background.
func terminalQR(text string) string {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "（二维码画不出来：" + err.Error() + "）"
	}
	light := func(x, y int) bool { return !code.Black(x, y) }
	var b strings.Builder
	for y := -2; y < code.Size+2; y += 2 {
		for x := -2; x < code.Size+2; x++ {
			top, bottom := light(x, y), light(x, y+1)
			switch {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func pack(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("pack", flag.ContinueOnError)
	output := fs.String("o", "plugin.zip", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("用法：ichiwa-plugin pack [-o plugin.zip] <目录>")
	}
	data, err := plugin.Pack(fs.Arg(0), appVersion)
	if err != nil {
		return err
	}
	if err := os.WriteFile(*output, data, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "已打包 %s（%d 字节）\n", *output, len(data))
	return nil
}
