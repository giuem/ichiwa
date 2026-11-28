package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"runtime/metrics"
	"sort"
	"time"
)

// Checking a package that is not the user's own runs in a child process:
// the compiler of moejs recurses on the operators of an expression, and
// a few kilobytes of zip holding 1**1**…**1 overflow the stack of the Go
// runtime, which no recover catches, or take a gigabyte in stacks that
// CompileMemory does not count. The child is this same executable,
// started with childEnv set; package plugin's init then checks the
// package it reads from its standard input and exits, before main runs.
// Only once the child passes it does the package compile in this
// process.

const (
	childEnv = "ICHIWA_PLUGIN_CHECK_CHILD"
	// childMemory bounds all the memory the child takes, stacks
	// included; childStack bounds one goroutine's stack.
	childMemory = 512 << 20
	childStack  = 64 << 20
	// childTimeout bounds the child: the compile's own timeout, and
	// some to start.
	childTimeout = compileTimeout + 10*time.Second
)

// errTooComplex is a package whose check took the child down.
var errTooComplex = errors.New("插件代码太大或太复杂，一集检查不了")

type childResult struct {
	Error string `json:"error,omitempty"`
}

func init() {
	if os.Getenv(childEnv) != "1" {
		return
	}
	os.Exit(serveChild(os.Stdin, os.Stdout))
}

// serveChild checks the zip on in and writes how it went to out.
func serveChild(in io.Reader, out io.Writer) int {
	debug.SetMaxStack(childStack)
	go watchMemory(childMemory, func() { os.Exit(3) })
	data, err := io.ReadAll(io.LimitReader(in, MaxZipBytes+MaxUnpackedBytes+1))
	if err != nil {
		return 2
	}
	var res childResult
	pkg, err := readZip(data, os.Getenv(childEnv+"_APP"), MaxZipBytes+MaxUnpackedBytes)
	if err == nil {
		_, err = compile(pkg)
	}
	if err != nil {
		res.Error = err.Error()
	}
	if json.NewEncoder(out).Encode(res) != nil {
		return 2
	}
	return 0
}

// watchMemory calls over once the process maps more than limit bytes.
func watchMemory(limit uint64, over func()) {
	s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}}
	for {
		metrics.Read(s)
		if s[0].Value.Kind() == metrics.KindUint64 && s[0].Value.Uint64() > limit {
			over()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// checkIsolated compiles pkg in a child process, and reports whether it
// compiles there: an error of the package's, or errTooComplex when the
// child died of it.
func checkIsolated(pkg *Package, appVersion string) error {
	zipped, err := zipFiles(pkg.Files, zip.Store)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), childTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = append(os.Environ(), childEnv+"=1", childEnv+"_APP="+appVersion)
	cmd.Stdin = bytes.NewReader(zipped)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return errTooComplex
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return errTooComplex
		}
		return fmt.Errorf("检查插件失败：%w", err)
	}
	var res childResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		return errTooComplex
	}
	if res.Error != "" {
		return errors.New(res.Error)
	}
	return nil
}

// zipFiles writes files as a zip.
func zipFiles(files map[string][]byte, method uint16) ([]byte, error) {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		h := &zip.FileHeader{Name: n, Method: method}
		h.SetMode(0o644)
		w, err := zw.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(files[n]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CheckPackage compiles a package that is not the user's own without
// running it: first in a child process, then here.
func CheckPackage(pkg *Package, appVersion string) error {
	if err := checkIsolated(pkg, appVersion); err != nil {
		return fmt.Errorf("插件代码有错：%w", err)
	}
	if _, err := compile(pkg); err != nil {
		return fmt.Errorf("插件代码有错：%w", err)
	}
	return nil
}
