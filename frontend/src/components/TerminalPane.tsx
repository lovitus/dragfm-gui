import { useEffect, useRef, useState } from 'react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { api, onEvent } from '../api'
import type { PaneID } from '../types'

function decodeBase64(value: string): Uint8Array {
  const binary = atob(value)
  const bytes = new Uint8Array(binary.length)
  for (let index = 0; index < binary.length; index++) bytes[index] = binary.charCodeAt(index)
  return bytes
}

export default function TerminalPane({ pane, path, active, onCWD, onSyncFailure, connectionID = 0, navigationID = 0 }: { pane: PaneID; path: string; active: boolean; onCWD: (path: string, navigationID?: number) => boolean | void; onSyncFailure?: (navigationID: number) => boolean | void; connectionID?: number; navigationID?: number }) {
  const host = useRef<HTMLDivElement>(null)
  const sessionRef = useRef('')
  const shellReady = useRef(false)
  const [error, setError] = useState('')
  const changeDirectoryRef = useRef<(directory: string) => void>(() => {})
  const initialPath = useRef(path)
  const initialNavigation = useRef(navigationID)
  const navigationRef = useRef(navigationID)
  navigationRef.current = navigationID
  const displayedPath = useRef(path)
  displayedPath.current = path
  const onCWDRef = useRef(onCWD)
  onCWDRef.current = onCWD
  const onSyncFailureRef = useRef(onSyncFailure)
  onSyncFailureRef.current = onSyncFailure
  const activeRef = useRef(active)
  activeRef.current = active

  useEffect(() => {
    if (!host.current) return
    let disposed = false
    let session = ''
    let shellPath: string | undefined
    let cwdSequence = 0
    let promptRevision = 0
    let requestID = 0
    let pendingNavigation: { id: number; path: string } | undefined
    let reconcilePrompt = false
    let recoveryNavigation = 0
    const terminal = new Terminal({
      allowProposedApi: false,
      convertEol: false,
      cursorBlink: true,
      cursorStyle: 'bar',
      fontFamily: '"SFMono-Regular", "Cascadia Mono", "Liberation Mono", monospace',
      fontSize: 12.5,
      fontWeight: '400',
      lineHeight: 1.16,
      letterSpacing: 0,
      minimumContrastRatio: 4.5,
      scrollback: 10_000,
      theme: {
        background: '#0d1117', foreground: '#d5dae1', cursor: '#80aaff', cursorAccent: '#0d1117',
        selectionBackground: '#264f78', black: '#1b1f24', red: '#ff7b72', green: '#7ee787', yellow: '#d29922',
        blue: '#79c0ff', magenta: '#d2a8ff', cyan: '#56d4dd', white: '#e6edf3', brightBlack: '#6e7681',
        brightRed: '#ffa198', brightGreen: '#aff5b4', brightYellow: '#e3b341', brightBlue: '#a5d6ff',
        brightMagenta: '#d2a8ff', brightCyan: '#a5f3fc', brightWhite: '#f0f6fc',
      },
    })
    // UI errors are not PTY output. Writing them into xterm changes the
    // cursor behind readline/ZLE's back, leaving fragments on the next edit.
    const reportError = (reason: unknown) => { if (!disposed) setError(String(reason)) }
    const changeDirectory = (directory: string) => {
      const navigation = navigationRef.current
      setError('')
      if (directory === shellPath && pendingNavigation === undefined) {
        // A prompt rejected during navigation/switching may already have
        // reached this location. Acknowledge it without injecting another cd.
        reconcilePrompt = false
        if (onCWDRef.current(directory, navigation) !== false) initialPath.current = directory
        return
      }
      const id = ++requestID
      const beforePrompt = promptRevision
      pendingNavigation = { id, path: directory }
      reconcilePrompt = false
      void api.terminalChangeDirectory(session, directory).catch((reason) => {
        // A previous request must not clear a newer navigation's gate, even
        // when its rejected RPC arrives after the newer cd acknowledgement.
        if (disposed || pendingNavigation?.id !== id || displayedPath.current !== directory) return
        pendingNavigation = undefined
        // A newer List owns the gate as soon as it starts, even though its
        // path has not rendered yet. Only this request's owner may release it.
        if (onSyncFailureRef.current?.(navigation) === false) return
        reconcilePrompt = true
        recoveryNavigation = navigation
        reportError(reason)
        // Wails may deliver the resumed prompt before the rejected RPC.
        // Reconcile that already-observed prompt instead of needing another
        // command just to refresh the file pane.
        if (promptRevision > beforePrompt && shellPath !== undefined) {
          reconcilePrompt = false
          if (onCWDRef.current(shellPath, navigation) !== false) initialPath.current = shellPath
        }
      })
    }
    changeDirectoryRef.current = changeDirectory
    const fit = new FitAddon()
    terminal.loadAddon(fit)
    terminal.open(host.current)
    const resize = new ResizeObserver(() => {
      requestAnimationFrame(() => {
        if (disposed || !host.current || host.current.clientWidth < 40 || host.current.clientHeight < 30) return
        fit.fit()
        if (session) void api.terminalResize(session, terminal.rows, terminal.cols).catch(reportError)
      })
    })
    resize.observe(host.current)
    const removeData = onEvent('terminal:data', (event) => {
      if (event.session === session) terminal.write(decodeBase64(event.data))
    })
    const removeCWD = onEvent('terminal:cwd', (event) => {
      if (event.session === session && event.pane === pane) {
        if (event.sequence !== undefined) {
          if (event.sequence <= cwdSequence) return
          cwdSequence = event.sequence
        }
        promptRevision++
        const firstPrompt = shellPath === undefined
        const unchanged = shellPath === event.path
        shellPath = event.path
        shellReady.current = true
        if (firstPrompt && initialPath.current !== path) {
          // Navigation during slow login waits for the actual first prompt;
          // it must never become input to a program started by a profile.
          changeDirectory(initialPath.current)
          return
        }
        if (pendingNavigation?.path === event.path) pendingNavigation = undefined
        // A delayed duplicate prompt from the previous directory is not a
        // shell navigation. It must not undo a newer file-pane navigation
        // while the PTY is acknowledging the requested cd.
        // After a refusal, the first fresh prompt is authoritative even when
        // the shell stayed in its old directory. No cd is queued into an editor
        // or running program; its next prompt restores the file-pane location.
        if (unchanged && event.path !== displayedPath.current && !reconcilePrompt && pendingNavigation !== undefined) return
        const navigation = reconcilePrompt ? recoveryNavigation : undefined
        reconcilePrompt = false
        // Avoid echoing a genuine shell-originated cd back into the PTY.
        // Rejected prompts still describe the shell, but do not acknowledge
        // the file pane's location or suppress a later accepted prompt.
        const accepted = navigation === undefined ? onCWDRef.current(event.path) : onCWDRef.current(event.path, navigation)
        if (accepted !== false) initialPath.current = event.path
      }
    })
    const input = terminal.onData((data) => {
      if (session) {
        setError('')
        void api.terminalInput(session, data).catch(reportError)
      }
    })
    const startFrame = requestAnimationFrame(() => {
      if (disposed) return
      fit.fit()
      api.startTerminal(pane, path, terminal.rows, terminal.cols, connectionID).then(async (id) => {
        if (disposed) await api.closeTerminal(id)
        else {
          session = id
          sessionRef.current = id
          await api.terminalReady(id)
          if (disposed) return
          if (activeRef.current) terminal.focus()
        }
      }).catch(reportError)
    })
    return () => {
      disposed = true
      cancelAnimationFrame(startFrame)
      if (session) void api.closeTerminal(session).catch(() => {})
      sessionRef.current = ''
      shellReady.current = false
      changeDirectoryRef.current = () => {}
      input.dispose()
      removeData()
      removeCWD()
      resize.disconnect()
      terminal.dispose()
    }
    // A pane keeps one PTY while navigation is synchronized through cd/cwd;
    // endpoint changes remount the component via its key in FilePane.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pane, connectionID])

  useEffect(() => {
    if (path === initialPath.current && navigationID === initialNavigation.current) return
    initialPath.current = path
    initialNavigation.current = navigationID
    if (sessionRef.current && shellReady.current) changeDirectoryRef.current(path)
  }, [path, navigationID])

  return <div className="terminal-view">
    <div className="terminal-host" ref={host} data-testid={`terminal-${pane}`} />
    {error && <div className="terminal-error" role="status">{error}</div>}
  </div>
}
