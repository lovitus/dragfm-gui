package webgui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
	"github.com/lovitus/dragfm-gui/internal/strategy"
	"github.com/lovitus/dragfm-gui/internal/transfer"
	"golang.org/x/crypto/ssh"
)

const (
	directTCPProbeTimeout    = 3 * time.Second
	directTCPUnreachableExit = 42
)

// directDirectionGuard memoizes direct SSH-port TCP reachability per direction
// for a single remote-to-remote transfer. It never persists across transfers,
// never blocks listener-based methods (encrypted-stream / ncat-tar), and fails
// open when the initiator lacks python3/python/timeout+bash.
type directDirectionGuard struct {
	mu      sync.Mutex
	checked map[strategy.Direction]error
	probe   func(ctx context.Context, initiator endpoint.Endpoint, host string, port int) error
}

func newDirectDirectionGuard() *directDirectionGuard {
	return &directDirectionGuard{
		checked: make(map[strategy.Direction]error),
		probe:   probeDirectTCP,
	}
}

func (g *directDirectionGuard) check(ctx context.Context, a *App, operation transfer.Operation, direction strategy.Direction) error {
	if g == nil || (direction != strategy.SourcePush && direction != strategy.TargetPull) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	g.mu.Lock()
	cached, done := g.checked[direction]
	g.mu.Unlock()
	if done {
		return cached
	}
	source, target, ok := remoteRemotePair(operation)
	if !ok {
		return nil
	}
	initiator, other := source, target
	if direction == strategy.TargetPull {
		initiator, other = target, source
	}
	hostCfg, found := a.settingsFor(ctx).document.HostByName(other.Name())
	if !found {
		return nil
	}
	route, err := a.peerTransferRoute(ctx, hostCfg, nil, nil)
	if err != nil || len(route.Hops) == 0 {
		return nil
	}
	final := route.Hops[len(route.Hops)-1]
	port := final.Port
	if port == 0 {
		port = 22
	}
	result := g.probe(ctx, initiator, final.Host, port)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	g.mu.Lock()
	g.checked[direction] = result
	g.mu.Unlock()
	return result
}

func probeDirectTCP(ctx context.Context, initiator endpoint.Endpoint, host string, port int) error {
	if initiator == nil || strings.TrimSpace(host) == "" || port <= 0 {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, directTCPProbeTimeout+3*time.Second)
	defer cancel()
	timeoutSeconds := fmt.Sprintf("%.1f", directTCPProbeTimeout.Seconds())
	bashTimeout := strconv.Itoa(int(directTCPProbeTimeout.Seconds()))
	script := "set +x; export LC_ALL=C\n" +
		"host=" + shellQuote(host) + "\n" +
		"port=" + shellQuote(strconv.Itoa(port)) + "\n" +
		"py=$(command -v python3 2>/dev/null || command -v python 2>/dev/null || true)\n" +
		"if [ -n \"$py\" ]; then\n" +
		"  exec \"$py\" -c 'import socket,sys\ntry:\n s=socket.create_connection((sys.argv[1],int(sys.argv[2]))," + timeoutSeconds + ")\n s.close()\n sys.exit(0)\nexcept Exception as e:\n sys.stderr.write(str(e)+\"\\n\")\n sys.exit(42)\n' \"$host\" \"$port\"\n" +
		"fi\n" +
		"if command -v timeout >/dev/null 2>&1 && command -v bash >/dev/null 2>&1; then\n" +
		"  if timeout " + bashTimeout + " bash -c 'exec 3<>\"/dev/tcp/$1/$2\"' _ \"$host\" \"$port\" 2>/dev/null; then\n" +
		"    exit 0\n" +
		"  else\n" +
		"    rc=$?\n" +
		"    if [ \"$rc\" -eq 124 ] || [ \"$rc\" -eq 1 ]; then exit 42; fi\n" +
		"    exit \"$rc\"\n" +
		"  fi\n" +
		"fi\n" +
		"exit 43\n"
	var stderr bytes.Buffer
	err := initiator.Exec(probeCtx, "unset BASH_ENV ENV; exec sh -c "+shellQuote(script), endpoint.ExecOptions{Stderr: &stderr})
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if isDirectTCPUnreachableExit(err) {
		detail := strings.TrimSpace(stderr.String())
		if len(detail) > 160 {
			detail = detail[:160]
		}
		targetAddr := net.JoinHostPort(host, strconv.Itoa(port))
		if detail != "" {
			return fmt.Errorf("直连 TCP 预检不可达 (%s): %s", targetAddr, detail)
		}
		return fmt.Errorf("直连 TCP 预检不可达 (%s)", targetAddr)
	}
	// Fail open when probe runtime is unavailable or exit status is unconfirmed.
	return nil
}

func isDirectTCPUnreachableExit(err error) bool {
	if err == nil {
		return false
	}
	var sshExit *ssh.ExitError
	if errors.As(err, &sshExit) && sshExit.ExitStatus() == directTCPUnreachableExit {
		return true
	}
	var exitStatus interface{ ExitCode() int }
	if errors.As(err, &exitStatus) && exitStatus.ExitCode() == directTCPUnreachableExit {
		return true
	}
	return strings.Contains(err.Error(), "exit status 42") || strings.Contains(err.Error(), "exited with status 42")
}
