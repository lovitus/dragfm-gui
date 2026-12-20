package webgui

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/flyssh/flyssh/pkg/connector"
	flysocks "github.com/flyssh/flyssh/pkg/socks"
	"github.com/lovitus/dragfm-gui/internal/agentservice"
	"github.com/lovitus/dragfm-gui/internal/config"
	"github.com/lovitus/dragfm-gui/internal/endpoint"
	"github.com/lovitus/dragfm-gui/internal/remoteagent"
	"github.com/lovitus/dragfm-gui/internal/routespec"
	"github.com/lovitus/dragfm-gui/internal/strategy"
	"github.com/lovitus/dragfm-gui/internal/transfer"
)

// localRouteCandidate describes a route the controller can use to reach the
// one remote side of a local↔SSH transfer. The controller is the actual
// initiator in this case, so probing and route composition happen here rather
// than on a remote endpoint.
type localRouteCandidate struct {
	name        string
	proxy       *connector.SOCKS5
	prefix      []connector.Hop
	rtt         time.Duration
	lastSuccess time.Time
	cached      bool
}

// A timeout during candidate discovery or a fresh SSH dial belongs to that
// route, not to the user cancellation/deadline of the whole transfer. It must
// allow the next proxy/relay (and finally controller relay) to run. This type
// intentionally does not unwrap context.DeadlineExceeded: transfer.Retryable
// treats an unwrapped context deadline as a terminal task cancellation.
type localRouteFailure struct{ message string }

func (e localRouteFailure) Error() string   { return e.message }
func (e localRouteFailure) Retryable() bool { return true }

var localRoutedMethods = []strategy.Method{
	strategy.Rsync,
	strategy.SCP,
	strategy.EncryptedStream,
	strategy.NcatTar,
	strategy.MemoryStream,
}

func (a *App) appendLocalRouteAttempts(attempts *[]strategy.Attempt, operation transfer.Operation, sudoRisk bool) {
	remote, direction, ok := localRemotePair(operation)
	if !ok {
		return
	}
	risk := strategy.Risk("")
	if sudoRisk {
		risk = strategy.SudoRisk
	}
	*attempts = append(*attempts,
		strategy.Attempt{Tier: strategy.SOCKSPool, Group: true, Direction: direction, Risk: risk, Run: func(ctx context.Context) error {
			return a.runLocalSOCKSPool(ctx, operation, remote, direction)
		}},
		strategy.Attempt{Tier: strategy.JumpPool, Group: true, Direction: direction, Risk: risk, Run: func(ctx context.Context) error {
			return a.runLocalJumpPool(ctx, operation, remote, direction)
		}},
	)
}

func (a *App) runLocalSOCKSPool(ctx context.Context, operation transfer.Operation, remote *endpoint.Remote, direction strategy.Direction) (resultErr error) {
	settings := a.settingsFor(ctx)
	host, ok := settings.document.HostByName(remote.Name())
	if !ok {
		return fmt.Errorf("端点主机配置不存在: %s", remote.Name())
	}
	base, err := a.controllerBaseRoute(ctx, host)
	if err != nil {
		return err
	}
	if len(base.Hops) == 0 {
		return errors.New("本机传输对端 SSH 路由为空")
	}
	address := net.JoinHostPort(base.Hops[0].Host, fmt.Sprint(nonZeroPort(base.Hops[0].Port)))
	var candidates []localRouteCandidate
	var failures []error
	for _, configured := range settings.document.SOCKS {
		if configured.Disabled {
			continue
		}
		parsed, parseErr := parseSOCKSConfig(configured)
		if parseErr != nil {
			failures = append(failures, fmt.Errorf("%s: %w", configured.Name, parseErr))
			continue
		}
		rtt, probeErr := probeControllerSOCKSMedian(ctx, parsed, address)
		if probeErr != nil {
			failures = append(failures, fmt.Errorf("%s 探测: %w", configured.Name, retryableLocalRouteFailure(ctx, probeErr)))
			continue
		}
		candidates = append(candidates, localRouteCandidate{
			name: configured.Name, proxy: &parsed, rtt: rtt, lastSuccess: configured.LastSuccess,
		})
	}
	if len(candidates) == 0 {
		if len(failures) == 0 {
			return errors.New("没有可用的 SOCKS 池候选")
		}
		return errors.Join(failures...)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].rtt != candidates[j].rtt {
			return candidates[i].rtt < candidates[j].rtt
		}
		if candidates[i].lastSuccess.IsZero() != candidates[j].lastSuccess.IsZero() {
			return !candidates[i].lastSuccess.IsZero()
		}
		return candidates[i].lastSuccess.After(candidates[j].lastSuccess)
	})

	for _, candidate := range candidates {
		for _, method := range localRoutedMethods {
			attempt := strategy.Attempt{Tier: strategy.SOCKSPool, RouteName: candidate.name, Direction: direction, Method: method}
			err := strategy.Observe(ctx, attempt, func(ctx context.Context) error {
				return a.runLocalRoutedMethod(ctx, operation, remote, direction, candidate.proxy, nil, method)
			})
			if err == nil {
				a.rememberSOCKS(ctx, socksID(settings.document, candidate.name), candidate.rtt)
				return nil
			}
			if !transfer.Retryable(err) {
				return err
			}
			failures = append(failures, fmt.Errorf("%s/%s: %w", candidate.name, method, err))
		}
	}
	return errors.Join(failures...)
}

