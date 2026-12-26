package webgui

import (
	"runtime"
	"strings"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
)

func terminalCDForEndpoint(target endpoint.Endpoint, directory string) string {
	if _, local := target.(*endpoint.Local); local && runtime.GOOS == "windows" {
		return powershellCDCommand(directory)
	}
	return terminalCDCommand(directory)
}

func sameTerminalDirectory(target endpoint.Endpoint, actual, expected string) bool {
	if _, local := target.(*endpoint.Local); local && runtime.GOOS == "windows" {
		return strings.EqualFold(actual, expected)
	}
	return actual == expected
}

// isTerminalProtocolResponse reports whether data consists solely of automatic
// terminal emulator query responses (such as ConPTY/xterm CPR, DA1/DA2, DSR,
// focus reports, or OSC color queries). Forwarding them to the PTY is required,
// but they are not user command-line input and must not wedge GUI navigation.
func isTerminalProtocolResponse(data string) bool {
	if data == "" {
		return false
	}
	for len(data) > 0 {
		if data[0] != 0x1b || len(data) < 3 {
			return false
		}
		switch data[1] {
		case '[':
			rest := data[2:]
			if strings.HasPrefix(rest, "I") || strings.HasPrefix(rest, "O") {
				data = rest[1:]
				continue
			}
			prefix := byte(0)
			idx := 0
			if idx < len(rest) && (rest[idx] == '?' || rest[idx] == '>') {
				prefix = rest[idx]
				idx++
			}
			digitsStart := idx
			for idx < len(rest) && ((rest[idx] >= '0' && rest[idx] <= '9') || rest[idx] == ';') {
				idx++
			}
			if idx >= len(rest) || idx == digitsStart {
				return false
			}
			final := rest[idx]
			params := rest[digitsStart:idx]
			switch final {
			case 'R':
				// Cursor Position Report: ESC [ row ; col R or ESC [ ? row ; col R
				if (prefix != 0 && prefix != '?') || !isDigitsSemiDigits(params) {
					return false
				}
			case 'c':
				// Primary/Secondary Device Attributes: ESC [ ? ... c or ESC [ > ... c
				if prefix != '?' && prefix != '>' {
					return false
				}
			case 'n':
				// DSR Operating Status: ESC [ 0 n or ESC [ ? ... n
				if prefix != 0 && prefix != '?' {
					return false
				}
			default:
				return false
			}
			data = rest[idx+1:]
		case ']':
			// OSC 10/11/12 color query replies: ESC ] 10;... BEL or ST
			rest := data[2:]
			if !strings.HasPrefix(rest, "10;") && !strings.HasPrefix(rest, "11;") && !strings.HasPrefix(rest, "12;") {
				return false
			}
			end := -1
			step := 0
			for i := 3; i < len(rest); i++ {
				if rest[i] == 0x07 {
					end = i
					step = 1
					break
				}
				if rest[i] == 0x1b && i+1 < len(rest) && rest[i+1] == '\\' {
					end = i
					step = 2
					break
				}
				if rest[i] < 0x20 || rest[i] == 0x7f {
					return false
				}
			}
			if end < 0 {
				return false
			}
			data = rest[end+step:]
		default:
			return false
		}
	}
	return true
}

func isDigitsSemiDigits(s string) bool {
	parts := strings.Split(s, ";")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	for _, part := range parts {
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return false
			}
		}
	}
	return true
}

func powershellCDCommand(directory string) string {
	// Single-quoted PowerShell literals do not expand $, backticks or subexpressions.
	// -LiteralPath also prevents wildcard characters in file names being interpreted.
	return "Set-Location -LiteralPath '" + strings.ReplaceAll(directory, "'", "''") + "'\r"
}
