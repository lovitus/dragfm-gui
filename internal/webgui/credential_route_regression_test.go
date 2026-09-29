package webgui

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lovitus/dragfm-gui/internal/agentproto"
	"github.com/lovitus/dragfm-gui/internal/agentroute"
	"github.com/lovitus/dragfm-gui/internal/agentservice"
	"github.com/lovitus/dragfm-gui/internal/config"
	"github.com/lovitus/dragfm-gui/internal/configtext"
	"github.com/lovitus/dragfm-gui/internal/routespec"
	"github.com/lovitus/dragfm-gui/internal/vault"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Real loopback SSH/SFTP and direct-tcpip are used here. Only the listener's
// allowed forwarding destination differs from the controller's view, as it
// does when the target is reachable only from a relay. No user account, SSH
// agent, external address or credential is used by this regression fixture.
func passwordRouteFixture(t *testing.T, password string, forwarded map[string]string, executors ...func(ssh.Channel, string) int) (string, string) {
	t.Helper()
	return credentialRouteFixture(t, &ssh.ServerConfig{PasswordCallback: func(meta ssh.ConnMetadata, supplied []byte) (*ssh.Permissions, error) {
		if meta.User() == "tester" && string(supplied) == password {
			return nil, nil
		}
		return nil, errors.New("fixture authentication rejected")
	}}, forwarded, executors...)
}

func credentialRouteFixture(t *testing.T, policy *ssh.ServerConfig, forwarded map[string]string, executors ...func(ssh.Channel, string) int) (string, string) {
	t.Helper()
	if len(executors) > 3 {
		t.Fatal("fixture accepts command/PTY executors and an optional real SFTP server")
	}
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	policy.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	var wg sync.WaitGroup
	var mu sync.Mutex
	connections := make(map[net.Conn]bool)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			socket, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			connections[socket] = true
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { _ = socket.Close(); mu.Lock(); delete(connections, socket); mu.Unlock() }()
				_ = socket.SetDeadline(time.Now().Add(30 * time.Second))
				connection, channels, requests, err := ssh.NewServerConn(socket, policy)
				if err != nil {
					return
				}
				defer connection.Close()
				go ssh.DiscardRequests(requests)
				for incoming := range channels {
					if incoming.ChannelType() == "direct-tcpip" {
						var request struct {
							Host       string
							Port       uint32
							Origin     string
							OriginPort uint32
						}
						if ssh.Unmarshal(incoming.ExtraData(), &request) != nil {
							_ = incoming.Reject(ssh.Prohibited, "invalid fixture request")
							continue
						}
						address := forwarded[net.JoinHostPort(request.Host, strconv.Itoa(int(request.Port)))]
						if address == "" {
							_ = incoming.Reject(ssh.Prohibited, "not a fixture destination")
							continue
						}
						upstream, err := net.DialTimeout("tcp", address, time.Second)
						if err != nil {
							_ = incoming.Reject(ssh.ConnectionFailed, "fixture unavailable")
							continue
						}
						channel, requests, err := incoming.Accept()
						if err != nil {
							_ = upstream.Close()
							continue
						}
						go ssh.DiscardRequests(requests)
						wg.Add(2)
						go func() { defer wg.Done(); _, _ = io.Copy(upstream, channel); _ = upstream.Close(); _ = channel.Close() }()
						go func() { defer wg.Done(); _, _ = io.Copy(channel, upstream); _ = channel.Close(); _ = upstream.Close() }()
						continue
					}
					if incoming.ChannelType() != "session" {
						_ = incoming.Reject(ssh.UnknownChannelType, "unsupported fixture channel")
						continue
					}
					channel, requests, err := incoming.Accept()
					if err != nil {
						continue
					}
					wg.Add(1)
					go func() {
						defer wg.Done()
						defer channel.Close()
						usePTY := false
						for request := range requests {
							if request.Type == "pty-req" && len(executors) >= 2 {
								// Opt-in command fixtures can provide a real OS PTY.
								usePTY = true
								_ = request.Reply(true, nil)
								continue
							}
							if request.Type == "exec" && len(executors) != 0 {
								var payload struct{ Command string }
								if ssh.Unmarshal(request.Payload, &payload) != nil {
									_ = request.Reply(false, nil)
									continue
								}
								_ = request.Reply(true, nil)
								executor := executors[0]
								if usePTY {
									executor = executors[1]
								}
								status := executor(channel, payload.Command)
								_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(status)}))
								return
							}
							var subsystem struct{ Name string }
							if request.Type != "subsystem" || ssh.Unmarshal(request.Payload, &subsystem) != nil || subsystem.Name != "sftp" {
								_ = request.Reply(false, nil)
								continue
							}
							_ = request.Reply(true, nil)
							if len(executors) == 3 {
								// A regression may gate a specific real SFTP packet,
								// without replacing the production endpoint or SSH.
								executors[2](channel, home)
								return
							}
							options := []sftp.ServerOption{sftp.WithServerWorkingDirectory(home)}
							if len(executors) != 0 {
								// Match the production helper's actual filesystem
								// semantics. WithServerWorkingDirectory also prefixes
								// relative SYMLINK targets, changing their contents.
								options = nil
							}
							server, err := sftp.NewServer(channel, options...)
							if err == nil {
								_ = server.Serve()
								_ = server.Close()
							}
							return
						}
					}()
				}
			}()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		mu.Lock()
		for connection := range connections {
			_ = connection.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	return listener.Addr().String(), ssh.FingerprintSHA256(signer.PublicKey())
}