func (a *App) runLocalJumpPool(ctx context.Context, operation transfer.Operation, remote *endpoint.Remote, direction strategy.Direction) error {
	settings := a.settingsFor(ctx)
	host, ok := settings.document.HostByName(remote.Name())
	if !ok {
		return fmt.Errorf("端点主机配置不存在: %s", remote.Name())
	}
	targetID := host.ID
	cachedID := cachedRelay(settings.document, "local", remote.Name())
	dropCached := func() {
		if cachedID == "" {
			return
		}
		a.forgetRelayContext(ctx, "local", remote.Name())
		cachedID = ""
	}
	if cachedID != "" {
		cached := settings.document.HostByID(cachedID)
		if cached == nil || cached.Disabled || cached.NoRelay {
			dropCached()
		}
	}
	var attemptFailures []error
	tryCandidate := func(candidate localRouteCandidate, hostID string) (bool, error) {
		for _, method := range localRoutedMethods {
			attempt := strategy.Attempt{Tier: strategy.JumpPool, RouteName: candidate.name, Direction: direction, Method: method}
			err := strategy.Observe(ctx, attempt, func(ctx context.Context) error {
				return a.runLocalRoutedMethod(ctx, operation, remote, direction, candidate.proxy, candidate.prefix, method)
			})
			if err == nil {
				a.rememberRelayContext(ctx, "local", remote.Name(), hostID)
				return true, nil
			}
			if !transfer.Retryable(err) {
				return false, err
			}
			attemptFailures = append(attemptFailures, fmt.Errorf("%s/%s: %w", candidate.name, method, err))
		}
		return false, nil
	}
	// A previously successful relay is the least exposed and most reliable
	// choice. Use it immediately. Only after it fails do we forget it and
	// probe the remaining SSH sessions.
	if cachedID != "" {
		relay := settings.document.HostByID(cachedID)
		if relay != nil && !relay.Disabled && !relay.NoRelay {
			relayRoute, routeErr := a.routeForHostContext(ctx, *relay)
			if routeErr == nil && len(relayRoute.Hops) > 0 {
				candidate := localRouteCandidate{
					name: relay.Name, prefix: relayRoute.Hops, proxy: relayRoute.SOCKS,
					cached: true, lastSuccess: relayRouteLastSuccess(settings.document, cachedID),
				}
				if ok, err := tryCandidate(candidate, cachedID); ok || err != nil {
					return err
				}
			}
		}
		dropCached()
	}
	ids := make([]string, 0, len(settings.sessions))
	for id, eligible := range settings.sessions {
		if !eligible || id == targetID {
			continue
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		if len(attemptFailures) > 0 {
			return errors.Join(attemptFailures...)
		}
		return errors.New("没有其他已成功登录的 SSH 跳板会话")
	}
	var candidates []localRouteCandidate
	var failures []error
	for _, id := range ids {
		relay := settings.document.HostByID(id)
		if relay == nil || relay.Disabled || relay.NoRelay {
			continue
		}
		relayRoute, routeErr := a.routeForHostContext(ctx, *relay)
		if routeErr != nil || len(relayRoute.Hops) == 0 {
			if routeErr != nil {
				failures = append(failures, fmt.Errorf("%s 路由: %w", relay.Name, routeErr))
			}
			continue
		}
		address := net.JoinHostPort(relayRoute.Hops[0].Host, fmt.Sprint(nonZeroPort(relayRoute.Hops[0].Port)))
		rtt, probeErr := probeControllerRouteMedian(ctx, relayRoute.SOCKS, address)
		if probeErr != nil {
			failures = append(failures, fmt.Errorf("%s 探测: %w", relay.Name, retryableLocalRouteFailure(ctx, probeErr)))
			continue
		}
		candidates = append(candidates, localRouteCandidate{name: relay.Name, prefix: relayRoute.Hops, proxy: relayRoute.SOCKS, rtt: rtt, cached: id == cachedID, lastSuccess: relayRouteLastSuccess(settings.document, id)})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].cached != candidates[j].cached {
			return candidates[i].cached
		}
		// A cache is a deliberate low-exposure fast path. Once it has failed,
		// however, the remaining pool is ranked by the measured TCP median as
		// promised by the UI; a stale success timestamp must not make us choose
		// a slower or newly-unreachable relay.
		if candidates[i].rtt != candidates[j].rtt {
			return candidates[i].rtt < candidates[j].rtt
		}
		if candidates[i].lastSuccess.IsZero() != candidates[j].lastSuccess.IsZero() {
			return !candidates[i].lastSuccess.IsZero()
		}
		return candidates[i].lastSuccess.After(candidates[j].lastSuccess)
	})
	for _, candidate := range candidates {
		hostID := hostIDByName(settings.document, candidate.name)
		if ok, err := tryCandidate(candidate, hostID); ok || err != nil {
			return err
		}
	}
	failures = append(failures, attemptFailures...)
	if len(failures) == 0 {
		return errors.New("没有可用的 SSH 跳板")
	}
	return errors.Join(failures...)
}

func (a *App) runLocalRoutedMethod(ctx context.Context, operation transfer.Operation, original *endpoint.Remote, direction strategy.Direction, proxy *connector.SOCKS5, prefix []connector.Hop, method strategy.Method) error {
	return a.runLocalRoutedMethodAt(ctx, operation, original, direction, proxy, prefix, "", method)
}

