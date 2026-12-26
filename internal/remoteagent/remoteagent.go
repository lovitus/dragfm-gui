package remoteagent

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flyssh/flyssh/pkg/connector"
	flytransfer "github.com/flyssh/flyssh/pkg/transfer"
	"github.com/lovitus/dragfm-gui/internal/activity"
	"github.com/lovitus/dragfm-gui/internal/agentproto"
	"github.com/lovitus/dragfm-gui/internal/assets"
	"github.com/lovitus/dragfm-gui/internal/config"
	"github.com/lovitus/dragfm-gui/internal/endpoint"
	"github.com/lovitus/dragfm-gui/internal/transfer"
	"golang.org/x/crypto/ssh"
)

const markerName = ".dragfm-owner-v1"

type Session struct {
	Protocol          *agentproto.Conn
	Directory         string
	remote            *endpoint.Remote
	ssh               io.Closer
	ctx               context.Context
	done              chan struct{}
	stdin             io.WriteCloser
	once              sync.Once
	abortOnce         sync.Once
	closeErr          error
	callMu            sync.Mutex
	elevated          bool
	sudoAuthenticated bool
	sudoPassword      string
	filesMu           sync.Mutex
	files             []*endpoint.Remote
	filesErr          error // protected by filesMu; unconfirmed file startup
	installation      config.WorkspaceRecord
	workspace         *Workspace
	journal           WorkspaceJournal
}

// WorkspaceJournal commits intent/inode records synchronously. remove=true is
// sent only after acknowledged cleanup, never merely after closing a channel.
type WorkspaceJournal func(record config.WorkspaceRecord, remove bool) error

// True only after a password-bearing sudo invocation completed the helper
// handshake. A configured root SSH route or an already-root account is not
// evidence that an offered sudo password was accepted.
func (s *Session) SudoAuthenticated() bool { return s.sudoAuthenticated }

type Listener struct {
	Job       string
	Port      string
	Pin       string
	Addresses []string
}

type marker struct {
	Version int       `json:"version"`
	Created time.Time `json:"created"`
	Nonce   string    `json:"nonce"`
}

func (s *Session) Call(action string, options, secret map[string]string) (map[string]string, error) {
	return s.CallContext(context.Background(), action, options, secret)
}

