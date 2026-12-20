package assets

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
)

//go:embed payload/*.gz
var payloads embed.FS

func Available() bool {
	entries, err := payloads.ReadDir("payload")
	return err == nil && len(entries) >= 8
}

func LinuxAgent(architecture string) ([]byte, string, error) {
	return linuxPayload("dragfm-agent", architecture)
}

func LinuxHans(architecture string) ([]byte, string, error) {
	return linuxPayload("hans", architecture)
}

// DarwinHans returns the official Hans release binary for the controller's
// macOS architecture. Hans is also used by the controller itself when a
// local↔remote transfer needs a userspace client. Keeping this separate from
// LinuxHans makes the supported execution platform explicit.
func DarwinHans(architecture string) ([]byte, string, error) {
	name := map[string]string{
		"amd64":   "amd64",
		"x86_64":  "amd64",
		"arm64":   "arm64",
		"aarch64": "arm64",
	}[architecture]
	if name == "" {
		return nil, "", fmt.Errorf("unsupported macOS Hans architecture %q", architecture)
	}
	return payload("hans-macos-" + name + ".gz")
}

// Hans selects the official embedded release for the current controller OS.
// Windows has no supported native Hans executable in this build and will
// continue to use the existing direct, proxy, jump, or controller relay
// strategies.
func Hans(goos, architecture string) ([]byte, string, error) {
	switch goos {
	case "linux":
		return LinuxHans(architecture)
	case "darwin":
		return DarwinHans(architecture)
	default:
		return nil, "", fmt.Errorf("Hans is unavailable on controller OS %q", goos)
	}
}

func linuxPayload(program, architecture string) ([]byte, string, error) {
	name := map[string]string{
		"x86_64": "amd64", "amd64": "amd64",
		"aarch64": "arm64", "arm64": "arm64",
		"i386": "386", "i686": "386", "386": "386",
		"armv7l": "arm", "armv7": "arm", "arm": "arm",
	}[architecture]
	if name == "" {
		return nil, "", fmt.Errorf("unsupported Linux helper architecture %q", architecture)
	}
	return payload(program + "-linux-" + name + ".gz")
}

func payload(filename string) ([]byte, string, error) {
	compressed, err := payloads.ReadFile("payload/" + filename)
	if err != nil {
		return nil, "", err
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, "", err
	}
	payload, err := io.ReadAll(reader)
	if closeErr := reader.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, "", err
	}
	hash := sha256.Sum256(payload)
	return payload, hex.EncodeToString(hash[:]), nil
}