// runLocalRoutedMethodAt is the same controller-side route as
// runLocalRoutedMethod, with an optional final-hop address override. Hans
// userspace exposes a layer-3 tunnel address for the remote server. Keeping
// the override at the route boundary makes it impossible for the subsequent
// SSH dial to silently fall back to the remote's original, unreachable
// address while still retaining the configured account and host-key policy.
func (a *App) runLocalRoutedMethodAt(ctx context.Context, operation transfer.Operation, original *endpoint.Remote, direction strategy.Direction, proxy *connector.SOCKS5, prefix []connector.Hop, finalHost string, method strategy.Method) error {
	settings := a.settingsFor(ctx)
	host, ok := settings.document.HostByName(original.Name())
	if !ok {
		return fmt.Errorf("传输对端主机配置不存在: %s", original.Name())
	}
	route, err := a.controllerTransferRoute(ctx, host, proxy, prefix)
	if err != nil {
		return err
	}
	if err := overrideFinalHopHost(&route, finalHost); err != nil {
		return err
	}
	connected, err := endpoint.DialSSH(ctx, host.Name, host.HostFingerprint, route)
	if err != nil {
		return retryableLocalRouteFailure(ctx, err)
	}
	var cleanups []func() error
	defer func() {
		for index := len(cleanups) - 1; index >= 0; index-- {
			_ = cleanups[index]()
		}
		_ = connected.Close()
	}()
	routed := operation
	if direction == strategy.SourcePush {
		routed.Destination = connected
	} else {
		routed.Source = connected
	}
	// An approved remote high-privilege view may be backed by a configured
	// root SSH identity. In that case use a real root SSH session for native
	// rsync/SCP instead of reconnecting the ordinary browsing account. The
	// sudo-backed view deliberately falls through to the encrypted agent path
	// below because a sudo password cannot safely be injected into the native
	// rsync/SCP protocol stream.
	remoteSide := strategy.TargetPull
	if direction == strategy.TargetPull {
		remoteSide = strategy.SourcePush
	}
	if access := accessFor(ctx); access != nil && access.files[remoteSide] != nil && (method == strategy.Rsync || method == strategy.SCP) {
		rootRemote, rootErr := a.openLocalElevatedNativeRemote(ctx, connected, host, access, direction)
		if rootErr == nil {
			defer rootRemote.Close()
			rootOperation := localRoutedOperationWithRemote(access, operation, rootRemote, direction)
			nativeCtx := context.WithValue(ctx, preserveNativeRemoteKey{}, true)
			if method == strategy.Rsync {
				return runRsync(nativeCtx, rootRemote, rootOperation)
			}
			return runFlySSHSCP(nativeCtx, rootRemote, rootOperation)
		}
		return retryableLocalRouteFailure(ctx, fmt.Errorf("已批准远端高权视图无法建立 root SSH 原生通道：%w", rootErr))
	}
	routed = fileOperationKeepingRemote(ctx, routed, connected)
	elevatedRemoteFiles := false
	if access := accessFor(ctx); access != nil {
		if access.files[remoteSide] != nil && !isLocalEndpoint(access.files[remoteSide]) {
			var architecture strings.Builder
			if err := connected.Exec(ctx, "uname -m", endpoint.ExecOptions{Stdout: &architecture}); err != nil {
				return fmt.Errorf("探测路由远端高权架构: %w", err)
			}
			agent, cleanupAgent, err := a.startTransferAgentForSide(ctx, connected, strings.TrimSpace(architecture.String()), true, "", remoteSide)
			if err != nil {
				return fmt.Errorf("启动路由远端高权 agent: %w", err)
			}
			files, err := agent.OpenFiles(ctx)
			if err != nil {
				_ = cleanupAgent()
				return fmt.Errorf("打开路由远端高权文件视图: %w", err)
			}
			cleanups = append(cleanups, cleanupAgent)
			if remoteSide == strategy.SourcePush {
				routed.Source = files
			} else {
				routed.Destination = files
			}
			elevatedRemoteFiles = true
			routed.PreserveOwner = access.files[strategy.TargetPull] != nil
		}
	}
	switch method {
	case strategy.Rsync:
		// runRsync reconnects the ordinary SSH account and therefore cannot
		// honor the elevated file view above. Let the queued encrypted stream
		// attempt use the approved privileged channel instead of reporting a
		// misleading permission failure from a lower-privilege subprocess.
		if elevatedRemoteFiles {
			return errors.New("远端已使用提权文件视图，rsync 改用加密流")
		}
		return runRsync(ctx, connected, routed)
	case strategy.SCP:
		if elevatedRemoteFiles {
			return errors.New("远端已使用提权文件视图，SCP 改用加密流")
		}
		return runFlySSHSCP(ctx, connected, routed)
	case strategy.MemoryStream:
		_, err := transfer.Run(ctx, routed)
		return err
	case strategy.EncryptedStream:
		return a.runLocalEncryptedStream(ctx, routed, connected, direction)
	case strategy.NcatTar:
		return a.runLocalNcatTar(ctx, routed, connected, direction)
	default:
		return fmt.Errorf("本机↔远端路由不支持方法 %s", method)
	}
}

func overrideFinalHopHost(route *connector.Route, finalHost string) error {
	if strings.TrimSpace(finalHost) == "" {
		return nil
	}
	if route == nil || len(route.Hops) == 0 {
		return errors.New("本机路由没有最终 SSH hop")
	}
	host := strings.TrimSpace(strings.Trim(finalHost, "[]"))
	if net.ParseIP(host) == nil {
		return fmt.Errorf("Hans tunnel address is not an IP: %q", finalHost)
	}
	// The Hans server is the final configured endpoint. Earlier configured
	// hops describe how the controller reached that endpoint before Hans was
	// available. Keeping them would make connector.Dial open the first hop
	// outside the tunnel, then attempt a nested direct-tcpip chain. Collapse to
	// the final hop so the selected SOCKS proxy dials the Hans tunnel address
	// directly while retaining that hop's credentials and host-key pin.
	final := route.Hops[len(route.Hops)-1]
	final.Host = host
	route.Hops = []connector.Hop{final}
	return nil
}