// CallContext aborts the SSH helper channel when its owning transfer is
// cancelled. A helper session is intentionally single-use after cancellation;
// this guarantees a blocked native child (rsync/scp/Hans) cannot keep the
// global queue or shutdown path stuck indefinitely.
func (s *Session) call(ctx context.Context, action string, options, secret map[string]string) (map[string]string, error) {
	if s == nil || s.Protocol == nil {
		return nil, errors.New("remote helper is not running")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stopCancellation := context.AfterFunc(ctx, s.abortTransport)
	defer stopCancellation()
	s.callMu.Lock()
	defer s.callMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Receiving actions can create the first inode before sending a response.
	// Persist the scoped absent-path intent first, in a separate read-only
	// registration round trip, before permitting any payload writer to start.
	if s.journal != nil {
		incoming := ""
		switch action {
		case "listen-receive", "connect-receive":
			incoming = options["path"]
		case "scp-download", "rsync-download":
			incoming = options["target"]
		}
		if incoming != "" {
			if !validPartialPath(incoming) {
				return nil, transfer.PreserveSource(errors.New("journaled receiver requires a scoped partial path"))
			}
			if _, err := s.exchange(ctx, "track-partial", map[string]string{"path": incoming}, nil); err != nil {
				return nil, err
			}
		}
	}
	return s.exchange(ctx, action, options, secret)
}

// callMu serializes both protocol frames and the install's durable metadata.
func (s *Session) exchange(ctx context.Context, action string, options, secret map[string]string) (map[string]string, error) {
	id := randomHex(12)
	requestOptions := make(map[string]string, len(options)+1)
	for key, value := range options {
		requestOptions[key] = value
	}
	requestOptions["progress"] = "true"
	if s.journal != nil {
		requestOptions["journal"] = "true"
	}
	request := agentproto.Request{Version: agentproto.ProtocolVersion, ID: id, Action: action, Options: requestOptions, Secret: secret}
	if err := s.Protocol.Send(request); err != nil {
		return nil, &flytransfer.ExitUnconfirmedError{Cause: errors.Join(ctx.Err(), err)}
	}
	for {
		var response agentproto.Response
		if err := s.Protocol.Receive(&response); err != nil {
			return nil, &flytransfer.ExitUnconfirmedError{Cause: errors.Join(ctx.Err(), err)}
		}
		if response.ID != id || response.Version != agentproto.ProtocolVersion {
			return nil, &flytransfer.ExitUnconfirmedError{Cause: errors.New("invalid remote helper response")}
		}
		if response.Progress {
			count, err := strconv.ParseInt(response.Values["wire_bytes"], 10, 64)
			if err != nil || count < 0 {
				return nil, &flytransfer.ExitUnconfirmedError{Cause: errors.New("invalid helper activity counter")}
			}
			if s.ctx != nil {
				activity.Report(s.ctx, response.Values["action"], count)
			}
			continue
		}
		var journalErr error
		if s.journal != nil && action != "remove-owned-temp" && response.ErrorCode != "partial_identity_unconfirmed" {
			journalErr = s.recordPartials(response.Values["partials"])
		}
		if !response.OK {
			if response.ErrorCode == "exit_unconfirmed" {
				return nil, errors.Join(&flytransfer.ExitUnconfirmedError{Cause: errors.New(response.Error)}, journalErr)
			}
			if response.ErrorCode == "partial_identity_unconfirmed" {
				return nil, transfer.PreserveSource(errors.New(response.Error))
			}
			return nil, errors.Join(errors.New(response.Error), journalErr)
		}
		return response.Values, journalErr
	}
}

func (s *Session) Listen(action, job, path, token string, preserveOwner bool) (Listener, error) {
	return s.ListenAt(action, job, path, token, preserveOwner, "")
}
func (s *Session) ListenAt(action, job, path, token string, preserveOwner bool, bind string) (Listener, error) {
	return s.ListenPort(action, job, path, token, preserveOwner, bind, "")
}

func (s *Session) ListenPort(action, job, path, token string, preserveOwner bool, bind, port string) (Listener, error) {
	values, err := s.Call(action, map[string]string{"job": job, "path": path, "preserve_owner": strconv.FormatBool(preserveOwner), "bind": bind, "port": port, "ack": "true"}, map[string]string{"token": token})
	if err != nil {
		return Listener{}, err
	}
	addresses := strings.Split(values["addresses"], ",")
	filtered := addresses[:0]
	for _, address := range addresses {
		if strings.TrimSpace(address) != "" {
			filtered = append(filtered, strings.TrimSpace(address))
		}
	}
	if values["port"] == "" || values["pin"] == "" || len(filtered) == 0 {
		return Listener{}, errors.New("remote helper returned no reachable listener address")
	}
	return Listener{Job: job, Port: values["port"], Pin: values["pin"], Addresses: filtered}, nil
}

func (s *Session) Connect(action, path, address, token, pin string, proxy *connector.SOCKS5, route string, preserveOwner bool) error {
	return s.ConnectWithCarrier("", action, path, address, token, pin, proxy, route, preserveOwner)
}

func (s *Session) ConnectWithCarrier(carrier, action, path, address, token, pin string, proxy *connector.SOCKS5, route string, preserveOwner bool) error {
	secret := map[string]string{"token": token, "pin": pin}
	if proxy != nil {
		secret["socks_address"], secret["socks_username"], secret["socks_password"] = proxy.Address, proxy.Username, proxy.Password
	}
	if route != "" {
		secret["route"] = route
	}
	_, err := s.Call(action, map[string]string{"path": path, "address": address, "preserve_owner": strconv.FormatBool(preserveOwner), "carrier": carrier, "ack": "true"}, secret)
	return err
}

func (s *Session) Wait(job string) error {
	_, err := s.Call("wait", map[string]string{"job": job}, nil)
	return err
}

func (s *Session) StopListener(job string) error {
	_, err := s.Call("listener-stop", map[string]string{"job": job}, nil)
	return err
}

func (s *Session) DiscardPartial(path string) error {
	_, err := s.Call("discard-partial", map[string]string{"path": path}, nil)
	return err
}

func (s *Session) SCP(action, source, target, route string, directory bool) error {
	return s.SCPContext(context.Background(), action, source, target, route, directory)
}

func (s *Session) SCPContext(ctx context.Context, action, source, target, route string, directory bool, peerHelper ...string) error {
	options := map[string]string{"source": source, "target": target, "directory": fmt.Sprintf("%t", directory)}
	if len(peerHelper) > 0 {
		options["peer_helper"] = peerHelper[0]
	}
	_, err := s.CallContext(ctx, action, options, map[string]string{"route": route})
	return err
}

func (s *Session) Rsync(action, source, target, route string) error {
	return s.RsyncContext(context.Background(), action, source, target, route)
}

func (s *Session) RsyncContext(ctx context.Context, action, source, target, route string, peerHelper ...string) error {
	options := map[string]string{"source": source, "target": target}
	if len(peerHelper) > 0 {
		options["peer_helper"] = peerHelper[0]
	}
	_, err := s.CallContext(ctx, action, options, map[string]string{"route": route})
	return err
}

func (s *Session) ProbeTCP(address string) (time.Duration, error) {
	values, err := s.Call("tcp-probe", map[string]string{"address": address}, nil)
	if err != nil {
		return 0, err
	}
	milliseconds, err := strconv.ParseInt(values["median_ms"], 10, 64)
	return time.Duration(milliseconds) * time.Millisecond, err
}

func (s *Session) Commit(partial, target string, overwrite bool) error {
	_, err := s.Call("path-commit", map[string]string{"partial": partial, "target": target, "overwrite": strconv.FormatBool(overwrite)}, nil)
	return err
}

func (s *Session) RemovePath(target string, directory bool) error {
	_, err := s.Call("path-remove", map[string]string{"path": target, "directory": strconv.FormatBool(directory)}, nil)
	return err
}

func (s *Session) Manifest(target string) (transfer.Manifest, error) {
	values, err := s.Call("filesystem-manifest", map[string]string{"path": target}, nil)
	if err != nil {
		return transfer.Manifest{}, err
	}
	var manifest transfer.Manifest
	if err := json.Unmarshal([]byte(values["manifest"]), &manifest); err != nil {
		return transfer.Manifest{}, fmt.Errorf("decode helper manifest: %w", err)
	}
	return manifest, nil
}

func InstallHans(ctx context.Context, session *Session, architecture string) (_ string, result error) {
	if session == nil || session.remote == nil {
		return "", errors.New("remote helper is not running")
	}
	compressed, payload, expectedHash, err := assets.LinuxHansBundle(architecture)
	if err != nil {
		return "", err
	}
	session.filesMu.Lock()
	defer session.filesMu.Unlock()
	defer func() {
		if result != nil && (!transfer.Retryable(result) || errors.Is(result, endpoint.ErrCommandExitUnconfirmed)) {
			session.filesErr = errors.Join(session.filesErr, result)
		}
	}()
	if session.done != nil {
		select {
		case <-session.done:
			return "", errors.New("remote helper is closed")
		default:
		}
	}
	installCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if session.done != nil {
		go func() {
			select {
			case <-session.done:
				cancel()
			case <-installCtx.Done():
			}
		}()
	}
	if session.ctx != nil {
		stopParent := context.AfterFunc(session.ctx, cancel)
		defer stopParent()
	}
	if err := installCtx.Err(); err != nil {
		return "", err
	}
	target, err := installBinary(installCtx, session.remote, session.workspace, session.Directory, "hans", compressed, payload, expectedHash, "remote Hans SHA-256 mismatch")
	if err != nil && errors.Is(err, endpoint.ErrCommandExitUnconfirmed) {
		return "", transfer.PreserveSource(err)
	}
	return target, err
}

func (s *Session) StartHansServer(job, binary, network, identity, lease, passphrase string) (string, error) {
	values, err := s.Call("hans-server-start", map[string]string{"job": job, "binary": binary, "network": network, "identity": identity, "lease": lease}, map[string]string{"passphrase": passphrase})
	return values["fingerprint"], err
}

func (s *Session) StartHansClient(job, binary, server, socks, identity, passphrase, fingerprint string) error {
	_, err := s.Call("hans-client-start", map[string]string{"job": job, "binary": binary, "server": server, "socks": socks, "identity": identity}, map[string]string{"passphrase": passphrase, "fingerprint": fingerprint})
	return err
}

func (s *Session) ProcessDiagnostics(ctx context.Context, job string) (string, error) {
	values, err := s.CallContext(ctx, "process-diagnostics", map[string]string{"job": job}, nil)
	return values["output"], err
}
func (s *Session) ProcessStatus(ctx context.Context, job string) error {
	_, err := s.CallContext(ctx, "process-status", map[string]string{"job": job}, nil)
	return err
}
func (s *Session) ProbeSOCKSTCP(ctx context.Context, proxyAddress, targetAddress string) error {
	_, err := s.CallContext(ctx, "socks-tcp-probe", map[string]string{"proxy": proxyAddress, "target": targetAddress}, nil)
	return err
}
func (s *Session) StopProcess(job string) error {
	_, err := s.Call("process-stop", map[string]string{"job": job}, nil)
	return err
}

// Start requires a task-owned transport (normally Remote.Fork). Cancellation
// may close it to unblock local I/O; that is never remote process-exit evidence.
func Start(ctx context.Context, remote *endpoint.Remote, architecture string, journals ...WorkspaceJournal) (*Session, error) {
	return start(ctx, remote, architecture, false, "", journals...)
}

func StartElevated(ctx context.Context, remote *endpoint.Remote, architecture, sudoPassword string, journals ...WorkspaceJournal) (*Session, error) {
	return start(ctx, remote, architecture, true, sudoPassword, journals...)
}

func start(ctx context.Context, remote *endpoint.Remote, architecture string, elevated bool, sudoPassword string, journals ...WorkspaceJournal) (*Session, error) {
	if remote == nil {
		return nil, errors.New("remote endpoint is required")
	}
	if strings.ContainsAny(sudoPassword, "\r\n") {
		return nil, errors.New("sudo password must fit on one input line")
	}
	if len(journals) > 1 {
		return nil, errors.New("helper installation requires at most one recovery journal")
	}
	var journal WorkspaceJournal
	var registrars []func(config.WorkspaceRecord) error
	if len(journals) == 1 && journals[0] != nil {
		journal = journals[0]
		registrars = append(registrars, func(record config.WorkspaceRecord) error { return journal(record, false) })
	}
	compressed, payload, expectedHash, err := assets.LinuxAgentBundle(architecture)
	if err != nil {
		return nil, err
	}
	installation, err := createWorkspaceDirectory(ctx, remote, "/tmp", registrars...)
	if err != nil {
		return nil, err
	}
	directory := installation.Directory
	// Before exec there cannot be a helper child. Still use the pinned marker
	// and exclusive directory lock, never a blind recursive absolute-path rm.
	cleanup := func(failure error) error {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := installation.remove(cleanupCtx); err != nil {
			return errors.Join(failure, transfer.PreserveSource(fmt.Errorf("helper installation %q retained: %w", directory, err)))
		}
		if journal != nil {
			if err := journal(installation.Record(), true); err != nil {
				return errors.Join(failure, transfer.PreserveSource(fmt.Errorf("helper installation recovery record could not be retired: %w", err)))
			}
		}
		return failure
	}
	binaryPath, err := installBinary(ctx, remote, installation, directory, "dragfm-agent", compressed, payload, expectedHash, "remote helper SHA-256 mismatch")
	if err != nil {
		if errors.Is(err, endpoint.ErrCommandExitUnconfirmed) {
			// A compressed installer may still be writing inside the workspace.
			// Retain the marked directory and recovery record for safe recovery.
			return nil, transfer.PreserveSource(err)
		}
		return nil, cleanup(err)
	}
	handshakeCtx, stopDeadline := context.WithTimeout(ctx, 15*time.Second)
	defer stopDeadline()
	stopHandshake := watchStartup(handshakeCtx, remote)
	defer stopHandshake()
	sshSession, err := remote.SSHClient().NewSession()
	if err != nil {
		return nil, cleanup(err)
	}
	stdin, err := sshSession.StdinPipe()
	if err != nil {
		_ = sshSession.Close()
		return nil, cleanup(err)
	}
	stdout, err := sshSession.StdoutPipe()
	if err != nil {
		_ = sshSession.Close()
		return nil, cleanup(err)
	}
	var stderr helperOutput
	sshSession.Stderr = &stderr
	if elevated {
		var uid bytes.Buffer
		if err := remote.Exec(ctx, "id -u", endpoint.ExecOptions{Stdout: &uid}); err == nil && strings.TrimSpace(uid.String()) == "0" {
			elevated = false
		}
	}
	command, sudoPrompt := helperCommand(binaryPath, "", elevated, sudoPassword != "")
	if err := sshSession.Start(command); err != nil {
		_ = sshSession.Close()
		// The exec request may have reached the server before its reply was
		// lost. Keep the marked directory rather than guessing it never ran.
		return nil, &flytransfer.ExitUnconfirmedError{Cause: fmt.Errorf("start remote helper: %w", err)}
	}
	if elevated && sudoPassword != "" {
		if _, err := io.WriteString(stdin, sudoInput(sudoPassword, sudoPrompt)); err != nil {
			exitErr := waitStartupExit(sshSession, stdin, remote)
			failure := fmt.Errorf("send sudo credential: %w", err)
			if exitErr != nil {
				return nil, transfer.PreserveSource(errors.Join(failure, exitErr))
			}
			return nil, cleanup(failure)
		}
	}
	protocol, err := agentproto.Client(stdout, stdin)
	if err == nil && sudoPrompt != "" {
		// stdout and stderr are drained concurrently. Wait for the explicit
		// stderr boundary before deciding whether sudo requested a password.
		err = stderr.waitFor(handshakeCtx, sudoResultMarker(sudoPrompt))
	}
	stopHandshake()
	err = errors.Join(err, handshakeCtx.Err())
	if err != nil {
		exitErr := waitStartupExit(sshSession, stdin, remote)
		failure := fmt.Errorf("helper handshake: %w: %s", err, stderr.String())
		if exitErr != nil {
			return nil, transfer.PreserveSource(errors.Join(failure, exitErr))
		}
		return nil, cleanup(failure)
	}
	session := &Session{Protocol: protocol, Directory: directory, remote: remote, ssh: sshSession, stdin: stdin, elevated: elevated, sudoAuthenticated: sudoPrompt != "" && strings.Contains(stderr.String(), sudoPrompt), ctx: ctx, done: make(chan struct{}), installation: installation.Record(), workspace: installation, journal: journal}
	if elevated {
		session.sudoPassword = sudoPassword
	}
	if journal == nil {
		// GUI recovery is an explicit queued operation against exact vault
		// records. Starting a new helper must not also scan unrelated installs.
		if _, err := session.Call("cleanup-stale-temps", map[string]string{"keep": directory, "older_seconds": strconv.FormatInt(int64((24*time.Hour)/time.Second), 10)}, nil); err != nil {
			return nil, errors.Join(fmt.Errorf("clean stale remote helpers: %w", err), session.Close())
		}
	}
	go func() {
		select {
		case <-ctx.Done():
			_ = session.Close()
		case <-session.done:
		}
	}()
	return session, nil
}

func quotePOSIX(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }

// CreateDirectory creates a lease-aware helper installation. Every entrypoint
// locks it before consuming input; helper children inherit the directory fd.
// mkdir is exclusive: an existing path, including a symlink, is never adopted.
func CreateDirectory(ctx context.Context, remote endpoint.Endpoint, parent string) (string, error) {
	work, err := createWorkspaceDirectory(ctx, remote, parent)
	if err != nil {
		return "", err
	}
	return work.Directory, nil
}

func CleanupStale(ctx context.Context, remote *endpoint.Remote, olderThan time.Duration) error {
	return CleanupWorkspaces(ctx, remote, "/tmp", olderThan)
}

func writeAtomic(ctx context.Context, remote endpoint.Endpoint, path string, data []byte, mode fs.FileMode) error {
	writer, err := remote.CreateAtomic(ctx, path, mode)
	if err != nil {
		return err
	}
	if _, err := writer.Write(data); err != nil {
		return errors.Join(err, writer.Abort())
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(err, writer.Abort())
	}
	if err := writer.Commit(); err != nil {
		return errors.Join(err, writer.Abort())
	}
	return nil
}

const (
	installHashMismatchExit      = 75
	installCapabilityMissingExit = 76
)

func installViaShell(ctx context.Context, remote endpoint.Endpoint, workspace *Workspace, directory, name string, stream []byte, compressed bool, expectedHash, mismatchMessage string) (string, error) {
	target := remote.Join(directory, name)
	tmpName := ".dragfm-bin-" + randomHex(8)
	var scriptBuilder strings.Builder
	scriptBuilder.WriteString("set -e; set +x; export LC_ALL=C; unset GZIP; umask 077\n")
	if workspace != nil {
		// Validate workspace identity/marker and acquire shared flock BEFORE
		// checking gzip capability, so lock contention (exit 73) or marker
		// tampering (exit 1) never falls through to exit 76. Because lockScript
		// itself verifies the marker with sha256sum, sha256sum is already present.
		scriptBuilder.WriteString(workspace.lockScript(false))
		scriptBuilder.WriteString("\n")
		if compressed {
			scriptBuilder.WriteString("if ! command -v gzip >/dev/null 2>&1; then exit 76; fi\n")
		}
		// lockScript pinned cwd to parent and validated base; enter via relative base, never re-resolving an absolute path.
		scriptBuilder.WriteString("cd -P -- " + quotePOSIX(path.Base(workspace.Directory)) + "\n")
	} else {
		if compressed {
			scriptBuilder.WriteString("if ! command -v gzip >/dev/null 2>&1 || ! command -v sha256sum >/dev/null 2>&1; then exit 76; fi\n")
		} else {
			scriptBuilder.WriteString("if ! command -v sha256sum >/dev/null 2>&1; then exit 76; fi\n")
		}
		scriptBuilder.WriteString("cd -P -- " + quotePOSIX(directory) + "\n")
	}
	scriptBuilder.WriteString("tmp=" + quotePOSIX(tmpName) + "\n")
	scriptBuilder.WriteString("trap 'command rm -f -- \"$tmp\"' EXIT\n")
	scriptBuilder.WriteString("set -C\n")
	if compressed {
		scriptBuilder.WriteString("command gzip -dc > \"$tmp\"\n")
	} else {
		scriptBuilder.WriteString("command cat > \"$tmp\"\n")
	}
	scriptBuilder.WriteString("actual=$(command sha256sum < \"$tmp\")\n")
	scriptBuilder.WriteString("actual=${actual%% *}\n")
	scriptBuilder.WriteString("if [ \"$actual\" != " + quotePOSIX(expectedHash) + " ]; then exit 75; fi\n")
	scriptBuilder.WriteString("command chmod 0700 -- \"$tmp\"\n")
	scriptBuilder.WriteString("command mv -f -- \"$tmp\" " + quotePOSIX(name) + "\n")
	scriptBuilder.WriteString("trap - EXIT\n")
	scriptBuilder.WriteString("printf '%s\\n' \"$actual\"\n")
	var stdout bytes.Buffer
	err := remote.Exec(ctx, workspaceShell(scriptBuilder.String()), endpoint.ExecOptions{Stdin: bytes.NewReader(stream), Stdout: &stdout})
	if err == nil {
		if strings.TrimSpace(stdout.String()) == expectedHash {
			return target, nil
		}
		return "", errors.New(mismatchMessage)
	}
	if errors.Is(err, endpoint.ErrCommandExitUnconfirmed) {
		return "", errors.Join(ctx.Err(), err)
	}
	if ctx.Err() != nil {
		return "", errors.Join(ctx.Err(), err)
	}
	if hasExitStatus(err, installHashMismatchExit) {
		return "", errors.New(mismatchMessage)
	}
	return "", err
}

func installBinary(ctx context.Context, remote endpoint.Endpoint, workspace *Workspace, directory, name string, compressed, payload []byte, expectedHash, mismatchMessage string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return "", errors.New("invalid remote binary name")
	}
	if !isSHA256Hex(expectedHash) {
		return "", errors.New(mismatchMessage)
	}
	target := remote.Join(directory, name)
	// Fast path: stream the already-compressed .gz payload over SSH stdin into
	// gzip -dc and verify SHA-256 on the remote host before atomic chmod+rename.
	// For version-2 Workspaces, both compressed and missing-gzip uncompressed
	// paths execute inside workspace.lockScript(false) so fd 9's shared lock is
	// held across the entire write, hash verification, chmod, and rename.
	if len(compressed) > 0 {
		installed, err := installViaShell(ctx, remote, workspace, directory, name, compressed, true, expectedHash, mismatchMessage)
		if err == nil {
			return installed, nil
		}
		if errors.Is(err, endpoint.ErrCommandExitUnconfirmed) || ctx.Err() != nil || err.Error() == mismatchMessage {
			return "", err
		}
		if workspace != nil {
			// On a version-2 Workspace, only explicit missing gzip (exit 76)
			// falls back — and it stays inside a leased uncompressed shell.
			if !hasExitStatus(err, installCapabilityMissingExit) {
				return "", err
			}
			return installViaShell(ctx, remote, workspace, directory, name, payload, false, expectedHash, mismatchMessage)
		}
		if hasAnyExitStatus(err) && !hasExitStatus(err, installCapabilityMissingExit) {
			return "", err
		}
	} else if workspace != nil {
		return installViaShell(ctx, remote, workspace, directory, name, payload, false, expectedHash, mismatchMessage)
	}
	// Non-workspace fallback when exec or gzip/sha256sum is unavailable.
	if err := writeAtomic(ctx, remote, target, payload, 0700); err != nil {
		return "", err
	}
	actualHash, err := remoteHash(ctx, remote, target)
	if err != nil {
		return "", err
	}
	if actualHash != expectedHash {
		return "", errors.New(mismatchMessage)
	}
	return target, nil
}

