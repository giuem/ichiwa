package plugin

import (
	"context"
	"errors"
	"fmt"
	"path"
	"runtime/metrics"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moejs"
)

// compileTimeout bounds compiling one package, whose source the host does
// not trust.
const compileTimeout = 20 * time.Second

// CompileMemory bounds the memory compiling one package may allocate.
// The memory limit of a call (§9) does not reach the compiler, and a few
// megabytes of source such as 1+1+…+1 would take a gigabyte to compile;
// a real plugin takes a few dozen times its source (Hongguo, 250 KiB of
// source, about 8 MiB).
const CompileMemory = 256 << 20

// compiling lets one package compile at a time, so that what the process
// allocates meanwhile is what the compile allocates.
var compiling sync.Mutex

// errCompileMemory is a compile that took more than CompileMemory.
var errCompileMemory = fmt.Errorf("编译插件用的内存超过 %d MiB，代码太大或太复杂", CompileMemory>>20)

// heapAllocs is the bytes the process has allocated so far.
func heapAllocs() uint64 {
	s := []metrics.Sample{{Name: "/gc/heap/allocs:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return s[0].Value.Uint64()
}

// budget is a context that also ends once the process has allocated
// more than its budget since it was made. The compiler asks its Err
// every thousand or so statements, operators or items, so a compile
// stops soon after it passes the budget.
type budget struct {
	context.Context
	start, limit uint64
}

func (b *budget) Err() error {
	if err := b.Context.Err(); err != nil {
		return err
	}
	if heapAllocs()-b.start > b.limit {
		return errCompileMemory
	}
	return nil
}

// compile compiles the entry module of pkg and the modules it imports,
// links them, and checks the functions every plugin exports (§5), without
// running any of it. Imports must be relative ("./" or "../") and stay
// inside the package. A .ts or .mts module is TypeScript, its types
// erased as it compiles (§4); the others are JavaScript.
func compile(pkg *Package) (*moejs.Module, error) {
	compiling.Lock()
	defer compiling.Unlock()
	tctx, cancel := context.WithTimeout(context.Background(), compileTimeout)
	defer cancel()
	ctx := &budget{Context: tctx, start: heapAllocs(), limit: CompileMemory}
	mods := map[string]*moejs.Module{}
	load := func(name string) (*moejs.Module, error) {
		if m, ok := mods[name]; ok {
			return m, nil
		}
		src, ok := pkg.Files[name]
		if !ok {
			return nil, fmt.Errorf("找不到模块 %s", name)
		}
		m, err := moejs.CompileWith(name, string(src), moejs.CompileOptions{Context: ctx, TypeScript: IsTypeScript(name)})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}
		mods[name] = m
		return m, nil
	}
	entry, err := load(pkg.Manifest.Main)
	if err != nil {
		return nil, err
	}
	linked, err := moejs.Link(entry, func(ref moejs.Referrer, spec string) (*moejs.Module, error) {
		name, err := resolveImport(ref.Name(), spec)
		if err != nil {
			return nil, err
		}
		return load(tsFile(pkg.Files, ref.Name(), name))
	})
	if err != nil {
		return nil, err
	}
	exports := linked.Exports()
	var missing []string
	for _, fn := range requiredFunctions {
		if !slices.Contains(exports, fn) {
			missing = append(missing, fn)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("没有导出 %s", strings.Join(missing, "、"))
	}
	return linked, nil
}

// IsTypeScript reports whether the module name is TypeScript: a .ts or
// .mts file.
func IsTypeScript(name string) bool {
	return strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".mts")
}

// IsCode reports whether the file name is a module of a plugin's code:
// JavaScript (.js, .mjs) or TypeScript (.ts, .mts).
func IsCode(name string) bool {
	return strings.HasSuffix(name, ".js") || strings.HasSuffix(name, ".mjs") || IsTypeScript(name)
}

// tsFile is the file a TypeScript module from imports as name, as tsc
// finds it: for name ending in ".js" (".mjs"), the ".ts" (".mts") file of
// that name first, then name itself (import "./util.js" of util.ts);
// for any other name, name itself, then with ".ts" or ".js" added
// (import "./util", import "./http.client" of http.client.ts). A
// JavaScript module imports name only.
func tsFile(files map[string][]byte, from, name string) string {
	if !IsTypeScript(from) {
		return name
	}
	var try []string
	switch {
	case strings.HasSuffix(name, ".js"):
		try = []string{strings.TrimSuffix(name, ".js") + ".ts", name}
	case strings.HasSuffix(name, ".mjs"):
		try = []string{strings.TrimSuffix(name, ".mjs") + ".mts", name}
	default:
		try = []string{name, name + ".ts", name + ".js"}
	}
	for _, t := range try {
		if _, ok := files[t]; ok {
			return t
		}
	}
	return name
}

// resolveImport resolves spec imported from the module named from.
func resolveImport(from, spec string) (string, error) {
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		return "", fmt.Errorf("只能用 ./ 或 ../ 开头的相对路径导入，不能导入 %q", spec)
	}
	if strings.ContainsAny(spec, `\?#`) {
		return "", fmt.Errorf("导入路径 %q 不合格", spec)
	}
	joined := path.Join(path.Dir(from), spec)
	if joined == ".." || strings.HasPrefix(joined, "../") || strings.HasPrefix(joined, "/") {
		return "", errors.New("不能导入插件包以外的模块")
	}
	if err := checkPath(joined); err != nil {
		return "", err
	}
	return joined, nil
}