func TestComposedSSHRouteCredentialsBelongToOriginalSession(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	for _, mode := range []string{"session-only", "saved", "failed-authentication"} {
		t.Run(mode, func(t *testing.T) {
			targetAddress, targetPin := passwordRouteFixture(t, "target-password", nil)
			// A real SSH listener with a different key makes direct access fail
			// closed; the relay forwards this address to the authentic target.
			outsideView, _ := passwordRouteFixture(t, "not-the-target", nil)
			relayAddress, relayPin := passwordRouteFixture(t, "relay-password", map[string]string{outsideView: targetAddress})
			app := unlockedTestApp(t)
			target := config.Host{ID: "target", Name: "target", RouteSpec: fmt.Sprintf(`tester:"target-password"@%s`, outsideView), HopFingerprints: []string{targetPin}}
			relay := config.Host{ID: "relay", Name: "relay", RouteSpec: fmt.Sprintf(`tester:"old-relay-password"@%s`, relayAddress), HopFingerprints: []string{relayPin}}
			app.mu.Lock()
			app.document.Hosts = []config.Host{target, relay}
			app.sessionSSH[relay.ID] = true
			app.mu.Unlock()
			if err := app.save(); err != nil {
				t.Fatal(err)
			}
			before := app.document.Clone()
			promptCount := 0
			app.eventSink = func(event string, value any) {
				if event != "challenge" {
					return
				}
				challenge := value.(ChallengeModel)
				if challenge.Kind != "password" {
					app.ResolveChallenge(challenge.ID, false, "", false)
					return
				}
				promptCount++
				password, accepted := "relay-password", true
				if mode == "failed-authentication" {
					password, accepted = "rejected-password", promptCount == 1
				}
				app.ResolveChallenge(challenge.ID, accepted, password, mode != "session-only")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			remote, _, err := app.connectRemote(ctx, target.Name, "本机")
			if remote != nil {
				defer remote.Close()
			}
			if mode == "failed-authentication" {
				if err == nil {
					t.Fatal("rejected fixture password authenticated")
				}
				app.mu.RLock()
				after := app.document.Clone()
				cached := len(app.runtimePasswords)
				app.mu.RUnlock()
				if !reflect.DeepEqual(before, after) || cached != 0 {
					t.Fatal("rejected password altered the vault or session credentials")
				}
				_, persisted, openErr := vault.Open(app.vaultPath, []byte("test master password"))
				if openErr != nil {
					t.Fatal(openErr)
				}
				if !reflect.DeepEqual(before.Hosts, persisted.Hosts) {
					t.Fatal("failed authentication was persisted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if promptCount != 1 {
				t.Fatalf("unexpected password prompt count: %d", promptCount)
			}
			for _, expected := range []struct {
				host     config.Host
				password string
			}{{target, "target-password"}, {relay, "relay-password"}} {
				route, err := app.routeForHost(expected.host)
				if err != nil {
					t.Fatal(err)
				}
				if route.Hops[0].Credentials.Password != expected.password {
					t.Fatal("composed route wrote a password into another session")
				}
			}
			_, persisted, err := vault.Open(app.vaultPath, []byte("test master password"))
			if err != nil {
				t.Fatal(err)
			}
			wantRelay := "old-relay-password"
			if mode == "saved" {
				wantRelay = "relay-password"
			}
			for _, expected := range []struct{ id, password string }{{"target", "target-password"}, {"relay", wantRelay}} {
				host := persisted.HostByID(expected.id)
				hops, err := routespec.ParseSSH(host.RouteSpec, nil)
				if err != nil {
					t.Fatal(err)
				}
				if hops[0].Credentials.Password != expected.password || len(host.HopPasswords) != 0 {
					t.Fatal("reopening vault changed credential owner or used a hidden overlay")
				}
			}
			if mode == "saved" && strings.Contains(configtext.Markdown(persisted), "old-relay-password") {
				t.Fatal("configuration editor still shows the obsolete password")
			}
		})
	}
}

func TestSavedPasswordFallbackOnRealSSH(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	if _, err := exec.LookPath("scp"); err != nil {
		t.Fatal("SCP fixture prerequisite unavailable")
	}
	const saved, cached = "saved-fixture-secret", "stale-fixture-secret"
	for _, mode := range []string{"password", "keyboard-interactive", "peer-scp", "key-first", "identical", "wrong-fingerprint", "partial-success", "server-disconnect"} {
		t.Run(mode, func(t *testing.T) {
			var mu sync.Mutex
			var attempts []string
			note := func(value string) { mu.Lock(); defer mu.Unlock(); attempts = append(attempts, value) }
			recorded := func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), attempts...) }
			check := func(meta ssh.ConnMetadata, supplied []byte) (*ssh.Permissions, error) {
				if meta.User() != "tester" {
					return nil, errors.New("wrong fixture account")
				}
				switch string(supplied) {
				case cached:
					note("cached")
					if mode == "partial-success" {
						return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{
							KeyboardInteractiveCallback: func(_ ssh.ConnMetadata, _ ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
								note("next-factor")
								return nil, nil
							},
						}}
					}
				case saved:
					note("saved")
					if mode != "identical" {
						return nil, nil
					}
				default:
					note("unexpected")
				}
				return nil, errors.New("fixture authentication rejected")
			}
			policy := &ssh.ServerConfig{PasswordCallback: check}
			if mode == "server-disconnect" {
				policy.MaxAuthTries = 1
			}
			if mode == "keyboard-interactive" {
				policy.PasswordCallback = nil
				policy.KeyboardInteractiveCallback = func(meta ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
					first, err := challenge("", "", []string{"Password"}, []bool{false})
					if err != nil {
						return nil, err
					}
					second, err := challenge("", "", []string{"Retype password"}, []bool{false})
					if err != nil {
						return nil, err
					}
					if len(first) != 1 || len(second) != 1 || first[0] != second[0] {
						note("changed-within-challenge")
						return nil, errors.New("unexpected fixture answer")
					}
					return check(meta, []byte(first[0]))
				}
			}
			var key config.PrivateKey
			if mode == "key-first" {
				public, private, err := ed25519.GenerateKey(rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				encoded, err := ssh.MarshalPrivateKey(private, "")
				if err != nil {
					t.Fatal(err)
				}
				want, err := ssh.NewPublicKey(public)
				if err != nil {
					t.Fatal(err)
				}
				key = config.PrivateKey{ID: "k", Name: "k", PEM: string(pem.EncodeToMemory(encoded))}
				policy.PublicKeyCallback = func(meta ssh.ConnMetadata, public ssh.PublicKey) (*ssh.Permissions, error) {
					if meta.User() != "tester" || ssh.FingerprintSHA256(public) != ssh.FingerprintSHA256(want) {
						return nil, errors.New("wrong fixture key")
					}
					return nil, nil
				}
			}
			var executors []func(ssh.Channel, string) int
			if mode == "peer-scp" {
				executors = append(executors, func(channel ssh.Channel, command string) int {
					process := exec.Command("sh", "-c", command)
					process.Stdin, process.Stdout, process.Stderr = channel, channel, channel.Stderr()
					if process.Run() != nil {
						return 1
					}
					return 0
				})
			}
			addr, pin := credentialRouteFixture(t, policy, nil, executors...)
			host := config.Host{ID: "target", Name: "target", RouteSpec: fmt.Sprintf(`tester:"%s"@%s`, saved, addr), HopFingerprints: []string{pin}}
			if mode == "password" {
				relayAddress, relayPin := credentialRouteFixture(t, &ssh.ServerConfig{PasswordCallback: func(meta ssh.ConnMetadata, supplied []byte) (*ssh.Permissions, error) {
					if meta.User() == "tester" && string(supplied) == "relay-fixture-secret" {
						note("relay")
						return nil, nil
					}
					return nil, errors.New("wrong relay fixture credential")
				}}, map[string]string{addr: addr})
				host.RouteSpec = fmt.Sprintf(`tester:"relay-fixture-secret"@%s %s`, relayAddress, host.RouteSpec)
				host.HopFingerprints = []string{relayPin, pin}
			}
			cache := cached
			if mode == "identical" {
				cache = saved
			}
			if mode == "key-first" {
				host.RouteSpec += ` --keys "k"`
			}
			if mode == "wrong-fingerprint" {
				host.HopFingerprints = []string{"SHA256:fixture-mismatch"}
			}
			app := unlockedTestApp(t)
			app.document.Hosts = []config.Host{host}
			app.runtimePasswords[host.ID] = map[int]string{len(host.HopFingerprints) - 1: cache}
			if key.ID != "" {
				app.document.Keys = []config.PrivateKey{key}
			}
			prompts := 0
			app.eventSink = func(event string, value any) {
				if event == "challenge" {
					challenge := value.(ChallengeModel)
					prompts++
					app.ResolveChallenge(challenge.ID, false, "", false)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var succeeded bool
			if mode == "peer-scp" {
				route, err := app.peerTransferRoute(ctx, host, nil, nil)
				if err != nil {
					t.Fatal("cannot create fixture peer route")
				}
				payload, err := agentroute.Encode(route)
				if err != nil {
					t.Fatal("cannot encode fixture peer route")
				}
				directory := t.TempDir()
				source, target := filepath.Join(directory, "source"), filepath.Join(directory, "destination")
				if err := os.WriteFile(source, []byte("fixture bytes"), 0600); err != nil {
					t.Fatal(err)
				}
				agent := agentservice.NewWithContext(ctx)
				defer agent.Close()
				response := agent.Handle(agentproto.Request{Version: agentproto.ProtocolVersion, ID: "fixture",
					Action: "scp-upload", Options: map[string]string{"source": source, "target": target},
					Secret: map[string]string{"route": payload}})
				succeeded = response.OK
				if succeeded {
					body, err := os.ReadFile(target)
					if err != nil || string(body) != "fixture bytes" {
						t.Fatal("peer SCP did not publish the expected fixture file")
					}
				}
			} else {
				remote, _, err := app.connectRemote(ctx, host.Name, "本机")
				succeeded = err == nil && remote != nil
				if remote != nil {
					defer remote.Close()
				}
			}
			got := recorded()
			switch mode {
			case "password", "keyboard-interactive", "peer-scp":
				ordered := []string{"cached", "saved"}
				old := []string{"cached"}
				if mode == "password" {
					ordered = []string{"relay", "cached", "saved"}
					old = []string{"relay", "cached"}
				}
				if !succeeded && reflect.DeepEqual(got, old) && ctx.Err() == nil {
					t.Fatal("SAVED_PASSWORD_FALLBACK_MISSING: real server rejected cached credential, saved credential was never attempted")
				}
				if !succeeded || prompts != 0 || !reflect.DeepEqual(got, ordered) {
					t.Fatalf("unexpected outcome or credential order: success=%v, prompts=%d, attempts=%v", succeeded, prompts, got)
				}
			case "key-first":
				if !succeeded || prompts != 0 || len(got) != 0 {
					t.Fatal("public-key success did not prevent password attempts")
				}
			case "identical":
				if succeeded || prompts != 1 || !reflect.DeepEqual(got, []string{"saved"}) {
					t.Fatal("identical credentials were retried or changed existing prompt handling")
				}
			case "wrong-fingerprint":
				if succeeded || prompts != 0 || len(got) != 0 {
					t.Fatal("credential sent or requested after fingerprint mismatch")
				}
			case "partial-success":
				if !succeeded || prompts != 0 || !reflect.DeepEqual(got, []string{"cached", "next-factor"}) {
					t.Fatal("partial success did not proceed directly to the advertised next factor")
				}
			case "server-disconnect":
				if succeeded || prompts != 0 || !reflect.DeepEqual(got, []string{"cached"}) {
					t.Fatal("server authentication disconnect retried a password or requested input")
				}
			}
		})
	}
}