// localRoutedOperationWithRemote keeps any separately approved local file
// view while replacing the remote side with the explicitly configured root
// SSH session. It must not call fileOperationKeepingRemote because that helper
// intentionally restores the task's ordinary remote file view by endpoint
// name, which would undo this root-account selection.
func localRoutedOperationWithRemote(access *transferAccess, operation transfer.Operation, remote *endpoint.Remote, direction strategy.Direction) transfer.Operation {
	result := operation
	if direction == strategy.SourcePush {
		result.Destination = remote
		if access.files[strategy.SourcePush] != nil && isLocalEndpoint(access.files[strategy.SourcePush]) {
			result.Source = access.files[strategy.SourcePush]
		}
	} else {
		result.Source = remote
		if access.files[strategy.TargetPull] != nil && isLocalEndpoint(access.files[strategy.TargetPull]) {
			result.Destination = access.files[strategy.TargetPull]
		}
	}
	result.Baseline = access.baseline
	result.PreserveOwner = access.files[strategy.TargetPull] != nil
	return result
}

// openLocalElevatedNativeRemote dials the same selected route as the current
// local↔remote candidate, then changes only the final hop to the host's
// explicitly configured high-privilege account. No ordinary key, agent key or
// saved ordinary password is reused for that account.
func (a *App) openLocalElevatedNativeRemote(ctx context.Context, connected *endpoint.Remote, host config.Host, access *transferAccess, direction strategy.Direction) (*endpoint.Remote, error) {
	if connected == nil {
		return nil, errors.New("高权原生通道缺少已选路由")
	}
	route, err := a.rootRouteForHost(ctx, connected.Route(), host)
	if err != nil {
		return nil, err
	}
	if len(route.Hops) == 0 {
		return nil, errors.New("高权原生通道没有 SSH hop")
	}
	final := route.Hops[len(route.Hops)-1]
	rootRemote, err := endpoint.DialSSH(ctx, connected.Name(), final.HostKey.PinnedSHA256, route)
	if err != nil {
		return nil, err
	}
	// Make the account transition explicit in the task scope. This guards
	// against a future caller accidentally using the root route without the
	// already-approved side and keeps this helper tied to the current job.
	if access == nil || access.files[directionForRemoteSide(direction)] == nil {
		_ = rootRemote.Close()
		return nil, errors.New("高权原生通道缺少对应的任务批准")
	}
	return rootRemote, nil
}

func directionForRemoteSide(direction strategy.Direction) strategy.Direction {
	if direction == strategy.SourcePush {
		return strategy.TargetPull
	}
	return strategy.SourcePush
}

// runLocalEncryptedStream uses the Linux helper only on the remote side and
// carries the other side's archive over a pinned TLS channel reached through
// the already-selected SSH route. This is the local↔SSH equivalent of the
// remote↔remote encrypted stream: it works when SFTP is unavailable, keeps the
// destination staged until the helper has acknowledged the archive, and then
// reuses the ordinary SHA-256 move gate.
func (a *App) runLocalEncryptedStream(ctx context.Context, operation transfer.Operation, remote *endpoint.Remote, direction strategy.Direction) (resultErr error) {
	return a.runLocalCarrierStream(ctx, operation, remote, direction, strategy.EncryptedStream, "")
}

func (a *App) runLocalNcatTar(ctx context.Context, operation transfer.Operation, remote *endpoint.Remote, direction strategy.Direction) error {
	return a.runLocalCarrierStream(ctx, operation, remote, direction, strategy.NcatTar, "ncat")
}

func (a *App) runLocalCarrierStream(ctx context.Context, operation transfer.Operation, remote *endpoint.Remote, direction strategy.Direction, method strategy.Method, carrier string) (resultErr error) {
	if access := accessFor(ctx); access != nil {
		if err := strategy.Authorize(ctx, strategy.Attempt{Direction: direction, Method: method}, strategy.ListenRisk); err != nil {
			return err
		}
	}
	if remote == nil {
		return errors.New("本机↔远端加密流缺少远端端点")
	}
	operation = fileOperationKeepingRemote(ctx, operation, remote)
	before, err := transfer.SnapshotForOperation(ctx, operation)
	if err != nil {
		return err
	}
	if len(before.Items) == 0 {
		return errors.New("加密流源清单为空")
	}
	if _, err := operation.Destination.Stat(ctx, operation.TargetPath); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return errors.New("目标已存在，加密流原子根路径跳过并改用控制机流式合并")
	}
	var architecture strings.Builder
	if err := remote.Exec(ctx, "uname -m", endpoint.ExecOptions{Stdout: &architecture}); err != nil {
		return fmt.Errorf("探测远端 agent 架构: %w", err)
	}
	remoteSide := strategy.TargetPull
	if direction == strategy.TargetPull {
		remoteSide = strategy.SourcePush
	}
	agent, cleanupAgent, err := a.startTransferAgentForSide(ctx, remote, strings.TrimSpace(architecture.String()), needsElevation(ctx, remoteSide, false), "", remoteSide)
	if err != nil {
		return fmt.Errorf("启动本机↔远端加密流 agent: %w", err)
	}
	defer finishAgentCleanup(&resultErr, cleanupAgent)

	partial := operation.TargetPath + ".dragfm-partial-" + randomTransferToken(8)
	if direction == strategy.SourcePush {
		return a.runLocalEncryptedPush(ctx, operation, remote, agent, before, partial, carrier)
	}
	return a.runLocalEncryptedPull(ctx, operation, remote, agent, before, partial, carrier)
}

