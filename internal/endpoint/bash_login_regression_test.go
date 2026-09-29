//go:build linux

package endpoint

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// Compare actual PTYs, not launch arguments or generated script text. Each
// case first runs ordinary Bash --login against the same disposable profiles.
// The old integrated shell reaches its prompt but takes the non-login branch.
func TestBashPTYLoginIdentityAndStartupState(t *testing.T) {
	for _, transport := range []string{"local", "ssh"} {
		for _, state := range []string{"unset", "empty", "literal"} {
			t.Run(transport+"/"+state, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("HOME", home)
				for _, name := range []string{"ENV", "HISTFILE", "BASHOPTS", "SHELLOPTS", "POSIXLY_CORRECT"} {
					t.Setenv(name, "")
					if err := os.Unsetenv(name); err != nil {
						t.Fatal(err)
					}
				}
				profileName := ".bash_profile"
				if state == "empty" {
					profileName = ".bash_login"
					t.Setenv("ENV", "")
					t.Setenv("HISTFILE", "")
				} else if state == "literal" {
					profileName = ".profile"
					t.Setenv("ENV", "literal ' \" $HOME $(touch DRAGFM_ENV_EVALUATED)\n\n")
					t.Setenv("HISTFILE", filepath.Join(home, "custom history"))
					t.Setenv("BASHOPTS", "inherit_errexit")
				}
				// The ENV loader must expand the variable once, not interpret
				// shell syntax embedded in the actual temporary pathname.
				temporary := filepath.Join(home, "tmp ' \" $(touch DRAGFM_PATH_EVALUATED)")
				if err := os.Mkdir(temporary, 0700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("TMPDIR", temporary)
				write := func(name, body string) {
					t.Helper()
					if err := os.WriteFile(filepath.Join(home, name), []byte(body), 0600); err != nil {
						t.Fatal(err)
					}
				}
				write(profileName, `DRAGFM_PROFILE_COUNT=$((${DRAGFM_PROFILE_COUNT:-0}+1))
DRAGFM_PROFILE_PID=$$
DRAGFM_PROFILE_LOGIN=no
shopt -q login_shell && DRAGFM_PROFILE_LOGIN=yes
DRAGFM_PROFILE_POSIX=no
[[ -o posix ]] && DRAGFM_PROFILE_POSIX=yes
DRAGFM_PROFILE_INHERIT=no
shopt -q inherit_errexit && DRAGFM_PROFILE_INHERIT=yes
DRAGFM_PROFILE_ENV_SET=${ENV+set}
DRAGFM_PROFILE_ENV=${ENV-}
DRAGFM_PROFILE_HISTFILE=$HISTFILE
DRAGFM_PROFILE_HELPERS=$(compgen -v __DRAGFM_BASH_)
ENV='profile-chosen literal $HOME'
HISTFILE=$HOME/profile-history
if [[ $DRAGFM_PROFILE_INHERIT = yes ]]; then shopt -u inherit_errexit; else shopt -s inherit_errexit; fi
PATH=/usr/bin:/bin
. "$HOME/.bashrc"
dragfm_login_function(){ printf '\nFUNCTION=%s\n' retained; }
alias dragfm_login_alias='printf "\nALIAS=%s\n" retained'
shopt -s extglob
trap 'printf "exit:%s\n" "$$" >> "$HOME/logout-events"' EXIT
`)
				for _, lower := range []string{".bash_login", ".profile"} {
					if lower == profileName {
						continue
					}
					if profileName == ".bash_profile" || profileName == ".bash_login" && lower == ".profile" {
						write(lower, "DRAGFM_WRONG_PROFILE=loaded\n")
					}
				}
				write(".bashrc", `DRAGFM_RC_COUNT=$((${DRAGFM_RC_COUNT:-0}+1))
if ! shopt -q login_shell; then PATH=/wrong-nonlogin-branch:$PATH; fi
PS1='dragfm-login-ready> '
PROMPT_COMMAND=('DRAGFM_PROMPT_STATUS=$?' 'DRAGFM_SECOND_PROMPT=retained')
`)
				write(".bash_logout", `printf 'logout:%s\n' "$$" >> "$HOME/logout-events"
`)
				// BASH_ENV/ENV value inspection is data only; never eval it.
				command := `false
printf '\nSTATE=%s|%s|%s|%s|%s|%s|%s|%s\n' "$DRAGFM_PROFILE_LOGIN" "$DRAGFM_PROFILE_POSIX" "$DRAGFM_PROFILE_INHERIT" "$DRAGFM_PROFILE_COUNT" "$DRAGFM_RC_COUNT" "$DRAGFM_PROMPT_STATUS" "$DRAGFM_SECOND_PROMPT" "$PATH"
printf '\nENVSET=%s\nENV=' "$DRAGFM_PROFILE_ENV_SET"; printf '%s' "$DRAGFM_PROFILE_ENV" | base64 -w0; printf '\n'
printf '\nHISTFILE=%s\nHELPERS=%s\n' "$DRAGFM_PROFILE_HISTFILE" "$DRAGFM_PROFILE_HELPERS"
printf '\nFINAL=%s|%s|%s\n' "${ENV-}" "$HISTFILE" "${DRAGFM_WRONG_PROFILE-}"
if shopt -q inherit_errexit; then printf '\nINHERIT=yes\n'; else printf '\nINHERIT=no\n'; fi
if printenv HISTFILE >/dev/null; then printf '\nHISTEXPORT=yes\n'; else printf '\nHISTEXPORT=no\n'; fi
[[ $$ = $DRAGFM_PROFILE_PID ]] && printf '\nSAME_PROCESS=yes\n'
[[ ! -o posix ]] && printf '\nBASH_MODE=yes\n'
shopt -q extglob && printf '\nOPTION=retained\n'
dragfm_login_function
dragfm_login_alias
mkdir -p "$HOME/after cd"
cd "$HOME/after cd"
printf '\nCWD=%s\n' "$PWD"
exit
`
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				native := exec.Command("/bin/bash", "--login", "-i")
				native.Dir = home
				native.Env = append(os.Environ(), "TERM=xterm-256color")
				file, err := pty.StartWithSize(native, &pty.Winsize{Rows: 24, Cols: 160})
				if err != nil {
					t.Fatal(err)
				}
				reference := &localPTY{file: file, command: native, done: make(chan struct{})}
				go func() { reference.waitErr = native.Wait(); close(reference.done) }()
				defer reference.Close()
				expected := collectBashLoginExit(t, ctx, reference, "dragfm-login-ready> ", command)
				var provider PTYProvider = NewLocal()
				if transport == "ssh" {
					_, route := startIntegrationSSHServer(t, true)
					remote, err := DialSSH(ctx, "login-fixture", "", route)
					if err != nil {
						t.Fatal(err)
					}
					defer remote.Close()
					provider = remote
				}
				session, err := provider.OpenPTY(ctx, home, "/bin/bash", 24, 160)
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				actual := collectBashLoginExit(t, ctx, session, "\a", command)
				for _, name := range []string{"STATE", "ENVSET", "ENV", "HISTFILE", "HISTEXPORT", "HELPERS", "FINAL", "INHERIT", "SAME_PROCESS", "BASH_MODE", "OPTION", "FUNCTION", "ALIAS", "CWD"} {
					want, got := bashProbeRecord(t, expected, name), bashProbeRecord(t, actual, name)
					if got != want {
						t.Errorf("BASH_LOGIN_STATE_MISMATCH %s: got %q, ordinary login %q", name, got, want)
					}
				}
				if !strings.HasPrefix(bashProbeRecord(t, expected, "STATE"), "yes|no|") {
					t.Fatal("ordinary login fixture did not establish native login identity")
				}
				paths := make(map[string]bool)
				prefix := "\x1b]777;dragfm-cwd=v1;" + session.CWDNonce() + ";"
				for _, part := range strings.Split(actual, prefix)[1:] {
					end := strings.IndexByte(part, '\a')
					if end < 0 {
						t.Fatal("incomplete cwd frame")
					}
					decoded, err := base64.StdEncoding.DecodeString(part[:end])
					if err != nil {
						t.Fatal(err)
					}
					paths[string(decoded)] = true
				}
				if !paths[home] || !paths[filepath.Join(home, "after cd")] {
					t.Fatal("integrated shell did not report initial and changed cwd")
				}
				logout, err := os.ReadFile(filepath.Join(home, "logout-events"))
				if err != nil {
					t.Fatal(err)
				}
				if strings.Count(string(logout), "logout:") != 2 || strings.Count(string(logout), "exit:") != 2 {
					t.Errorf("BASH_LOGIN_STATE_MISMATCH logout: got %q", logout)
				}
				for _, name := range []string{"DRAGFM_ENV_EVALUATED", "DRAGFM_PATH_EVALUATED"} {
					if _, err := os.Stat(filepath.Join(home, name)); !os.IsNotExist(err) {
						t.Fatalf("startup interpreted literal data as code: %s: %v", name, err)
					}
				}
			})
		}
	}
}

// Wait for real EOF and the shell's Wait result, not a marker printed before
// exit: only normal exit proves Bash ran logout and the user's EXIT trap.
func collectBashLoginExit(t *testing.T, ctx context.Context, session PTYSession, ready, command string) string {
	t.Helper()
	type result struct {
		output string
		err    error
	}
	done := make(chan result, 1)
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
		done <- result{output.String(), session.Wait()}
	}()
	select {
	case finished := <-done:
		if finished.err != nil {
			t.Fatalf("Bash did not exit normally: %v; %q", finished.err, finished.output)
		}
		return finished.output
	case <-ctx.Done():
		t.Fatal("Bash login probe did not finish: ", ctx.Err())
		return ""
	}
}

func bashProbeRecord(t *testing.T, output, name string) string {
	t.Helper()
	prefix := "\r\n" + name + "="
	start := strings.Index(output, prefix)
	if start < 0 {
		t.Fatalf("Bash probe record %s missing: %q", name, output)
	}
	value := output[start+len(prefix):]
	end := strings.Index(value, "\r\n")
	if end < 0 {
		t.Fatalf("Bash probe record %s incomplete: %q", name, output)
	}
	return value[:end]
}
