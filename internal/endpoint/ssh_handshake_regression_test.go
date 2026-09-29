//go:build !windows

package endpoint

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flyssh/flyssh/pkg/connector"
	"golang.org/x/crypto/ssh"
)

// The listener observes real client protocol bytes before withholding its
// response. Cleanup releases old-code failures; no successful SSH handshake,
// cancellation or endpoint implementation is substituted by the fixture.
func (s *integrationSSHServer) releaseHandshakes() {
	s.handshakeOnce.Do(func() { close(s.handshakeRelease) })
}

func (s *integrationSSHServer) holdHandshake(connection net.Conn, stage int32) {
	defer connection.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-s.handshakeRelease:
			_ = connection.Close()
		case <-done:
		}
	}()
	reader := bufio.NewReader(connection)
	version, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(version, "SSH-2.0-") {
		s.handshakeSeen <- "invalid client version"
		return
	}
	label := "banner"
	if stage == 2 {
		if _, err := io.WriteString(connection, "SSH-2.0-dragfm-handshake-fixture\r\n"); err != nil {
			s.handshakeSeen <- "server version write failed"
			return
		}
		var header [4]byte
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			s.handshakeSeen <- "missing client KEXINIT length"
			return
		}
		size := binary.BigEndian.Uint32(header[:])
		if size < 2 || size > 64*1024 {
			s.handshakeSeen <- "invalid client KEXINIT length"
			return
		}
		packet := make([]byte, size)
		if _, err := io.ReadFull(reader, packet); err != nil || packet[1] != 20 {
			s.handshakeSeen <- "missing real client KEXINIT"
			return
		}
		label = "key-exchange"
	}
	s.handshakeSeen <- label
	_, _ = io.Copy(io.Discard, reader)
}

// Forward one real SSH direct-tcpip channel to a loopback fixture. This makes
// the last hop use x/crypto/ssh's actual chanConn (no SetDeadline support).
func forwardHandshakeFixture(incoming ssh.NewChannel) {
	var request struct {
		Host       string
		Port       uint32
		OriginHost string
		OriginPort uint32
	}
	if err := ssh.Unmarshal(incoming.ExtraData(), &request); err != nil || request.Host != "127.0.0.1" || request.Port == 0 || request.Port > 65535 {
		_ = incoming.Reject(ssh.Prohibited, "only loopback fixture forwarding is allowed")
		return
	}
	upstream, err := net.DialTimeout("tcp", net.JoinHostPort(request.Host, strconv.Itoa(int(request.Port))), time.Second)
	if err != nil {
		_ = incoming.Reject(ssh.ConnectionFailed, "fixture connection failed")
		return
	}
	defer upstream.Close()
	channel, requests, err := incoming.Accept()
	if err != nil {
		return
	}
	defer channel.Close()
	go ssh.DiscardRequests(requests)
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(upstream, channel)
		_ = upstream.Close()
		close(done)
	}()
	_, _ = io.Copy(channel, upstream)
	_ = channel.Close()
	<-done
}

func TestSSHHandshakeBudgetAndCancellation(t *testing.T) {
	for _, stage := range []struct {
		name string
		id   int32
	}{{"banner", 1}, {"key-exchange", 2}} {
		for _, path := range []string{"direct", "jump", "fork"} {
			for _, stop := range []string{"timeout", "cancel"} {
				t.Run(stage.name+"/"+path+"/"+stop, func(t *testing.T) {
					server, route := startIntegrationSSHServer(t, true)
					if path == "jump" {
						jump, via := startIntegrationSSHServer(t, true)
						jump.forwardTCP.Store(true)
						route.Hops = append(via.Hops, route.Hops...)
					}
					// Release the last peer before an earlier-hop server joins its
					// workers, including when the unpatched client ignored cancel.
					t.Cleanup(server.releaseHandshakes)
					route.Timeout = time.Second
					if stop == "cancel" {
						route.Timeout = 10 * time.Second
					}
					var original *Remote
					if path == "fork" {
						var err error
						original, err = DialSSH(context.Background(), "original-browser", "", route)
						if err != nil {
							t.Fatal(err)
						}
						defer original.Close()
					}
					server.stallHandshake.Store(stage.id)
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					done := make(chan error, 1)
					go func() {
						var remote *Remote
						var err error
						if original == nil {
							remote, err = DialSSH(ctx, "blocked-handshake", "", route)
						} else {
							remote, err = original.Fork(ctx)
						}
						if remote != nil {
							_ = remote.Close()
						}
						done <- err
					}()
					select {
					case observed := <-server.handshakeSeen:
						if observed != stage.name {
							t.Fatalf("fixture did not reach intended handshake stage: %s", observed)
						}
					case err := <-done:
						t.Fatalf("dial ended before fixture observed the stalled handshake: %v", err)
					case <-time.After(3 * time.Second):
						t.Fatal("fixture did not observe the stalled handshake")
					}
					want := context.DeadlineExceeded
					if stop == "cancel" {
						cancel()
						want = context.Canceled
					}
					select {
					case err := <-done:
						if !errors.Is(err, want) || !strings.Contains(fmt.Sprint(err), "handshake hop") {
							t.Fatalf("handshake lost its cancellation/timeout layer: %v", err)
						}
					case <-time.After(3 * time.Second):
						// This designated failure is valid only after actual banner
						// or KEXINIT receipt above. Cleanup unblocks the old code.
						t.Fatal("handshake-budget-ignored: observed SSH handshake did not stop")
					}
					if original != nil {
						check, stopCheck := context.WithTimeout(context.Background(), 2*time.Second)
						defer stopCheck()
						if _, err := original.Stat(check, t.TempDir()); err != nil {
							t.Fatalf("failed task fork damaged the original browsing connection: %v", err)
						}
					}
				})
			}
		}
	}
}