func (a *App) runLocalEncryptedPush(ctx context.Context, operation transfer.Operation, remote *endpoint.Remote, agent *remoteagent.Session, before transfer.Manifest, partial, carrier string) (retErr error) {
	var activeJob string
	var lastErr error
	for _, port := range randomPorts(5) {
		if err := ctx.Err(); err != nil {
			return err
		}
		job, token := "local-stream-receive-"+randomTransferToken(8), randomTransferToken(32)
		candidate, err := agent.ListenPortContext(ctx, "listen-receive", job, partial, token, operation.PreserveOwner, "", strconv.Itoa(port))
		if err != nil {
			lastErr = fmt.Errorf("远端监听端口 %d: %w", port, err)
			continue
		}
		activeJob = job
		conn, dialErr := dialLocalStreamCarrier(ctx, remote, candidate, token, carrier)
		connected := dialErr == nil
		if dialErr == nil {
			stopConnection := context.AfterFunc(ctx, func() { _ = conn.Close() })
			dialErr = writeEndpointArchive(ctx, conn, operation.Source, operation.SourcePath, before, operation)
			if dialErr == nil {
				dialErr = readArchiveAckContext(ctx, conn)
			}
			stopConnection()
		}
		if closeErr := connClose(conn); dialErr == nil {
			dialErr = closeErr
		}
		if !connected {
			if stopErr := stopLocalStreamListener(ctx, agent, activeJob); stopErr != nil {
				return transfer.PreserveSource(errors.Join(dialErr, stopErr))
			}
		} else {
			waitErr := agent.WaitContext(ctx, activeJob)
			if dialErr == nil {
				dialErr = waitErr
			}
		}
		if dialErr == nil {
			if err := operation.Destination.Rename(ctx, partial, operation.TargetPath, false); err != nil {
				return err
			}
			return finishAcceleratedMove(ctx, operation, before, "本机↔远端加密流")
		}
		lastErr = dialErr
		if !transfer.Retryable(dialErr) {
			if discardErr := agent.DiscardPartialContext(ctx, partial); discardErr != nil {
				return transfer.PreserveSource(errors.Join(dialErr, discardErr))
			}
			return dialErr
		}
		if stopErr := stopLocalStreamListener(ctx, agent, activeJob); stopErr != nil {
			return transfer.PreserveSource(errors.Join(dialErr, stopErr))
		}
		if discardErr := agent.DiscardPartialContext(ctx, partial); discardErr != nil {
			return transfer.PreserveSource(errors.Join(dialErr, discardErr))
		}
		activeJob = ""
	}
	if lastErr == nil {
		lastErr = errors.New("本机↔远端加密流没有可用随机端口")
	}
	return lastErr
}

func (a *App) runLocalEncryptedPull(ctx context.Context, operation transfer.Operation, remote *endpoint.Remote, agent *remoteagent.Session, before transfer.Manifest, partial, carrier string) (retErr error) {
	var lastErr error
	for _, port := range randomPorts(5) {
		if err := ctx.Err(); err != nil {
			return err
		}
		job, token := "local-stream-send-"+randomTransferToken(8), randomTransferToken(32)
		listener, err := agent.ListenPortContext(ctx, "listen-send", job, operation.SourcePath, token, false, "", strconv.Itoa(port))
		if err != nil {
			lastErr = fmt.Errorf("远端发送端口 %d: %w", port, err)
			continue
		}
		conn, dialErr := dialLocalStreamCarrier(ctx, remote, listener, token, carrier)
		connected := dialErr == nil
		if dialErr == nil {
			stopConnection := context.AfterFunc(ctx, func() { _ = conn.Close() })
			dialErr = readEndpointArchive(ctx, conn, operation.Destination, partial, operation.PreserveOwner)
			if dialErr == nil {
				dialErr = writeArchiveAckContext(ctx, conn)
			}
			stopConnection()
		}
		if closeErr := connClose(conn); dialErr == nil {
			dialErr = closeErr
		}
		if !connected {
			if stopErr := stopLocalStreamListener(ctx, agent, listener.Job); stopErr != nil {
				return transfer.PreserveSource(errors.Join(dialErr, stopErr))
			}
		} else {
			waitErr := agent.WaitContext(ctx, listener.Job)
			if dialErr == nil {
				dialErr = waitErr
			}
		}
		if dialErr == nil {
			if err := operation.Destination.Rename(ctx, partial, operation.TargetPath, false); err != nil {
				return err
			}
			return finishAcceleratedMove(ctx, operation, before, "本机↔远端加密流")
		}
		lastErr = dialErr
		if !transfer.Retryable(dialErr) {
			if removeErr := operation.Destination.Remove(ctx, partial, before.Items[0].Mode.IsDir()); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				return transfer.PreserveSource(errors.Join(dialErr, removeErr))
			}
			return dialErr
		}
		if stopErr := stopLocalStreamListener(ctx, agent, listener.Job); stopErr != nil {
			return transfer.PreserveSource(errors.Join(dialErr, stopErr))
		}
		if removeErr := operation.Destination.Remove(ctx, partial, before.Items[0].Mode.IsDir()); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			return transfer.PreserveSource(errors.Join(dialErr, removeErr))
		}
	}
	if lastErr == nil {
		lastErr = errors.New("本机↔远端加密流没有可用随机端口")
	}
	return lastErr
}

