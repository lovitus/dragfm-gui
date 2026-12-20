package localhans

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lovitus/dragfm-gui/internal/boundedbuf"
)

const outputLimit = 8192

// Process owns one task-scoped Hans process and its private temporary files.
// The passphrase is written through an inherited descriptor and never appears
// in argv, the environment, or a temporary file.
type Process struct {
	cmd       *exec.Cmd
	directory string
	output    *boundedbuf.Buffer
	done      chan struct{}
	err       error
	stopOnce  sync.Once
	stopErr   error
}

func (p *Process) Diagnostics() string {
	if p == nil || p.output == nil {
		return ""
	}
	return strings.TrimSpace(p.output.String())
}

func (p *Process) Alive() bool {
	if p == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *Process) Stop() error {
	if p == nil {
		return nil
	}
	p.stopOnce.Do(func() {
		select {
		case <-p.done:
		default:
			if p.cmd.Process != nil {
				_ = p.cmd.Process.Signal(os.Interrupt)
			}
			select {
			case <-p.done:
			case <-time.After(2 * time.Second):
				if p.cmd.Process != nil {
					_ = p.cmd.Process.Kill()
				}
				select {
				case <-p.done:
				case <-time.After(2 * time.Second):
					p.stopErr = errors.New("本机 Hans 进程退出未确认，临时目录已保留")
				}
			}
		}
		if p.stopErr == nil && p.directory != "" {
			if err := os.RemoveAll(p.directory); err != nil {
				p.stopErr = fmt.Errorf("清理本机 Hans 临时目录: %w", err)
			}
		}
	})
	return p.stopErr
}

// StartServer starts the official Hans v1.7.0 server and returns its pinned
// identity fingerprint. If elevated is true, sudo receives its credential via
// stdin while Hans receives the tunnel passphrase through fd 3.
func StartServer(ctx context.Context, binary []byte, network, lease, passphrase, sudoPassword string, elevated bool) (*Process, string, error) {
	if len(binary) == 0 || network == "" || lease == "" || passphrase == "" {
		return nil, "", errors.New("本机 Hans server 参数不完整")
	}
	directory, binaryPath, identity, err := prepare(binary)
	if err != nil {
		return nil, "", err
	}
	identityCommand := exec.CommandContext(ctx, binaryPath, "--show-identity", "--identity-file", identity)
	var identityOutput boundedbuf.Buffer
	identityCommand.Stdout = &identityOutput
	identityCommand.Stderr = &identityOutput
	if err := identityCommand.Run(); err != nil {
		_ = os.RemoveAll(directory)
		return nil, "", fmt.Errorf("本机 Hans identity: %w: %s", err, identityOutput.String())
	}
	fields := strings.Fields(identityOutput.String())
	if len(fields) == 0 {
		_ = os.RemoveAll(directory)
		return nil, "", errors.New("本机 Hans 没有返回 server fingerprint")
	}
	process, err := start(ctx, binaryPath, directory, []string{"-f", "--require-v5", "--passphrase-file", "/proc/self/fd/3", "--identity-file", identity, "-s", network, "--lease-file", lease}, passphrase, sudoPassword, elevated)
	if err != nil {
		_ = os.RemoveAll(directory)
		return nil, "", err
	}
	return process, fields[len(fields)-1], nil
}

// StartClient starts the userspace Hans SOCKS client on the controller.
func StartClient(ctx context.Context, binary []byte, server, socks, passphrase, fingerprint string) (*Process, error) {
	if len(binary) == 0 || server == "" || socks == "" || passphrase == "" || fingerprint == "" {
		return nil, errors.New("本机 Hans client 参数不完整")
	}
	directory, binaryPath, identity, err := prepare(binary)
	if err != nil {
		return nil, err
	}
	args := []string{"-f", "--require-v5", "--passphrase-file", "/proc/self/fd/3", "--identity-file", identity, "-c", server, "--feature", "userspace", "--socks5", socks, "--server-fingerprint", fingerprint, "--device-id-file", identity + ".device-id"}
	process, err := start(ctx, binaryPath, directory, args, passphrase, "", false)
	if err != nil {
		_ = os.RemoveAll(directory)
		return nil, err
	}
	return process, nil
}

