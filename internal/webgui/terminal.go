package webgui

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/lovitus/dragfm-gui/internal/endpoint"
)

func (a *App) StartTerminal(paneID PaneID, directory string, rows, columns int, expectedConnection uint64) (string, error) {
	ctx, cancel, generation, err := a.activeContext(context.Background())
	if err != nil {
		return "", err
	}
	pane, err := a.paneForConnection(paneID, expectedConnection)
	if err != nil {
		cancel()
		return "", err
	}
	provider, ok := pane.endpoint.(endpoint.PTYProvider)
	if !ok {
		cancel()
		return "", errors.New("当前端点不支持 PTY")
	}
	if rows < 2 {
		rows = 24
	}
	if columns < 2 {
		columns = 80
	}
	if directory == "" {
		directory = pane.path
	}
	pty, err := provider.OpenPTY(ctx, directory, pane.shell, uint(rows), uint(columns))
	if err != nil {
		cancel()
		return "", err
	}
	session := &terminalSession{id: a.nextID("terminal"), pane: paneID, pty: pty, cancel: cancel, ctx: ctx, endpoint: pane.endpoint, connection: pane.connection}
	// Startup files can read from stdin. Only the first shell-owned prompt
	// marker authorizes a GUI navigation, never the mere existence of a PTY.
	session.busy.Store(true)
	a.mu.Lock()
	current := a.panes[paneID]
	if a.store == nil || a.locking || generation != a.generation || current == nil || current.stale || current.connection != pane.connection || current.endpoint != pane.endpoint {
		a.mu.Unlock()
		cancel()
		_ = pty.Close()
		return "", context.Canceled
	}
	var previousSessions []*terminalSession
	for id, previous := range a.terminals {
		if previous.pane == paneID {
			delete(a.terminals, id)
			previousSessions = append(previousSessions, previous)
		}
	}
	a.terminals[session.id] = session
	a.mu.Unlock()
	for _, previous := range previousSessions {
		previous.cancel()
		_ = previous.pty.Close()
	}
	// Do not emit the initial prompt before the frontend has received this ID
	// and installed its session-specific event listener.
	return session.id, nil
}

func (a *App) TerminalReady(sessionID string) error {
	session, err := a.terminal(sessionID)
	if err != nil {
		return err
	}
	session.startOnce.Do(func() { go a.pumpTerminal(session) })
	return nil
}

func (a *App) TerminalInput(sessionID, data string) error {
	session, err := a.terminal(sessionID)
	if err != nil {
		return err
	}
	session.writeMu.Lock()
	defer session.writeMu.Unlock()
	if data != "" && !isTerminalProtocolResponse(data) {
		session.busy.Store(true)
	}
	_, err = io.WriteString(session.pty.Input(), data)
	return err
}

func (a *App) TerminalResize(sessionID string, rows, columns int) error {
	session, err := a.terminal(sessionID)
	if err != nil {
		return err
	}
	if rows < 2 || columns < 2 {
		return nil
	}
	return session.pty.Resize(uint(rows), uint(columns))
}

type terminalNavigation struct {
	hooked bool
	result chan string
}

func (a *App) TerminalChangeDirectory(sessionID, directory string) error {
	if strings.ContainsRune(directory, 0) {
		return errors.New("目录路径不能包含 NUL")
	}
	session, err := a.terminal(sessionID)
	if err != nil {
		return err
	}
	abs, err := session.endpoint.Abs(session.ctx, directory)
	if err != nil {
		return err
	}
	session.writeMu.Lock()
	request, err := session.sendNavigation(abs)
	session.writeMu.Unlock()
	if err != nil {
		return err
	}

	// A successful write only delivered the request. Resolve this RPC on the
	// shell's own prompt so that a failed cd takes the same UI recovery path
	// as a refused request. Never hold the input lock while awaiting the shell.
	select {
	case actual := <-request.result:
		if !sameTerminalDirectory(session.endpoint, actual, abs) {
			return errors.New("终端未进入所选目录，文件栏将跟随 Shell 的实际目录")
		}
		return nil
	case <-session.ctx.Done():
		return session.ctx.Err()
	case <-time.After(30 * time.Second):
		session.navigation.CompareAndSwap(request, nil)
		return errors.New("等待 Shell 确认目录超时，收到新提示符后将重新同步")
	}
}

