package webgui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"time"

	"github.com/flyssh/flyssh/pkg/connector"
	flysocks "github.com/flyssh/flyssh/pkg/socks"
	"github.com/lovitus/dragfm-gui/internal/config"
	"github.com/lovitus/dragfm-gui/internal/endpoint"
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
		for _, method := range []strategy.Method{strategy.Rsync, strategy.SCP, strategy.MemoryStream} {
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
		for _, method := range []strategy.Method{strategy.Rsync, strategy.SCP, strategy.MemoryStream} {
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
		if candidates[i].lastSuccess.IsZero() != candidates[j].lastSuccess.IsZero() {
			return !candidates[i].lastSuccess.IsZero()
		}
		return candidates[i].rtt < candidates[j].rtt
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
	settings := a.settingsFor(ctx)
	host, ok := settings.document.HostByName(original.Name())
	if !ok {
		return fmt.Errorf("传输对端主机配置不存在: %s", original.Name())
	}
	route, err := a.controllerTransferRoute(ctx, host, proxy, prefix)
	if err != nil {
		return err
	}
	connected, err := endpoint.DialSSH(ctx, host.Name, host.HostFingerprint, route)
	if err != nil {
		return retryableLocalRouteFailure(ctx, err)
	}
	defer connected.Close()
	routed := operation
	if direction == strategy.SourcePush {
		routed.Destination = connected
	} else {
		routed.Source = connected
	}
	routed = fileOperationKeepingRemote(ctx, routed, connected)
	switch method {
	case strategy.Rsync:
		return runRsync(ctx, connected, routed)
	case strategy.SCP:
		return runFlySSHSCP(ctx, connected, routed)
	case strategy.MemoryStream:
		_, err := transfer.Run(ctx, routed)
		return err
	default:
		return fmt.Errorf("本机↔远端路由不支持方法 %s", method)
	}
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