func TestSSHHandshakeConfirmationAndSessionLifetime(t *testing.T) {
	for _, confirmation := range []string{"pinned", "accept-after-budget", "cancel-prompt", "rekey-after-dial"} {
		t.Run(confirmation, func(t *testing.T) {
			server, route := startIntegrationSSHServer(t, true)
			route.Timeout = time.Second
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			entered, answer := make(chan struct{}), make(chan struct{})
			rekeySeen := make(chan struct{})
			interactive := confirmation == "accept-after-budget" || confirmation == "cancel-prompt"
			if confirmation == "rekey-after-dial" {
				server.rekeyThreshold.Store(16 * 1024)
				want := route.Hops[0].HostKey.PinnedSHA256
				var confirmations atomic.Int32
				route.Hops[0].HostKey = connector.HostKeyPolicy{ConfirmNew: func(_, key string) bool {
					if key != want {
						return false
					}
					if confirmations.Add(1) == 2 {
						close(rekeySeen)
					}
					return true
				}}
			} else if interactive {
				route.Hops[0].HostKey = connector.HostKeyPolicy{ConfirmNew: func(_, _ string) bool {
					close(entered)
					select {
					case <-answer:
						return true
					case <-ctx.Done():
						return false
					}
				}}
			}
			type result struct {
				remote *Remote
				err    error
			}
			done := make(chan result, 1)
			go func() {
				remote, err := DialSSH(ctx, "confirmation-and-session", "", route)
				done <- result{remote, err}
			}()
			if interactive {
				select {
				case <-entered:
				case outcome := <-done:
					if outcome.remote != nil {
						_ = outcome.remote.Close()
					}
					t.Fatalf("fixture did not reach host-key confirmation: %v", outcome.err)
				case <-time.After(3 * time.Second):
					t.Fatal("host-key confirmation was not reached")
				}
				if confirmation == "cancel-prompt" {
					cancel()
				} else {
					// A user may read TOFU for longer than the network budget.
					<-time.After(2 * route.Timeout)
					close(answer)
				}
			}
			var outcome result
			select {
			case outcome = <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("handshake did not finish after confirmation/cancellation")
			}
			if confirmation == "cancel-prompt" {
				if outcome.remote != nil {
					_ = outcome.remote.Close()
				}
				if !errors.Is(outcome.err, context.Canceled) {
					t.Fatalf("cancelled host-key prompt lost cancellation: %v", outcome.err)
				}
				return
			}
			if outcome.err != nil {
				t.Fatal(outcome.err)
			}
			defer outcome.remote.Close()
			// Cancelling a completed dial must not close the returned session;
			// nor may its expired handshake timer kill later SFTP/PTY work.
			cancel()
			<-time.After(2 * route.Timeout)
			check, stop := context.WithTimeout(context.Background(), 2*time.Second)
			defer stop()
			if _, err := outcome.remote.Stat(check, t.TempDir()); err != nil {
				t.Fatalf("completed handshake left a cancellation/timer on the session: %v", err)
			}
			if confirmation == "rekey-after-dial" {
				// Crossing the real server's byte threshold causes another KEX.
				// Its host-key check must not touch the completed dial's timer.
				stopRekey := context.AfterFunc(check, func() { _ = outcome.remote.Close() })
				defer stopRekey()
				for range 2 {
					if _, _, err := outcome.remote.SSHClient().SendRequest("dragfm-handshake-test", true, make([]byte, 32*1024)); err != nil {
						t.Fatalf("established session failed during real SSH rekey: %v", err)
					}
				}
				select {
				case <-rekeySeen:
				case <-check.Done():
					t.Fatal("server did not cause a real SSH rekey")
				}
				if _, err := outcome.remote.Stat(check, t.TempDir()); err != nil {
					t.Fatalf("SFTP failed after real SSH rekey: %v", err)
				}
			}
		})
	}
}
