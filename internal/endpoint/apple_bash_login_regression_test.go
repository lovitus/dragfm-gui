//go:build darwin

package endpoint

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppleBashLoginProfileRetainsLoginIdentity(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".bash_profile"), []byte("export DRAGFM_APPLE_PROFILE=loaded\n. \"$HOME/.bashrc\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("if shopt -q login_shell; then DRAGFM_APPLE_LOGIN=yes; else DRAGFM_APPLE_LOGIN=no; fi\nPS1='apple-login> '\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	for _, name := range []string{"POSIXLY_CORRECT", "SHELLOPTS"} {
		value, present := os.LookupEnv(name)
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if present {
				_ = os.Setenv(name, value)
			} else {
				_ = os.Unsetenv(name)
			}
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	session, err := NewLocal().OpenPTY(ctx, home, "/bin/bash", 24, 120)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	output := collectAppleBashLoginExit(t, ctx, session, "apple-login> ",
		"printf '\\nAPPLE_PROFILE=%s|APPLE_LOGIN=%s\\n' \"$DRAGFM_APPLE_PROFILE\" \"$DRAGFM_APPLE_LOGIN\"\nexit\n")
	if !strings.Contains(output, "\r\nAPPLE_PROFILE=loaded|APPLE_LOGIN=yes\r\n") {
		t.Fatalf("Apple Bash did not retain login profile identity: %q", output)
	}
}

func collectAppleBashLoginExit(t *testing.T, ctx context.Context, session PTYSession, ready, command string) string {
	t.Helper()
	done := make(chan struct {
		output string
		err    error
	}, 1)
	go func() {
		var output bytes.Buffer
		buffer := make([]byte, 4096)
		sent := false
		for output.Len() < 128<<10 {
			n, err := session.Output().Read(buffer)
			output.Write(buffer[:n])
			if !sent && strings.Contains(output.String(), ready) {
				sent = true
				if _, writeErr := io.WriteString(session.Input(), command); writeErr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		done <- struct {
			output string
			err    error
		}{output: output.String(), err: session.Wait()}
	}()
	select {
	case result := <-done:
		if result.err != nil {
			t.Fatalf("Apple Bash did not exit normally: %v; %q", result.err, result.output)
		}
		return result.output
	case <-ctx.Done():
		t.Fatal("Apple Bash login probe did not finish: ", ctx.Err())
		return ""
	}
}