func (session *terminalSession) sendNavigation(abs string) (*terminalNavigation, error) {
	if session.navigation.Load() != nil || !session.busy.CompareAndSwap(false, true) {
		return nil, errors.New("终端正在编辑输入或执行命令；未向程序注入 cd，请先返回 Shell 提示符")
	}
	navigator, hooked := session.pty.(endpoint.PTYDirectoryNavigator)
	request := &terminalNavigation{hooked: hooked, result: make(chan string, 1)}
	// Publish before the atomic control-file rename. The shell may process
	// it during a redraw before the remote write has returned.
	session.navigation.Store(request)
	if hooked {
		if navErr := navigator.NavigateDirectory(session.ctx, abs); navErr == nil {
			if session.navigation.Load() != request {
				return request, nil
			}
		} else if errors.Is(navErr, endpoint.ErrPTYNavigationUnsupported) {
			request = &terminalNavigation{result: request.result}
			session.navigation.Store(request)
		} else {
			session.navigation.CompareAndSwap(request, nil)
			session.busy.Store(false)
			return nil, navErr
		}
	}
	input := "\n"
	if !request.hooked {
		input = terminalCDForEndpoint(session.endpoint, abs)
	}
	_, err := io.WriteString(session.pty.Input(), input)
	if err != nil {
		session.navigation.CompareAndSwap(request, nil)
		session.busy.Store(false)
	}
	return request, err
}

func terminalCDCommand(directory string) string {
	// Keep the navigation as an ordinary, readable command in the transcript.
	// Erasing after Enter clears a different physical line and cannot repair
	// wrapped prompts. Only the shell/line editor owns cursor positioning.
	if strings.IndexFunc(directory, func(char rune) bool { return char < 32 || char == 127 }) >= 0 {
		// Raw control bytes are line-editor keystrokes, even inside quotes.
		// Decode after parsing instead; '/.' keeps trailing newlines from being
		// stripped by command substitution without changing the directory.
		var encoded strings.Builder
		for _, char := range []byte(directory + "/.") {
			fmt.Fprintf(&encoded, "\\0%03o", char)
		}
		return "cd -- \"$(command printf '%b' " + shellQuote(encoded.String()) + ")\"\n"
	}
	return "cd -- " + endpoint.QuoteShellArgument(directory) + "\n"
}

func (a *App) CloseTerminal(sessionID string) {
	a.mu.Lock()
	session := a.terminals[sessionID]
	delete(a.terminals, sessionID)
	a.mu.Unlock()
	if session != nil {
		session.cancel()
		_ = session.pty.Close()
	}
}

func (a *App) terminal(sessionID string) (*terminalSession, error) {
	a.mu.RLock()
	session := a.terminals[sessionID]
	if session != nil {
		pane := a.panes[session.pane]
		if pane == nil || pane.stale || pane.connection != session.connection || pane.endpoint != session.endpoint {
			session = nil
		}
	}
	a.mu.RUnlock()
	if session == nil {
		return nil, errors.New("PTY 会话已经关闭")
	}
	return session, nil
}

func (a *App) pumpTerminal(session *terminalSession) {
	defer a.finishTerminal(session.id)
	filtered := endpoint.FilterCWDPrompts(session.pty.Output(), session.pty.CWDNonce(), func(directory string, consumed bool) {
		request := session.navigation.Load()
		if request != nil && request.hooked && !consumed {
			// A delayed redraw cannot acknowledge a control file it did not read.
			return
		}
		session.busy.Store(false)
		if request != nil && session.navigation.CompareAndSwap(request, nil) {
			request.result <- directory
		}
		a.mu.Lock()
		pane := a.panes[session.pane]
		if a.store == nil || a.locking || a.terminals[session.id] != session || pane == nil || pane.stale || pane.connection != session.connection || pane.endpoint != session.endpoint {
			a.mu.Unlock()
			return
		}
		if pane != nil {
			pane.path = directory
		}
		if session.pane == LeftPane {
			a.document.UI.LeftPath = directory
		} else {
			a.document.UI.RightPath = directory
		}
		a.mu.Unlock()
		a.requestSave()
		a.emit("terminal:cwd", terminalCWDModel{Session: session.id, Pane: session.pane, Path: directory, Sequence: session.cwdSequence.Add(1)})
	})
	defer filtered.Close()
	chunks := make(chan []byte, 16)
	go func() {
		defer close(chunks)
		buffer := make([]byte, 32*1024)
		for {
			count, err := filtered.Read(buffer)
			if count > 0 {
				select {
				case chunks <- append([]byte(nil), buffer[:count]...):
				case <-session.ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()
	var pending []byte
	flush := func() {
		if len(pending) == 0 {
			return
		}
		a.emit("terminal:data", terminalDataModel{Session: session.id, Pane: session.pane, Data: base64.StdEncoding.EncodeToString(pending)})
		pending = pending[:0]
	}
	for {
		select {
		case <-session.ctx.Done():
			return
		case chunk, ok := <-chunks:
			if !ok {
				flush()
				session.cancel()
				_ = session.pty.Close()
				_ = session.pty.Wait()
				return
			}
			pending = append(pending, chunk...)
			if len(pending) >= 64*1024 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (a *App) finishTerminal(sessionID string) {
	a.mu.Lock()
	session := a.terminals[sessionID]
	delete(a.terminals, sessionID)
	a.mu.Unlock()
	if session != nil {
		session.cancel()
		_ = session.pty.Close()
	}
}

func shellQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }
