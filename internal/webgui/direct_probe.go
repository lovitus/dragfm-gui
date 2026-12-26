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

type directTCPUnreachableError struct {
	addr   string
	detail string
}

func (e *directTCPUnreachableError) Error() string {
	if e.detail != "" {
		return fmt.Sprintf("直连 TCP 预检不可达 (%s): %s", e.addr, e.detail)
	}
	return fmt.Sprintf("直连 TCP 预检不可达 (%s)", e.addr)
}

// directDirectionGuard memoizes ordinary-user direct SSH-port TCP reachability
// per direction for a single remote-to-remote transfer. It never persists
// across transfers, never suppresses elevated transfers (whose root/sudo
// execution identity may have different outbound network policy), never blocks
// listener-based methods (encrypted-stream / ncat-tar), isolates its probe
// transport via Fork so probe timeouts cannot invalidate the job's transfer
// endpoint, and fails open on probe-local deadlines or inconclusive failures.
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

func (g *directDirectionGuard) check(ctx context.Context, a *App, operation transfer.Operation, direction strategy.Direction, elevated bool) error {
	if g == nil || (direction != strategy.SourcePush && direction != strategy.TargetPull) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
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
	return g.checkTarget(ctx, direction, elevated, func(probeCtx context.Context) (endpoint.Endpoint, func(), error) {
		owned, err := initiator.Fork(probeCtx)
		if err != nil {
			return nil, nil, err
		}
		return owned, func() { _ = owned.Close() }, nil
	}, final.Host, port)
}

func (g *directDirectionGuard) checkTarget(ctx context.Context, direction strategy.Direction, elevated bool, openInitiator func(context.Context) (endpoint.Endpoint, func(), error), host string, port int) error {
	if g == nil || (direction != strategy.SourcePush && direction != strategy.TargetPull) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Single authoritative elevation bypass covering both explicit elevated
	// attempts and preflight-elevated endpoints stored in transferAccess.
	if needsElevation(ctx, direction, elevated) {
		return nil
	}
	g.mu.Lock()
	cached, done := g.checked[direction]
	g.mu.Unlock()
	if done {
		return cached
	}
	probeCtx, cancel := context.WithTimeout(ctx, directTCPProbeTimeout+3*time.Second)
	defer cancel()
	initiator, cleanup, err := openInitiator(probeCtx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Fail open if the optional isolated probe connection cannot be forked.
		return nil
	}
	if cleanup != nil {
		defer cleanup()
	}
	result := g.probe(probeCtx, initiator, host, port)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Only cache confirmed outcomes: reachable (nil) or explicit TCP unreachable.
	// If only the optional probe-local deadline expired or an inconclusive error
	// occurred, fail open without suppressing native transfer attempts.
	var unreachable *directTCPUnreachableError
	if result != nil && !errors.As(result, &unreachable) {
		return nil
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
	timeoutSeconds := fmt.Sprintf("%.1f", directTCPProbeTimeout.Seconds())
	// Classify ONLY confirmed peer TCP connectivity failures (socket.timeout or
	// explicit unreachable/refused errnos) as exit 42. DNS/resolver errors
	// (gaierror), local descriptor exhaustion (EMFILE/ENFILE), or runtime errors
	// exit 43 so the guard fails open.
	pyCode := "import errno,socket,sys\n" +
		"UNREACHABLE=set(getattr(errno,n) for n in ('ECONNREFUSED','EHOSTUNREACH','ENETUNREACH','ETIMEDOUT','ECONNRESET','EHOSTDOWN','ENETDOWN') if hasattr(errno,n))\n" +
		"try:\n" +
		" s=socket.create_connection((sys.argv[1],int(sys.argv[2]))," + timeoutSeconds + ")\n" +
		" s.close()\n" +
		" sys.exit(0)\n" +
		"except socket.timeout as e:\n" +
		" sys.stderr.write(str(e)+'\\n')\n" +
		" sys.exit(42)\n" +
		"except socket.gaierror:\n" +
		" sys.exit(43)\n" +
		"except (socket.error, OSError) as e:\n" +
		" if getattr(e,'errno',None) in UNREACHABLE:\n" +
		"  sys.stderr.write(str(e)+'\\n')\n" +
		"  sys.exit(42)\n" +
		" sys.exit(43)\n"
	script := "set +x; export LC_ALL=C\n" +
		"host=" + shellQuote(host) + "\n" +
		"port=" + shellQuote(strconv.Itoa(port)) + "\n" +
		"if py=$(command -v python3 2>/dev/null); then\n" +
		"  exec \"$py\" -I -B -c " + shellQuote(pyCode) + " \"$host\" \"$port\"\n" +
		"fi\n" +
		"if py=$(command -v python 2>/dev/null); then\n" +
		"  cd / && exec env -i PATH=/usr/bin:/bin \"$py\" -S -E -B -c " + shellQuote(pyCode) + " \"$host\" \"$port\"\n" +
		"fi\n" +
		"exit 43\n"
	var stderr bytes.Buffer
	err := initiator.Exec(ctx, "unset BASH_ENV ENV; exec sh -c "+shellQuote(script), endpoint.ExecOptions{Stderr: &stderr})
	if err == nil {
		return nil
	}
	if isDirectTCPUnreachableExit(err) {
		detail := strings.TrimSpace(stderr.String())
		if len(detail) > 160 {
			detail = detail[:160]
		}
		return &directTCPUnreachableError{
			addr:   net.JoinHostPort(host, strconv.Itoa(port)),
			detail: detail,
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Fail open when isolated Python is unavailable or failure is inconclusive.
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
	return false
}