func dialLocalStream(ctx context.Context, remote *endpoint.Remote, listener remoteagent.Listener, token string) (net.Conn, error) {
	return dialLocalStreamCarrier(ctx, remote, listener, token, "")
}

func dialLocalStreamCarrier(ctx context.Context, remote *endpoint.Remote, listener remoteagent.Listener, token, carrier string) (net.Conn, error) {
	if len(listener.Addresses) == 0 {
		return nil, errors.New("远端 agent 未返回监听地址")
	}
	var raw net.Conn
	var lastErr error
	for _, address := range listener.Addresses {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		connection, err := dialSSHForward(ctx, remote, net.JoinHostPort(address, listener.Port))
		if err != nil {
			lastErr = err
			continue
		}
		raw = connection
		break
	}
	if raw == nil {
		return nil, fmt.Errorf("SSH 到远端 agent 监听失败: %w", lastErr)
	}
	if carrier == "ncat" {
		wrapped, err := agentservice.NcatCarrier(ctx, raw)
		if err != nil {
			return nil, err
		}
		raw = wrapped
	}
	pin, err := hex.DecodeString(listener.Pin)
	if err != nil || len(pin) != sha256.Size {
		_ = raw.Close()
		return nil, errors.New("远端 agent 证书 pin 无效")
	}
	tlsConn := tls.Client(raw, &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // certificate is pinned below
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) != 1 {
				return errors.New("远端 agent 返回了异常证书链")
			}
			digest := sha256.Sum256(state.PeerCertificates[0].Raw)
			if !equalBytes(digest[:], pin) {
				return errors.New("远端 agent 证书 pin 不匹配")
			}
			return nil
		},
	})
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	if _, err := io.WriteString(tlsConn, token+"\n"); err != nil {
		_ = tlsConn.Close()
		return nil, err
	}
	var acknowledged [1]byte
	if _, err := io.ReadFull(tlsConn, acknowledged[:]); err != nil || acknowledged[0] != 1 {
		_ = tlsConn.Close()
		return nil, errors.New("远端 agent 数据通道认证失败")
	}
	return tlsConn, nil
}

