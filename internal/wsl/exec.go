// Package wsl wraps wsl.exe and the Lxss registry to inspect and manage
// WSL distributions.
package wsl

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unicode/utf16"
)

// createNoWindow prevents wsl.exe from flashing a console window when it is
// started from a non-console context. It is harmless for console apps.
const createNoWindow = 0x08000000

func command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "wsl.exe", args...)
	cmd.Env = append(os.Environ(), "WSL_UTF8=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	return cmd
}

// Interactive builds a wsl.exe command meant to be attached to the user's
// terminal (no output capture, no hidden window).
func Interactive(args ...string) *exec.Cmd {
	cmd := exec.Command("wsl.exe", args...)
	cmd.Env = append(os.Environ(), "WSL_UTF8=1")
	return cmd
}

// decode converts wsl.exe output to a Go string. Most commands honour
// WSL_UTF8, but some code paths still emit UTF-16LE, so detect that.
func decode(b []byte) string {
	if len(b) >= 2 && bytes.Count(b, []byte{0}) > len(b)/4 {
		if b[0] == 0xFF && b[1] == 0xFE {
			b = b[2:]
		}
		u := make([]uint16, len(b)/2)
		for i := range u {
			u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
		}
		return string(utf16.Decode(u))
	}
	return string(b)
}

func clean(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	return strings.TrimSpace(s)
}

// Run executes wsl.exe with args and returns its combined output.
func Run(ctx context.Context, args ...string) (string, error) {
	cmd := command(ctx, args...)
	out, err := cmd.CombinedOutput()
	s := clean(decode(out))
	if err != nil {
		if s == "" {
			s = err.Error()
		}
		return s, errors.New(s)
	}
	return s, nil
}

// RunStream executes wsl.exe, feeding stdin (if not nil) and calling onLine
// for every output line (stdout and stderr merged).
func RunStream(ctx context.Context, stdin io.Reader, onLine func(string), args ...string) error {
	cmd := command(ctx, args...)
	cmd.Stdin = stdin
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	var last []string
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		sc.Split(scanLinesCR)
		for sc.Scan() {
			line := strings.TrimRight(decode(sc.Bytes()), "\r\n")
			if strings.TrimSpace(line) == "" {
				continue
			}
			last = append(last, line)
			if len(last) > 5 {
				last = last[1:]
			}
			if onLine != nil {
				onLine(line)
			}
		}
	}()
	err := cmd.Wait()
	pw.Close()
	<-done
	if err != nil {
		if len(last) > 0 {
			return errors.New(strings.Join(last, "\n"))
		}
		return err
	}
	return nil
}

// scanLinesCR splits on \n and on bare \r (progress output), so progress
// lines show up as they are printed.
func scanLinesCR(data []byte, atEOF bool) (int, []byte, error) {
	for i, c := range data {
		if c == '\n' || c == '\r' {
			return i + 1, data[:i], nil
		}
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// Script runs a POSIX shell script inside distro as user, passing the
// script via stdin so no quoting of the Windows command line is involved.
func Script(ctx context.Context, distro, user, script string, onLine func(string)) error {
	return RunStream(ctx, strings.NewReader(script), onLine,
		"-d", distro, "-u", user, "--cd", "/", "--exec", "/bin/sh", "-s")
}

// ScriptOutput is like Script but collects the output.
func ScriptOutput(ctx context.Context, distro, user, script string) (string, error) {
	var b strings.Builder
	err := Script(ctx, distro, user, script, func(l string) { b.WriteString(l); b.WriteByte('\n') })
	return strings.TrimSpace(b.String()), err
}
