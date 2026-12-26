package webgui

import (
	"strings"
	"testing"
)

func TestPowerShellDirectoryUsesLiteralPathAndEscapesQuotes(t *testing.T) {
	command := powershellCDCommand("C:\\space dir\\it's [a] $x `test`")
	if command != "Set-Location -LiteralPath 'C:\\space dir\\it''s [a] $x `test`'\r" {
		t.Fatalf("unsafe PowerShell directory command: %q", command)
	}
	if !strings.HasSuffix(command, "\r") || strings.Contains(command, "printf") {
		t.Fatalf("wrong shell command: %q", command)
	}
}

func TestIsTerminalProtocolResponse(t *testing.T) {
	cases := []struct {
		name string
		data string
		want bool
	}{
		{name: "cpr", data: "\x1b[1;1R", want: true},
		{name: "cpr-private", data: "\x1b[?24;80R", want: true},
		{name: "da1", data: "\x1b[?1;2c", want: true},
		{name: "da2", data: "\x1b[>0;276;0c", want: true},
		{name: "dsr-ok", data: "\x1b[0n", want: true},
		{name: "focus-in-out", data: "\x1b[I\x1b[O", want: true},
		{name: "osc11-bel", data: "\x1b]11;rgb:0d0d/1111/1717\x07", want: true},
		{name: "osc10-st", data: "\x1b]10;rgb:d5d5/dada/e1e1\x1b\\", want: true},
		{name: "concatenated-cpr-da1", data: "\x1b[5;1R\x1b[?62;c", want: true},
		{name: "empty", data: "", want: false},
		{name: "plain-text", data: "ls", want: false},
		{name: "enter", data: "\r", want: false},
		{name: "arrow-up", data: "\x1b[A", want: false},
		{name: "cpr-plus-keystroke", data: "\x1b[1;1Ra", want: false},
		{name: "keystroke-plus-cpr", data: "a\x1b[1;1R", want: false},
		{name: "incomplete-osc", data: "\x1b]10;rgb:0000", want: false},
		{name: "bad-cpr-params", data: "\x1b[1R", want: false},
		{name: "bare-da-no-prefix", data: "\x1b[1c", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isTerminalProtocolResponse(tc.data); got != tc.want {
				t.Fatalf("isTerminalProtocolResponse(%q) = %v, want %v", tc.data, got, tc.want)
			}
		})
	}
}