func dialSSHForward(ctx context.Context, remote *endpoint.Remote, address string) (net.Conn, error) {
	type result struct {
		conn net.Conn
		err  error
	}
	results := make(chan result, 1)
	go func() {
		conn, err := remote.SSHClient().Dial("tcp", address)
		results <- result{conn: conn, err: err}
	}()
	select {
	case result := <-results:
		return result.conn, result.err
	case <-ctx.Done():
		_ = remote.Close()
		go func() {
			result := <-results
			if result.conn != nil {
				_ = result.conn.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

func connClose(conn net.Conn) error {
	if conn == nil {
		return nil
	}
	return conn.Close()
}

func stopLocalStreamListener(ctx context.Context, agent *remoteagent.Session, job string) error {
	err := agent.StopListenerContext(ctx, job)
	if err != nil && strings.Contains(err.Error(), "unknown listener job") {
		// Wait removes a normally completed listener. A failed archive may
		// therefore already have been joined before cleanup reaches this point.
		return nil
	}
	return err
}

func readArchiveAckContext(ctx context.Context, reader io.Reader) error {
	result := make(chan error, 1)
	go func() {
		var acknowledgement [1]byte
		if _, err := io.ReadFull(reader, acknowledgement[:]); err != nil {
			result <- fmt.Errorf("远端未确认完整归档: %w", err)
			return
		}
		if acknowledgement[0] != 1 {
			result <- errors.New("远端拒绝归档")
			return
		}
		result <- nil
	}()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func writeArchiveAckContext(ctx context.Context, writer io.Writer) error {
	result := make(chan error, 1)
	go func() {
		_, err := writer.Write([]byte{1})
		result <- err
	}()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func equalBytes(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var diff byte
	for index := range left {
		diff |= left[index] ^ right[index]
	}
	return diff == 0
}

func writeEndpointArchive(ctx context.Context, writer io.Writer, source endpoint.Endpoint, root string, before transfer.Manifest, operation transfer.Operation) error {
	gzipWriter := gzip.NewWriter(writer)
	tarWriter := tar.NewWriter(gzipWriter)
	for _, item := range before.Items {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := item.Relative
		if name == "" {
			name = "."
		}
		header, err := localArchiveHeader(name, item)
		if err != nil {
			return err
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			return err
		}
		if !item.Mode.IsRegular() {
			continue
		}
		reader, err := source.Open(ctx, item.SourcePath)
		if err != nil {
			return fmt.Errorf("打开源文件 %q: %w", item.SourcePath, err)
		}
		hash := sha256.New()
		var extra [1]byte
		written, copyErr := io.CopyN(io.MultiWriter(tarWriter, hash), reader, item.Size)
		if copyErr != nil || written != item.Size {
			_ = reader.Close()
			return errors.Join(copyErr, transfer.ErrSourceChanged)
		}
		count, readErr := reader.Read(extra[:])
		closeErr := reader.Close()
		if count != 0 || (readErr != nil && !errors.Is(readErr, io.EOF)) || closeErr != nil {
			return errors.Join(readErr, closeErr, transfer.ErrSourceChanged)
		}
		if item.SHA256 != "" && hex.EncodeToString(hash.Sum(nil)) != item.SHA256 {
			return transfer.ErrSourceChanged
		}
		if operation.Progress != nil {
			operation.Progress(transfer.Progress{Stage: "copy", Path: item.Relative, BytesDone: written, BytesTotal: before.Bytes, Method: "encrypted-stream"})
		}
	}
	return errors.Join(tarWriter.Close(), gzipWriter.Close())
}

func localArchiveHeader(name string, item transfer.ManifestItem) (*tar.Header, error) {
	header := &tar.Header{Name: name, Mode: int64(item.Mode.Perm()), Size: item.Size, ModTime: item.ModifiedTime(), Uid: int(item.UID), Gid: int(item.GID)}
	switch {
	case item.Mode.IsDir():
		header.Typeflag = tar.TypeDir
		header.Size = 0
	case item.Mode&fs.ModeSymlink != 0:
		header.Typeflag, header.Linkname, header.Size = tar.TypeSymlink, item.LinkTarget, 0
	case item.Mode.IsRegular():
		header.Typeflag = tar.TypeReg
	default:
		return nil, fmt.Errorf("加密流不支持特殊文件类型 %s", item.Mode.Type())
	}
	return header, nil
}

func readEndpointArchive(ctx context.Context, reader io.Reader, destination endpoint.Endpoint, target string, preserveOwner bool) (retErr error) {
	gzipReader, err := gzip.NewReader(reader)
	if err != nil {
		return err
	}
	defer gzipReader.Close()
	tarReader := tar.NewReader(gzipReader)
	first, err := tarReader.Next()
	if err != nil {
		return fmt.Errorf("加密流归档缺少根成员: %w", err)
	}
	if first.Name != "." {
		return errors.New("加密流归档根成员必须为 .")
	}
	if _, err := destination.Stat(ctx, target); err == nil {
		return fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	seen := map[string]bool{".": true}
	rootIsDir := first.Typeflag == tar.TypeDir
	var directories []archiveDirectory
	if rootIsDir {
		if err := destination.MkdirAll(ctx, target, 0700); err != nil {
			return err
		}
		copy := *first
		directories = append(directories, archiveDirectory{path: target, header: &copy})
	} else if err := receiveArchiveEntry(ctx, destination, target, first, tarReader, preserveOwner); err != nil {
		return err
	}
	for {
		header, nextErr := tarReader.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return nextErr
		}
		if !rootIsDir {
			return errors.New("非目录归档根成员不能包含子成员")
		}
		member, err := cleanArchiveMember(header.Name)
		if err != nil || seen[member] {
			return fmt.Errorf("无效或重复的归档成员 %q", header.Name)
		}
		seen[member] = true
		memberParts := append([]string{target}, strings.Split(member, "/")...)
		memberPath := destination.Join(memberParts...)
		if err := ensureArchiveParents(ctx, destination, target, member); err != nil {
			return err
		}
		if header.Typeflag == tar.TypeDir {
			if err := destination.MkdirAll(ctx, memberPath, 0700); err != nil {
				return err
			}
			copy := *header
			directories = append(directories, archiveDirectory{path: memberPath, header: &copy})
			continue
		}
		if err := receiveArchiveEntry(ctx, destination, memberPath, header, tarReader, preserveOwner); err != nil {
			return err
		}
	}
	if _, err := io.Copy(io.Discard, gzipReader); err != nil {
		return err
	}
	for index := len(directories) - 1; index >= 0; index-- {
		if err := restoreLocalArchiveMetadata(ctx, destination, directories[index].path, directories[index].header, preserveOwner); err != nil {
			return err
		}
	}
	return nil
}

type archiveDirectory struct {
	path   string
	header *tar.Header
}

func cleanArchiveMember(value string) (string, error) {
	if value == "" || strings.ContainsRune(value, '\x00') || path.IsAbs(value) {
		return "", errors.New("archive member is not relative")
	}
	clean := path.Clean(value)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("archive member escapes root")
	}
	return clean, nil
}

func ensureArchiveParents(ctx context.Context, destination endpoint.Endpoint, root, member string) error {
	parts := strings.Split(member, "/")
	current := root
	for _, part := range parts[:len(parts)-1] {
		current = destination.Join(current, part)
		entry, err := destination.Stat(ctx, current)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			if err := destination.MkdirAll(ctx, current, 0700); err != nil {
				return err
			}
			continue
		}
		if !entry.Mode.IsDir() || entry.Mode&fs.ModeSymlink != 0 {
			return fmt.Errorf("归档父路径不是实际目录: %s", current)
		}
	}
	return nil
}

func receiveArchiveEntry(ctx context.Context, destination endpoint.Endpoint, target string, header *tar.Header, reader io.Reader, preserveOwner bool) error {
	switch header.Typeflag {
	case tar.TypeReg, tar.TypeRegA:
		if header.Size < 0 {
			return errors.New("归档文件大小无效")
		}
		writer, err := destination.CreateAtomic(ctx, target, fs.FileMode(header.Mode).Perm())
		if err != nil {
			return err
		}
		committed := false
		defer func() {
			if !committed {
				_ = writer.Abort()
			}
		}()
		if _, err := io.CopyN(writer, reader, header.Size); err != nil {
			return err
		}
		if err := writer.Commit(); err != nil {
			return err
		}
		committed = true
		if err := restoreLocalArchiveMetadata(ctx, destination, target, header, preserveOwner); err != nil {
			return err
		}
		return nil
	case tar.TypeSymlink:
		if err := destination.Symlink(ctx, header.Linkname, target); err != nil {
			return err
		}
		return restoreLocalArchiveMetadata(ctx, destination, target, header, preserveOwner)
	default:
		return fmt.Errorf("加密流归档不支持类型 %d", header.Typeflag)
	}
}

func restoreLocalArchiveMetadata(ctx context.Context, destination endpoint.Endpoint, target string, header *tar.Header, preserveOwner bool) error {
	if preserveOwner {
		setter, ok := destination.(interface {
			SetOwner(context.Context, string, uint32, uint32) error
		})
		if !ok {
			return errors.New("目标端不支持保留所有权")
		}
		if err := setter.SetOwner(ctx, target, uint32(header.Uid), uint32(header.Gid)); err != nil {
			return err
		}
	}
	if header.Typeflag != tar.TypeSymlink {
		if err := destination.Chmod(ctx, target, fs.FileMode(header.Mode).Perm()); err != nil {
			return err
		}
		if err := destination.Chtimes(ctx, target, header.ModTime, header.ModTime); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) controllerTransferRoute(ctx context.Context, host config.Host, proxy *connector.SOCKS5, prefix []connector.Hop) (connector.Route, error) {
	base, err := a.controllerBaseRoute(ctx, host)
	if err != nil {
		return connector.Route{}, err
	}
	if len(prefix) > 0 {
		base.Hops = append(append([]connector.Hop(nil), prefix...), base.Hops...)
		// A target's saved SOCKS is a controller-side route for ordinary
		// browsing. Once a relay prefix is selected, the controller must use
		// the relay's first-hop route and must not silently retain the target's
		// unrelated proxy.
		base.SOCKS = nil
	}
	if proxy != nil {
		base.SOCKS = proxy
	}
	return base, nil
}

// Pool candidates replace the target's ordinary browsing proxy. Resolve the
// target hop credentials and host-key policy, but ignore a stale/disabled
// DefaultSOCKSID so one pool candidate can recover another route.
func (a *App) controllerBaseRoute(ctx context.Context, host config.Host) (connector.Route, error) {
	host.DefaultSOCKSID = ""
	return a.routeForHostContext(ctx, host)
}

func parseSOCKSConfig(value config.SOCKSProxy) (connector.SOCKS5, error) {
	if value.Spec != "" {
		return routespec.ParseSOCKS(value.Spec)
	}
	if value.Address == "" {
		return connector.SOCKS5{}, errors.New("SOCKS 地址为空")
	}
	return connector.SOCKS5{Address: value.Address, Username: value.Username, Password: value.Password}, nil
}

func socksID(document config.Document, name string) string {
	for _, value := range document.SOCKS {
		if value.Name == name {
			return value.ID
		}
	}
	return name
}

func hostIDByName(document config.Document, name string) string {
	if host, ok := document.HostByName(name); ok {
		return host.ID
	}
	return name
}

func relayRouteLastSuccess(document config.Document, relayID string) time.Time {
	var latest time.Time
	for _, item := range document.Relays {
		if item.RelayHostID == relayID && item.LastSuccess.After(latest) {
			latest = item.LastSuccess
		}
	}
	return latest
}

func nonZeroPort(port int) int {
	if port == 0 {
		return 22
	}
	return port
}

func probeControllerRoute(ctx context.Context, proxy *connector.SOCKS5, address string) (time.Duration, error) {
	if proxy != nil {
		return probeControllerSOCKSMedian(ctx, *proxy, address)
	}
	started := time.Now()
	dialer := net.Dialer{Timeout: 6 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return 0, err
	}
	_ = conn.Close()
	return time.Since(started), nil
}

func probeControllerRouteMedian(ctx context.Context, proxy *connector.SOCKS5, address string) (time.Duration, error) {
	samples := make([]time.Duration, 0, 3)
	var failures []error
	for attempt := 0; attempt < 3; attempt++ {
		value, err := probeControllerRoute(ctx, proxy, address)
		if err == nil {
			samples = append(samples, value)
		} else {
			failures = append(failures, err)
		}
	}
	if len(samples) < 2 {
		return 0, errors.Join(failures...)
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	return samples[len(samples)/2], nil
}

func probeControllerSOCKS(ctx context.Context, proxy connector.SOCKS5, address string) (time.Duration, error) {
	started := time.Now()
	resultCh := make(chan probeResult, 1)
	go func() {
		conn, err := flysocks.DialViaSocks5(proxy.Address, address, proxy.Username, proxy.Password)
		resultCh <- probeResult{conn: conn, err: err}
	}()
	timer := time.NewTimer(6 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		go closeProbeResult(resultCh)
		return 0, ctx.Err()
	case result := <-resultCh:
		if result.conn != nil {
			_ = result.conn.Close()
		}
		if result.err != nil {
			return 0, result.err
		}
		return time.Since(started), nil
	case <-timer.C:
		go closeProbeResult(resultCh)
		return 0, context.DeadlineExceeded
	}
}

func probeControllerSOCKSMedian(ctx context.Context, proxy connector.SOCKS5, address string) (time.Duration, error) {
	samples := make([]time.Duration, 0, 3)
	var failures []error
	for attempt := 0; attempt < 3; attempt++ {
		value, err := probeControllerSOCKS(ctx, proxy, address)
		if err == nil {
			samples = append(samples, value)
		} else {
			failures = append(failures, err)
		}
	}
	if len(samples) < 2 {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, localRouteFailure{message: errors.Join(failures...).Error()}
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	return samples[len(samples)/2], nil
}

func retryableLocalRouteFailure(ctx context.Context, err error) error {
	if err == nil || ctx.Err() != nil || !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return localRouteFailure{message: err.Error()}
}

type probeResult struct {
	conn net.Conn
	err  error
}

func closeProbeResult(results <-chan probeResult) {
	result := <-results
	if result.conn != nil {
		_ = result.conn.Close()
	}
}
