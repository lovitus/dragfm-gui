//go:build integration && linux

package webgui

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/flyssh/flyssh/pkg/connector"
	"github.com/lovitus/dragfm-gui/internal/endpoint"
	"github.com/lovitus/dragfm-gui/internal/transfer"
)

type relayWorkerSpec struct {
	Mode              string `json:"mode"`
	SourceHost        string `json:"source_host"`
	SourcePort        int    `json:"source_port"`
	SourceUser        string `json:"source_user"`
	SourceKeyPath     string `json:"source_key_path"`
	SourceFingerprint string `json:"source_fingerprint"`
	SourcePath        string `json:"source_path"`
	TargetHost        string `json:"target_host"`
	TargetPort        int    `json:"target_port"`
	TargetUser        string `json:"target_user"`
	TargetKeyPath     string `json:"target_key_path"`
	TargetFingerprint string `json:"target_fingerprint"`
	TargetPath        string `json:"target_path"`
}

// TestHostedControllerMemoryRelayWorkerHelper is the isolated child entrypoint
// traced by strace -f in TestHostedControllerMemoryRelayOSZeroStaging.
func TestHostedControllerMemoryRelayWorkerHelper(t *testing.T) {
	if os.Getenv("DRAGFM_RELAY_STRACE_WORKER") != "1" {
		return
	}
	var spec relayWorkerSpec
	if err := json.NewDecoder(os.Stdin).Decode(&spec); err != nil {
		t.Fatalf("decode worker spec: %v", err)
	}
	switch spec.Mode {
	case "calibrate-ephemeral":
		// Negative control: create, write, mmap MAP_SHARED PROT_WRITE, and immediately unlink.
		f, err := os.CreateTemp("", "dragfm-strace-calibration-*")
		if err != nil {
			t.Fatal(err)
		}
		name := f.Name()
		if err := f.Truncate(4096); err != nil {
			_ = f.Close()
			_ = os.Remove(name)
			t.Fatal(err)
		}
		mapped, err := syscall.Mmap(int(f.Fd()), 0, 4096, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
		if err != nil {
			_ = f.Close()
			_ = os.Remove(name)
			t.Fatal(err)
		}
		mapped[0] = 0x42
		_ = syscall.Munmap(mapped)
		_ = f.Close()
		_ = os.Remove(name)
		return
	case "relay":
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		srcKey, err := os.ReadFile(spec.SourceKeyPath)
		if err != nil {
			t.Fatal(err)
		}
		dstKey, err := os.ReadFile(spec.TargetKeyPath)
		if err != nil {
			t.Fatal(err)
		}
		srcRoute := connector.Route{
			Hops:    []connector.Hop{{Host: spec.SourceHost, Port: spec.SourcePort, User: spec.SourceUser, Credentials: connector.Credentials{PrivateKeys: []connector.PrivateKey{{PEM: srcKey}}}, HostKey: connector.HostKeyPolicy{PinnedSHA256: spec.SourceFingerprint}}},
			Timeout: 15 * time.Second,
		}
		dstRoute := connector.Route{
			Hops:    []connector.Hop{{Host: spec.TargetHost, Port: spec.TargetPort, User: spec.TargetUser, Credentials: connector.Credentials{PrivateKeys: []connector.PrivateKey{{PEM: dstKey}}}, HostKey: connector.HostKeyPolicy{PinnedSHA256: spec.TargetFingerprint}}},
			Timeout: 15 * time.Second,
		}
		source, err := endpoint.DialSSH(ctx, "relay-src", spec.SourceFingerprint, srcRoute)
		if err != nil {
			t.Fatal(err)
		}
		defer source.Close()
		target, err := endpoint.DialSSH(ctx, "relay-dst", spec.TargetFingerprint, dstRoute)
		if err != nil {
			t.Fatal(err)
		}
		defer target.Close()
		var sawControllerStream bool
		var unexpectedMethod string
		var maxBytes int64
		if _, err := transfer.Run(ctx, transfer.Operation{
			Source:      source,
			Destination: target,
			SourcePath:  spec.SourcePath,
			TargetPath:  spec.TargetPath,
			Progress: func(p transfer.Progress) {
				if p.Method != "" {
					if p.Method == "controller-stream" {
						sawControllerStream = true
					} else if unexpectedMethod == "" {
						unexpectedMethod = p.Method
					}
				}
				if p.BytesDone > maxBytes {
					maxBytes = p.BytesDone
				}
			},
		}); err != nil {
			t.Fatal(err)
		}
		if unexpectedMethod != "" {
			t.Fatalf("unexpected non-controller-stream transfer method: %q", unexpectedMethod)
		}
		if !sawControllerStream {
			t.Fatal("transfer.Run did not report Method == controller-stream")
		}
		if maxBytes < 4*1024*1024 {
			t.Fatalf("expected controller-stream progress >= 4 MiB, got %d bytes", maxBytes)
		}
	default:
		t.Fatalf("unknown worker mode: %q", spec.Mode)
	}
}

// TestHostedControllerMemoryRelayOSZeroStaging verifies Requirement M at the OS
// syscall level using strace -f strictly on the isolated controller relay child
// process (excluding parent fixture setup and remote container sshd writes),
// with a built-in negative control calibrating detection of ephemeral unlinked
// disk writes and writable MAP_SHARED file mappings.
func TestHostedControllerMemoryRelayOSZeroStaging(t *testing.T) {
	if os.Getenv("DRAGFM_E2E_SOURCE_SSH") == "" {
		t.Skip("disposable SSH fixtures are not configured")
	}
	straceBin, err := exec.LookPath("strace")
	if err != nil {
		t.Fatalf("strace is required in hosted ssh-core for OS-level controller zero-staging proof: %v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	source, target, _ := fixtureEndpoints(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// 1. Calibrate the strace observer with a negative control that creates,
	// writes, MAP_SHARED-mmaps, and unlinks an ephemeral temp file.
	calTrace := filepath.Join(t.TempDir(), "calibrate.strace")
	calOut, err := runStracedRelayWorker(ctx, straceBin, exe, calTrace, relayWorkerSpec{Mode: "calibrate-ephemeral"})
	if err != nil {
		t.Fatalf("calibration worker failed: %v\n%s", err, calOut)
	}
	calSummary, calViolations, err := analyzeRelayStrace(calTrace)
	if err != nil {
		t.Fatalf("analyze calibration trace: %v", err)
	}
	if calSummary.TotalLines == 0 {
		t.Fatal("strace observer calibration recorded zero syscalls")
	}
	var sawWriteOpen, sawUnlink, sawWritableMmap bool
	for _, v := range calViolations {
		if strings.HasPrefix(v, "writable-open:") {
			sawWriteOpen = true
		}
		if strings.HasPrefix(v, "fs-mutation:") {
			sawUnlink = true
		}
		if strings.HasPrefix(v, "writable-file-mmap:") {
			sawWritableMmap = true
		}
	}
	if !sawWriteOpen || !sawUnlink || !sawWritableMmap {
		t.Fatalf("strace observer calibration failed (open=%t unlink=%t mmap=%t); violations=%v", sawWriteOpen, sawUnlink, sawWritableMmap, calViolations)
	}

	// 2. Seed a 4 MiB random payload on source in the parent process (excluded from child strace).
	sourceRoot, targetRoot := remoteTempDir(t, ctx, source), remoteTempDir(t, ctx, target)
	defer source.Remove(context.Background(), sourceRoot, true)
	defer target.Remove(context.Background(), targetRoot, true)

	payload := make([]byte, 4*1024*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	expectedSHA := hex.EncodeToString(sum[:])

	srcPath := source.Join(sourceRoot, "relay-4m.bin")
	dstPath := target.Join(targetRoot, "relay-4m.bin")
	writer, err := source.CreateAtomic(ctx, srcPath, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(payload); err != nil {
		_ = writer.Abort()
		t.Fatal(err)
	}
	if err := writer.Commit(); err != nil {
		t.Fatal(err)
	}

	// Resolve SSH target details in the parent process so the traced child does not fork ssh -G.
	srcRoute, _ := openSSHRoute(t, os.Getenv("DRAGFM_E2E_SOURCE_SSH"))
	dstRoute, _ := openSSHRoute(t, os.Getenv("DRAGFM_E2E_TARGET_SSH"))
	keyFile := filepath.Join(filepath.Dir(os.Getenv("DRAGFM_E2E_SSH_CONFIG")), "id_ed25519")
	if _, err := os.Stat(keyFile); err != nil {
		t.Fatalf("fixture key path unavailable: %v", err)
	}

	relayTrace := filepath.Join(t.TempDir(), "relay.strace")
	relayOut, err := runStracedRelayWorker(ctx, straceBin, exe, relayTrace, relayWorkerSpec{
		Mode:              "relay",
		SourceHost:        srcRoute.Hops[0].Host,
		SourcePort:        srcRoute.Hops[0].Port,
		SourceUser:        srcRoute.Hops[0].User,
		SourceKeyPath:     keyFile,
		SourceFingerprint: srcRoute.Hops[0].HostKey.PinnedSHA256,
		SourcePath:        srcPath,
		TargetHost:        dstRoute.Hops[0].Host,
		TargetPort:        dstRoute.Hops[0].Port,
		TargetUser:        dstRoute.Hops[0].User,
		TargetKeyPath:     keyFile,
		TargetFingerprint: dstRoute.Hops[0].HostKey.PinnedSHA256,
		TargetPath:        dstPath,
	})
	if err != nil {
		t.Fatalf("straced controller memory relay failed: %v\n%s", err, relayOut)
	}

	// 3. Verify 4 MiB destination SHA-256 on target.
	var remoteSum bytes.Buffer
	if err := target.Exec(ctx, "sha256sum "+shellQuote(dstPath)+" | awk '{print $1}'", endpoint.ExecOptions{Stdout: &remoteSum}); err != nil {
		t.Fatalf("remote target sha256sum failed: %v", err)
	}
	gotSHA := strings.TrimSpace(remoteSum.String())
	if gotSHA != expectedSHA {
		t.Fatalf("target SHA-256 mismatch: got %s, want %s", gotSHA, expectedSHA)
	}

	// 4. Assert zero writable opens, zero ephemeral file mutations, zero memfd_create, zero writable MAP_SHARED mmaps.
	relaySummary, violations, err := analyzeRelayStrace(relayTrace)
	if err != nil {
		t.Fatalf("analyze relay trace: %v", err)
	}
	if relaySummary.ParsedSyscalls < 20 {
		t.Fatalf("strace recorded too few parsed syscalls (%d, totalLines=%d) for controller relay worker", relaySummary.ParsedSyscalls, relaySummary.TotalLines)
	}
	if len(violations) > 0 {
		t.Fatalf("OS_DISK_STAGING_DETECTED: controller memory relay performed %d forbidden disk/mmap syscall(s): %v", len(violations), violations)
	}
	t.Logf("OS zero-staging verified: method=controller-stream payload=4MiB sha256=%s parsed_syscalls=%d total_lines=%d threads=%d calibration_violations=%d relay_violations=0",
		expectedSHA, relaySummary.ParsedSyscalls, relaySummary.TotalLines, len(relaySummary.PIDs), len(calViolations))
}

func runStracedRelayWorker(ctx context.Context, straceBin, exe, traceFile string, spec relayWorkerSpec) (string, error) {
	input, err := json.Marshal(spec)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, straceBin,
		"-f", "-qq",
		"-e", "trace=open,openat,openat2,creat,memfd_create,mmap,mmap2,link,linkat,rename,renameat,renameat2,unlink,unlinkat",
		"-o", traceFile,
		"--", exe, "-test.v", "-test.run", "^TestHostedControllerMemoryRelayWorkerHelper$",
	)
	cmd.Env = append(os.Environ(), "DRAGFM_RELAY_STRACE_WORKER=1")
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

type straceSummary struct {
	TotalLines     int
	ParsedSyscalls int
	PIDs           map[string]struct{}
}

var stracePIDPrefixRe = regexp.MustCompile(`^(?:\[pid\s+(\d+)\]\s+|(\d+)\s+)?(.*)$`)
var straceCallRe = regexp.MustCompile(`^([a-zA-Z0-9_]+)\((.*)$`)
var straceResumedRe = regexp.MustCompile(`^<\.\.\.\s+([a-zA-Z0-9_]+)\s+resumed>(.*)$`)

func analyzeRelayStrace(path string) (straceSummary, []string, error) {
	file, err := os.Open(path)
	if err != nil {
		return straceSummary{}, nil, err
	}
	defer file.Close()

	summary := straceSummary{PIDs: make(map[string]struct{})}
	var violations []string
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		pm := stracePIDPrefixRe.FindStringSubmatch(line)
		pid, body := pm[1], pm[3]
		if pid == "" {
			pid = pm[2]
		}
		if strings.HasPrefix(body, "---") || strings.HasPrefix(body, "+++") {
			continue
		}
		summary.TotalLines++
		var syscallName, rest string
		isResumed := false
		if match := straceCallRe.FindStringSubmatch(body); match != nil {
			syscallName, rest = match[1], match[2]
			summary.ParsedSyscalls++
		} else if match := straceResumedRe.FindStringSubmatch(body); match != nil {
			syscallName, rest = match[1], match[2]
			isResumed = true
		} else {
			violations = append(violations, "unrecognized-trace-line:"+line)
			continue
		}
		if pid != "" {
			summary.PIDs[pid] = struct{}{}
		}
		switch syscallName {
		case "open", "openat", "openat2":
			if strings.Contains(rest, `"/dev/null"`) {
				continue
			}
			if strings.Contains(rest, "O_WRONLY") || strings.Contains(rest, "O_RDWR") || strings.Contains(rest, "O_CREAT") || strings.Contains(rest, "O_TRUNC") || strings.Contains(rest, "O_TMPFILE") {
				violations = append(violations, "writable-open:"+line)
			}
		case "creat", "memfd_create", "link", "linkat", "rename", "renameat", "renameat2", "unlink", "unlinkat":
			if !isResumed {
				violations = append(violations, "fs-mutation:"+line)
			}
		case "mmap", "mmap2":
			if strings.Contains(rest, "PROT_WRITE") && strings.Contains(rest, "MAP_SHARED") && !strings.Contains(rest, "MAP_ANONYMOUS") && !strings.Contains(rest, "MAP_ANON") {
				violations = append(violations, "writable-file-mmap:"+line)
			}
		}
	}
	return summary, violations, scanner.Err()
}
