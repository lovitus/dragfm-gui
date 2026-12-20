package webgui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"runtime"
	"strings"
	"time"

	"github.com/flyssh/flyssh/pkg/connector"
	"github.com/lovitus/dragfm-gui/internal/assets"
	"github.com/lovitus/dragfm-gui/internal/localhans"
	"github.com/lovitus/dragfm-gui/internal/remoteagent"
	"github.com/lovitus/dragfm-gui/internal/strategy"
	"github.com/lovitus/dragfm-gui/internal/transfer"
)

// runLocalHans handles the controller-local side of the Hans fallback. The
// remote endpoint is the server because the controller already has an SSH
// route to that endpoint. This keeps the local process userspace-only and
// limits elevation to the remote side that needs the temporary ICMP server.
// The local Hans client exposes a loopback SOCKS proxy, which is then fed back
// into the normal local↔remote route queue so all existing rsync/SCP/stream,
// root-view and move-integrity rules remain in force.
func (a *App) runLocalHans(ctx context.Context, operation transfer.Operation, preflight transfer.PreflightReport) (resultErr error) {
	remote, direction, ok := localRemotePair(operation)
	if !ok {
		return errors.New("本机 Hans 仅用于本机与一个 SSH 端点")
	}
	if runtime.GOOS == "windows" {
		return errors.New("Windows 控制机没有内嵌 Hans v1.7.0，继续其他传输路径")
	}
	if remote == nil {
		return errors.New("本机 Hans 缺少远端端点")
	}
	remoteArchitecture := preflight.TargetCapabilities.Architecture
	remoteSide := strategy.TargetPull
	if direction == strategy.TargetPull {
		remoteArchitecture = preflight.SourceCapabilities.Architecture
		remoteSide = strategy.SourcePush
	}
	if strings.TrimSpace(remoteArchitecture) == "" {
		return errors.New("本机 Hans 无法确定远端架构")
	}
	host, exists := a.settingsFor(ctx).document.HostByName(remote.Name())
	if !exists {
		return fmt.Errorf("本机 Hans 主机配置不存在: %s", remote.Name())
	}
	route, err := a.routeForHostContext(ctx, host)
	if err != nil {
		return err
	}
	if len(route.Hops) == 0 {
		return errors.New("本机 Hans 远端 SSH 路由为空")
	}
	serverPort := route.Hops[len(route.Hops)-1].Port
	if serverPort == 0 {
		serverPort = 22
	}
	serverRoot, err := remoteIsRoot(ctx, remote)
	if err != nil {
		// A shell-specific id probe must not hide an explicitly configured root
		// SSH identity. In that case continue through the approved root route.
		if host.RootUser == "" && len(host.RootKeyIDs) == 0 {
			return retryableLocalRouteFailure(ctx, fmt.Errorf("探测本机 Hans 远端权限: %w", err))
		}
		serverRoot = false
	}
	sudoPassword := ""
	if access := accessFor(ctx); access != nil {
		sudoPassword = access.passwords[remoteSide]
	}
	serverAgent, cleanupServer, err := a.startTransferAgentForSide(ctx, remote, strings.TrimSpace(remoteArchitecture), !serverRoot, sudoPassword, remoteSide)
	if err != nil {
		return retryableLocalRouteFailure(ctx, fmt.Errorf("启动本机 Hans 远端 agent: %w", err))
	}
	defer finishAgentCleanup(&resultErr, cleanupServer)
	serverBinary, err := remoteagent.InstallHans(ctx, serverAgent, remoteArchitecture)
	if err != nil {
		return retryableLocalRouteFailure(ctx, err)
	}
	network := randomHansNetwork()
	serverTunnelIP := strings.TrimSuffix(network, ".0") + ".1"
	passphrase := randomTransferToken(32)
	serverJob := "local-hans-server-" + randomTransferToken(8)
	serverIdentity := remote.Join(serverAgent.Directory, "local-hans-server.key")
	serverLease := remote.Join(serverAgent.Directory, "local-hans-leases")
	fingerprint, err := serverAgent.StartHansServer(serverJob, serverBinary, network, serverIdentity, serverLease, passphrase)
	if err != nil {
		return retryableLocalRouteFailure(ctx, err)
	}
	defer func() {
		if stopErr := serverAgent.StopProcess(serverJob); stopErr != nil {
			resultErr = errors.Join(resultErr, transfer.PreserveSource(fmt.Errorf("本机 Hans server 清理未确认: %w", stopErr)))
		}
	}()
	controllerBinary, _, err := assets.Hans(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return retryableLocalRouteFailure(ctx, err)
	}
	addresses, _ := remoteIPv4s(ctx, remote)
	addresses = prependAddress(addresses, remote.ConnectionHost())
	var failures []error
	for _, address := range addresses {
		if err := ctx.Err(); err != nil {
			return err
		}
		if net.ParseIP(strings.Trim(address, "[]")) == nil && strings.ContainsAny(address, " /\t\r\n") {
			continue
		}
		for _, port := range randomPorts(5) {
			socksAddress := net.JoinHostPort("127.0.0.1", fmt.Sprint(port))
			client, clientErr := localhans.StartClient(ctx, controllerBinary, address, socksAddress, passphrase, fingerprint)
			if clientErr != nil {
				failures = append(failures, fmt.Errorf("%s:%d: %w", address, port, clientErr))
				continue
			}
			completed := false
			func() {
				defer func() {
					if stopErr := client.Stop(); stopErr != nil {
						failures = append(failures, transfer.PreserveSource(fmt.Errorf("本机 Hans client 清理未确认: %w", stopErr)))
					}
				}()
				targetAddress := net.JoinHostPort(serverTunnelIP, fmt.Sprint(serverPort))
				if waitErr := waitForLocalHansSOCKS(ctx, client, socksAddress, targetAddress, serverAgent, serverJob); waitErr != nil {
					failures = append(failures, fmt.Errorf("%s:%d: %w", address, port, waitErr))
					return
				}
				proxy := &connector.SOCKS5{Address: socksAddress}
				for _, method := range localRoutedMethods {
					attempt := strategy.Attempt{Tier: strategy.Hans, RouteName: "server=" + remote.Name(), Direction: direction, Method: method}
					err := strategy.Observe(ctx, attempt, func(ctx context.Context) error {
						return a.runLocalRoutedMethodAt(ctx, operation, remote, direction, proxy, nil, serverTunnelIP, method)
					})
					if err == nil {
						completed = true
						return
					}
					if !transfer.Retryable(err) {
						failures = append(failures, err)
						return
					}
					failures = append(failures, fmt.Errorf("%s: %w", method, err))
				}
			}()
			if completed {
				return nil
			}
		}
	}
	if len(failures) == 0 {
		return retryableLocalRouteFailure(ctx, errors.New("本机 Hans 没有可用远端地址"))
	}
	return retryableLocalRouteFailure(ctx, errors.Join(failures...))
}

func waitForLocalHansSOCKS(ctx context.Context, client *localhans.Process, proxyAddress, targetAddress string, server *remoteagent.Session, serverJob string) error {
	var last error
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !client.Alive() {
			return fmt.Errorf("本机 Hans client 已退出: %s", client.Diagnostics())
		}
		if err := server.ProcessStatus(ctx, serverJob); err != nil {
			return fmt.Errorf("Hans server: %w", err)
		}
		if err := localhans.ProbeSOCKS(ctx, proxyAddress, targetAddress); err == nil {
			return nil
		} else {
			last = err
		}
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	serverLog, _ := server.ProcessDiagnostics(ctx, serverJob)
	return fmt.Errorf("本机 Hans SOCKS 就绪失败: %w; server: %s; client: %s", last, serverLog, client.Diagnostics())
}