func prepare(binary []byte) (string, string, string, error) {
	cacheRoot, err := os.UserCacheDir()
	if err != nil || strings.TrimSpace(cacheRoot) == "" {
		return "", "", "", errors.New("无法确定本机 Hans 私有缓存目录")
	}
	cacheRoot = filepath.Join(cacheRoot, "dragfm-gui", "hans")
	if err := os.MkdirAll(cacheRoot, 0700); err != nil {
		return "", "", "", fmt.Errorf("创建本机 Hans 私有缓存目录: %w", err)
	}
	if err := os.Chmod(cacheRoot, 0700); err != nil {
		return "", "", "", fmt.Errorf("限制本机 Hans 私有缓存目录权限: %w", err)
	}
	directory, err := os.MkdirTemp(cacheRoot, ".dragfm-hans-")
	if err != nil {
		return "", "", "", err
	}
	if err := os.Chmod(directory, 0700); err != nil {
		_ = os.RemoveAll(directory)
		return "", "", "", err
	}
	binaryPath := filepath.Join(directory, "hans")
	identity := filepath.Join(directory, "identity.key")
	if err := os.WriteFile(binaryPath, binary, 0700); err != nil {
		_ = os.RemoveAll(directory)
		return "", "", "", err
	}
	return directory, binaryPath, identity, nil
}

func start(ctx context.Context, binaryPath, directory string, args []string, passphrase, sudoPassword string, elevated bool) (*Process, error) {
	if strings.ContainsAny(passphrase+sudoPassword, "\r\n") {
		return nil, errors.New("Hans credential must fit on one input line")
	}
	passphrasePath := "/proc/self/fd/3"
	if runtime.GOOS != "linux" {
		passphrasePath = "/dev/fd/3"
	}
	for index := range args {
		if args[index] == "/proc/self/fd/3" {
			args[index] = passphrasePath
		}
	}
	commandArgs := args
	var command *exec.Cmd
	if elevated {
		if sudoPassword == "" {
			commandArgs = append([]string{"-n", "--", binaryPath}, args...)
		} else {
			commandArgs = append([]string{"-S", "-p", "", "--", binaryPath}, args...)
		}
		command = exec.CommandContext(ctx, "sudo", commandArgs...)
	} else {
		command = exec.CommandContext(ctx, binaryPath, args...)
	}
	command.Dir = directory
	command.WaitDelay = 2 * time.Second
	output := &boundedbuf.Buffer{}
	command.Stdout, command.Stderr = output, output
	if elevated && sudoPassword != "" {
		command.Stdin = strings.NewReader(sudoPassword + "\n")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	command.ExtraFiles = []*os.File{reader}
	process := &Process{cmd: command, directory: directory, output: output, done: make(chan struct{})}
	if err := command.Start(); err != nil {
		_ = reader.Close()
		_ = writer.Close()
		return nil, err
	}
	_ = reader.Close()
	if _, err := io.WriteString(writer, passphrase+"\n"); err != nil {
		_ = writer.Close()
		_ = command.Process.Kill()
		_ = command.Wait()
		return nil, err
	}
	_ = writer.Close()
	go func() {
		process.err = command.Wait()
		close(process.done)
	}()
	select {
	case <-process.done:
		message := process.Diagnostics()
		_ = process.Stop()
		if message == "" {
			if process.err != nil {
				message = process.err.Error()
			} else {
				message = "进程启动后立即退出"
			}
		}
		return nil, fmt.Errorf("本机 Hans 启动失败: %s", message)
	case <-time.After(150 * time.Millisecond):
		return process, nil
	case <-ctx.Done():
		_ = process.Stop()
		return nil, ctx.Err()
	}
}

// ProbeSOCKS performs a bounded authenticated-free IPv4 SOCKS5 CONNECT. It is
// used only to prove that the Hans tunnel is carrying traffic, not merely that
// a local listener exists.
func ProbeSOCKS(ctx context.Context, proxyAddress, targetAddress string) error {
	host, portText, err := net.SplitHostPort(targetAddress)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host).To4()
	port, parseErr := strconv.Atoi(portText)
	if ip == nil || parseErr != nil || port <= 0 || port > 65535 {
		return errors.New("Hans SOCKS target must be IPv4")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", proxyAddress)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline := time.Now().Add(2 * time.Second)
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write([]byte{5, 1, 0}); err != nil {
		return err
	}
	var greeting [2]byte
	if _, err := io.ReadFull(conn, greeting[:]); err != nil {
		return err
	}
	if greeting != [2]byte{5, 0} {
		return errors.New("Hans SOCKS authentication failed")
	}
	request := []byte{5, 1, 0, 1, ip[0], ip[1], ip[2], ip[3], 0, 0}
	binary.BigEndian.PutUint16(request[8:], uint16(port))
	if _, err := conn.Write(request); err != nil {
		return err
	}
	var response [10]byte
	if _, err := io.ReadFull(conn, response[:]); err != nil {
		return err
	}
	if response[0] != 5 || response[1] != 0 || response[3] != 1 {
		return fmt.Errorf("Hans SOCKS CONNECT failed with status %d", response[1])
	}
	return nil
}