func hasExitStatus(err error, code int) bool {
	if err == nil {
		return false
	}
	var sshExit *ssh.ExitError
	if errors.As(err, &sshExit) {
		return sshExit.ExitStatus() == code
	}
	var exitStatus interface{ ExitCode() int }
	if errors.As(err, &exitStatus) {
		return exitStatus.ExitCode() == code
	}
	return false
}

func hasAnyExitStatus(err error) bool {
	if err == nil {
		return false
	}
	var sshExit *ssh.ExitError
	if errors.As(err, &sshExit) {
		return true
	}
	var exitStatus interface{ ExitCode() int }
	return errors.As(err, &exitStatus)
}

func isSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	for index := 0; index < len(value); index++ {
		c := value[index]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func remoteHash(ctx context.Context, remote endpoint.Endpoint, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Prefer computing SHA-256 on the authenticated remote host rather than
	// downloading multi-megabyte helper binaries back over SFTP.
	var stdout bytes.Buffer
	script := "set -e; set +x; export LC_ALL=C; actual=$(command sha256sum < " + quotePOSIX(path) + "); printf '%s\\n' \"${actual%% *}\""
	if err := remote.Exec(ctx, workspaceShell(script), endpoint.ExecOptions{Stdout: &stdout}); err == nil {
		digest := strings.ToLower(strings.TrimSpace(stdout.String()))
		if isSHA256Hex(digest) {
			return digest, nil
		}
	} else if errors.Is(err, endpoint.ErrCommandExitUnconfirmed) {
		return "", errors.Join(ctx.Err(), err)
	} else if ctx.Err() != nil {
		return "", errors.Join(ctx.Err(), err)
	}
	reader, err := remote.Open(ctx, path)
	if err != nil {
		return "", err
	}
	defer reader.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, reader); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func randomHex(size int) string {
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(value)
}
