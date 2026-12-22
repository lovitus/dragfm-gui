import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react'
import { api, onEvent } from '../api'
import { CWDGate } from '../cwdGate'
import { isFinished, mergeJobUpdates } from '../jobState'
import type { Bootstrap, DirectoryListing, DropPreview, FileEntry, HistoryEntry, JobUpdate, PaneID } from '../types'
import type { PaneModel } from './FilePane'
import FilePane, { isEditingTarget, parentPath, paneReady } from './FilePane'
import TaskPane from './TaskPane'
import ConfigEditor from './ConfigEditor'
import Icon from './Icon'
import Modal from './Modal'
import './Workspace.css'

function emptyListing(pane: PaneID, endpoint: string, path: string): DirectoryListing {
  return { pane, endpoint, path, entries: [] }
}

type DragState = { pane: PaneID; entry: FileEntry; x: number; y: number }
type DeleteDialog = { pane: PaneID; entry: FileEntry; connectionID: number; version?: string; error?: string; submitting?: boolean }

export function resolveDropTarget(under: HTMLElement | null, sourcePane: PaneID, panePaths: Record<PaneID, string>): { pane: PaneID; directory: string } | null {
  // Only the scrollable file viewport is a drop surface.  The pane itself
  // also contains a toolbar, status bar, terminal and resize handle; using a
  // broad pane selector here would silently turn those controls into a drop
  // target for the currently open directory.
  const paneElement = under?.closest<HTMLElement>('.file-viewport[data-drop-root][data-pane]')
  const destinationPane = paneElement?.dataset.pane as PaneID | undefined
  if (!destinationPane || destinationPane === sourcePane) return null
  const row = under?.closest<HTMLElement>('.file-row')
  if (row && !row.dataset.dropDirectory) return null
  return { pane: destinationPane, directory: row?.dataset.dropDirectory || panePaths[destinationPane] }
}

function fileListFocused(target: EventTarget | null): boolean {
  // Keyboard file actions are scoped to the actual file viewport.  A blank
  // viewport click focuses that element (see FilePane); body, task controls,
  // terminal and path inputs must never inherit file-manager shortcuts.
  const focus = target instanceof Element && target !== document.body ? target : document.activeElement
  return focus instanceof Element && !isEditingTarget(focus) && !!focus.closest('.file-viewport')
}

export function shouldNavigateOnBackspace(event: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'altKey' | 'metaKey' | 'target'>, modalOpen: boolean): boolean {
  return !modalOpen && event.key === 'Backspace' && !event.ctrlKey && !event.altKey && !event.metaKey && fileListFocused(event.target)
}

export function fileShortcut(event: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'altKey' | 'metaKey' | 'target' | 'repeat'>, modalOpen: boolean): 'delete' | 'hash' | null {
  if (modalOpen || event.repeat || event.ctrlKey || event.altKey || event.metaKey || !fileListFocused(event.target)) return null
  if (event.key.toLowerCase() === 'd') return 'delete'
  if (event.key.toLowerCase() === 'h') return 'hash'
  return null
}

export default function Workspace({ initial, onLock, challengeOpen = false }: { initial: Bootstrap; onLock: () => void; challengeOpen?: boolean }) {
  const [bootstrap, setBootstrap] = useState(initial)
  const [activePane, setActivePane] = useState<PaneID>('left')
  const [models, setModels] = useState<Record<PaneID, PaneModel>>({
    left: { listing: emptyListing('left', initial.leftEndpoint, initial.leftPath), loading: true, error: '' },
    right: { listing: emptyListing('right', initial.rightEndpoint, initial.rightPath), loading: true, error: '' },
  })
  const modelsRef = useRef(models)
  modelsRef.current = models
  const revisions = useRef<Record<PaneID, number>>({ left: 0, right: 0 })
  const cwdGates = useRef({ left: new CWDGate(), right: new CWDGate() })
  const listingInFlight = useRef<Record<PaneID, boolean>>({ left: false, right: false })
  const refreshAgain = useRef({ left: false, right: false })
  const switching = useRef<Record<PaneID, boolean>>({ left: false, right: false })
  const latestShellCWD = useRef<Partial<Record<PaneID, { connectionID: number; path: string }>>>({})
  const [jobs, setJobs] = useState<JobUpdate[]>([])
  const [activity, setActivity] = useState<JobUpdate[]>([])
  const [drag, setDrag] = useState<DragState | null>(null)
  const [dropTarget, setDropTarget] = useState<{ pane: PaneID; directory: string } | null>(null)
  const [dropPreview, setDropPreview] = useState<DropPreview | null>(null)
  const [deleteEntry, setDeleteEntry] = useState<DeleteDialog | null>(null)
  const openDelete = useCallback((pane: PaneID) => {
    const model = modelsRef.current[pane]
    if (!paneReady(model) || !model.selected) return
    const request = { pane, entry: model.selected, connectionID: model.listing.connectionID! }
    setDeleteEntry(request)
    // A late preview cannot arm a different dialog, even for the same path.
    void api.prepareDelete(pane, request.entry, request.connectionID).then(
      version => setDeleteEntry(current => current === request ? { ...request, version } : current),
      reason => setDeleteEntry(current => current === request ? { ...request, error: String(reason) } : current),
    )
  }, [])
  const confirmDelete = async () => {
    if (!deleteEntry?.version || deleteEntry.submitting) return
    const pending = { ...deleteEntry, submitting: true }
    setDeleteEntry(pending)
    try {
      await api.queueDelete(pending.pane, pending.entry.path, pending.entry.directory, pending.connectionID, deleteEntry.version)
      setDeleteEntry(current => current === pending ? null : current)
    } catch (reason) {
      setDeleteEntry(current => current === pending ? { ...pending, submitting: false, version: undefined, error: String(reason) } : current)
    }
  }
  const [settings, setSettings] = useState(false)
  const [operationError, setOperationError] = useState('')
  const dragCleanup = useRef<(() => void) | null>(null)
  const dragGeneration = useRef(0)
  const cancelDrag = useCallback(() => {
    // Also revoke a released gesture whose preview is still in flight.
    ++dragGeneration.current
    dragCleanup.current?.()
  }, [])
  useEffect(() => {
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      const dragging = dragCleanup.current !== null
      cancelDrag()
      if (dragging) { event.preventDefault(); event.stopPropagation() }
    }
    const hidden = () => { if (document.visibilityState === 'hidden') cancelDrag() }
    window.addEventListener('keydown', escape, true)
    window.addEventListener('blur', cancelDrag)
    document.addEventListener('visibilitychange', hidden)
    return () => {
      window.removeEventListener('keydown', escape, true)
      window.removeEventListener('blur', cancelDrag)
      document.removeEventListener('visibilitychange', hidden)
      cancelDrag()
    }
  }, [cancelDrag])
  const runAction = useCallback(async (operation: () => Promise<unknown>): Promise<boolean> => {
    setOperationError('')
    try { await operation(); return true }
    catch (reason) { setOperationError(String(reason)); return false }
  }, [])

  const load = useCallback(async (pane: PaneID, path?: string, endpoint?: string, preserveSelection = false, fromTerminal = false, force = false) => {
    if (switching.current[pane]) return
    // A completion refresh must not replace a newer user navigation with
    // the old, still-rendered directory while its request is in flight. A
    // manual refresh is explicit user intent, so it supersedes an automatic
    // refresh and gets its own revision instead of silently doing nothing.
    const automatic = path === undefined && endpoint === undefined && !force
    if (automatic && listingInFlight.current[pane]) {
      if (modelsRef.current[pane].refreshingLocation) refreshAgain.current[pane] = true
      return
    }
    refreshAgain.current[pane] = false
    const userNavigation = !fromTerminal && (path !== undefined || endpoint !== undefined)
    const navigationID = userNavigation ? cwdGates.current[pane].begin() : cwdGates.current[pane].current
    if (userNavigation) {
      setDropPreview(null)
      setDeleteEntry(null)
      cancelDrag()
    }
    listingInFlight.current[pane] = true
    const current = modelsRef.current[pane]
    let revision = ++revisions.current[pane]
    const requestedPath = path || current.listing.path
    const requestedEndpoint = endpoint || current.listing.endpoint
    // A completion or unchanged prompt only refreshes the directory contents.
    // Keep the displayed command binding, never a file selection, usable.
    const refreshingLocation = automatic && paneReady(current)
    const loadingState = { requestedPath, loading: true, refreshingLocation, error: '' }
    modelsRef.current = { ...modelsRef.current, [pane]: { ...current, ...loadingState, selected: preserveSelection ? current.selected : undefined } }
    setModels((old) => ({ ...old, [pane]: { ...old[pane], ...loadingState, selected: preserveSelection ? old[pane].selected : undefined } }))
    try {
      for (;;) {
        const listing = await api.list(pane, requestedEndpoint, requestedPath, revision)
        if (revision !== revisions.current[pane]) return
        if (userNavigation) cwdGates.current[pane].resolve(listing.path, current.listing.path)
        // Publish each snapshot even if a second completion arrived during
        // this read. Only a stable, unchanged location may need a follow-up.
        const again = refreshingLocation && refreshAgain.current[pane] &&
          listing.connectionID === current.listing.connectionID && listing.path === requestedPath
        const publish = (previous: PaneModel): PaneModel => {
          const sameDirectory = previous.listing.path === listing.path && previous.listing.connectionID === listing.connectionID
          const selected = preserveSelection && sameDirectory ? listing.entries.find((entry) => entry.path === previous.selected?.path) : undefined
          return { listing, selected, navigationID, loading: again, refreshingLocation: again, error: '' }
        }
        // Prompt events can arrive before React commits the new location.
        modelsRef.current = { ...modelsRef.current, [pane]: publish(modelsRef.current[pane]) }
        setModels((old) => ({ ...old, [pane]: publish(old[pane]) }))
        if (!again) break
        refreshAgain.current[pane] = false
        revision = ++revisions.current[pane]
      }
    } catch (reason) {
      if (revision !== revisions.current[pane]) return
      if (userNavigation) cwdGates.current[pane].clear(navigationID)
      const failure = { loading: false, refreshingLocation: false, error: String(reason) }
      modelsRef.current = { ...modelsRef.current, [pane]: { ...modelsRef.current[pane], ...failure } }
      setModels((old) => ({ ...old, [pane]: { ...old[pane], ...failure } }))
    } finally {
      if (revision === revisions.current[pane]) listingInFlight.current[pane] = false
    }
  }, [cancelDrag])

  useEffect(() => { void load('left'); void load('right') }, [load])
  useEffect(() => {
    const shortcut = (event: KeyboardEvent) => {
      const modalOpen = challengeOpen || settings || dropPreview !== null || deleteEntry !== null
      if (shouldNavigateOnBackspace(event, modalOpen)) {
        event.preventDefault()
        const current = modelsRef.current[activePane].listing.path
        void load(activePane, parentPath(current))
        return
      }
      if (modalOpen) return
      const action = fileShortcut(event, false)
      const model = modelsRef.current[activePane]
      const selected = model.selected
      if (action && selected && paneReady(model)) {
        event.preventDefault()
        if (action === 'delete') openDelete(activePane)
        else void runAction(() => api.queueHash(activePane, selected.path, model.listing.connectionID!))
        return
      }
      if (!event.ctrlKey || !event.shiftKey || event.altKey || event.metaKey) return
      if (event.key.toLowerCase() === 'l') {
        event.preventDefault()
        onLock()
      }
      if (event.key.toLowerCase() === 't') {
        event.preventDefault()
        setBootstrap((current) => {
          const theme = current.theme === 'system' ? 'light' : current.theme === 'light' ? 'dark' : 'system'
          void runAction(() => api.setTheme(theme))
          return { ...current, theme }
        })
      }
    }
    window.addEventListener('keydown', shortcut)
    return () => window.removeEventListener('keydown', shortcut)
  }, [activePane, challengeOpen, deleteEntry, dropPreview, load, onLock, openDelete, runAction, settings])
  useEffect(() => {
    let disposed = false
    let latest: JobUpdate[] = []
    let refreshTimer: number | undefined
    const apply = (updates: JobUpdate[]) => {
      if (disposed) return
      const old = new Map(latest.map((job) => [job.id, job]))
      latest = mergeJobUpdates(latest, updates)
      setJobs(latest)
      const changes = latest.filter((job) => old.get(job.id) !== job)
      // Transcripts are replaceable snapshots in jobs, not timeline deltas.
      // Avoid retaining hundreds of 64-KiB snapshots or repeating the same
      // "command running" entry for each output flush.
      const events = changes.filter((job) => {
        const previous = old.get(job.id)
        return !previous || job.state !== previous.state || job.stage !== previous.stage || job.method !== previous.method || job.message !== previous.message
      })
      if (events.length) setActivity((activity) => [...activity, ...events.map(({ output: _output, ...job }) => ({ ...job, observedAt: new Date().toISOString() }))].slice(-500))
      if (changes.some((job) => isFinished(job) && !old.get(job.id)?.finishedAt)) {
        window.clearTimeout(refreshTimer)
        refreshTimer = window.setTimeout(() => { void load('left', undefined, undefined, true); void load('right', undefined, undefined, true) }, 80)
      }
    }
    // Subscribe first; revision-aware merging closes the subscribe/snapshot race.
    const unsubscribe = onEvent('job:update', (update) => apply([update]))
    const reconcile = () => {
      if (document.visibilityState === 'hidden') return
      void api.jobSnapshot().then(apply).catch((reason) => { if (!disposed) setOperationError(String(reason)) })
    }
    reconcile()
    const timer = window.setInterval(reconcile, 2000)
    window.addEventListener('focus', reconcile)
    document.addEventListener('visibilitychange', reconcile)
    return () => {
      disposed = true
      unsubscribe()
      window.clearInterval(timer)
      window.clearTimeout(refreshTimer)
      window.removeEventListener('focus', reconcile)
      document.removeEventListener('visibilitychange', reconcile)
    }
  }, [load])

  const changeEndpoint = async (pane: PaneID, endpoint: string) => {
    switching.current[pane] = true
    const navigationID = cwdGates.current[pane].begin()
    cwdGates.current[pane].clear(navigationID)
    const originalConnectionID = modelsRef.current[pane].listing.connectionID
    let recoveryPath: string | undefined
    setDropPreview(null)
    setDeleteEntry(null)
    cancelDrag()
    listingInFlight.current[pane] = true
    const peer: PaneID = pane === 'left' ? 'right' : 'left'
    const revision = ++revisions.current[pane]
    const connecting = { requestedPath: undefined, selected: undefined, loading: true, refreshingLocation: false, error: '' }
    modelsRef.current = { ...modelsRef.current, [pane]: { ...modelsRef.current[pane], ...connecting } }
    setModels((old) => ({ ...old, [pane]: { ...old[pane], ...connecting } }))
    try {
      const listing = await api.changeEndpoint(pane, endpoint, modelsRef.current[peer].listing.endpoint, revision)
      if (revision !== revisions.current[pane]) return
      if (latestShellCWD.current[pane]?.connectionID !== listing.connectionID) delete latestShellCWD.current[pane]
      modelsRef.current = { ...modelsRef.current, [pane]: { listing, navigationID, loading: false, error: '' } }
      setModels((old) => ({ ...old, [pane]: { listing, navigationID, loading: false, error: '' } }))
    } catch (reason) {
      if (revision !== revisions.current[pane]) return
      const observed = latestShellCWD.current[pane]
      if (observed && observed.connectionID === originalConnectionID && modelsRef.current[pane].listing.connectionID === originalConnectionID && observed.path !== modelsRef.current[pane].listing.path) {
        // The previous PTY remained live while the new connection failed.
        // Replay only its latest location, never a location from another host.
        recoveryPath = observed.path
        setOperationError(String(reason))
      }
      setModels((old) => ({ ...old, [pane]: { ...old[pane], loading: false, error: String(reason) } }))
    } finally {
      if (revision === revisions.current[pane]) {
        listingInFlight.current[pane] = false
        switching.current[pane] = false
        if (recoveryPath !== undefined) void load(pane, recoveryPath, undefined, false, true)
      }
    }
  }

  const beginDrag = (event: ReactPointerEvent, pane: PaneID, entry: FileEntry) => {
    if (event.button !== 0 || !paneReady(modelsRef.current[pane])) return
    const sourceConnectionID = modelsRef.current[pane].listing.connectionID!
    const sourceRevision = revisions.current[pane]
    event.preventDefault()
    cancelDrag()
    const generation = dragGeneration.current
    const pointerID = event.pointerId
    const captureTarget = (event.currentTarget as HTMLElement).closest<HTMLElement>('.file-viewport')
    document.getSelection()?.removeAllRanges()
    const startX = event.clientX, startY = event.clientY
    let started = false
    let finished = false
    const targetAt = (current: PointerEvent) => {
      const under = document.elementFromPoint(current.clientX, current.clientY) as HTMLElement | null
      const target = resolveDropTarget(under, pane, { left: modelsRef.current.left.listing.path, right: modelsRef.current.right.listing.path })
      return target && paneReady(modelsRef.current[target.pane]) ? target : null
    }
    const move = (current: PointerEvent) => {
      if (current.pointerId !== pointerID) return
      // A missed native release must not turn later unpressed movement into
      // an unintended drop. Require a new deliberate gesture instead.
      if (current.pointerType === 'mouse' && !(current.buttons & 1)) { finish(true); return }
      if (!started && Math.hypot(current.clientX - startX, current.clientY - startY) < 7) return
      if (!started) {
        started = true
        document.documentElement.classList.add('dragging-files')
        // Capture only after the threshold, on a stable viewport rather than
        // a virtualized row. Ordinary clicks/double-clicks keep their target.
        try { captureTarget?.setPointerCapture?.(pointerID) } catch { /* Global cancellation remains available. */ }
      }
      setDropTarget(targetAt(current))
      setDrag({ pane, entry, x: current.clientX, y: current.clientY })
    }
    const finish = (cancelled: boolean, target: { pane: PaneID; directory: string } | null = null) => {
      if (finished) return
      finished = true
      if (cancelled && dragGeneration.current === generation) ++dragGeneration.current
      window.removeEventListener('pointermove', move, true)
      window.removeEventListener('pointerup', up, true)
      window.removeEventListener('pointercancel', cancelPointer, true)
      captureTarget?.removeEventListener('lostpointercapture', cancelPointer)
      document.documentElement.classList.remove('dragging-files')
      dragCleanup.current = null
      setDrag(null); setDropTarget(null)
      try { if (captureTarget?.hasPointerCapture?.(pointerID)) captureTarget.releasePointerCapture(pointerID) }
      catch { /* The native pointer may already have ended; the gesture is cleared. */ }
      if (cancelled || !started || !target) return
      const destinationConnectionID = modelsRef.current[target.pane].listing.connectionID!
      const destinationRevision = revisions.current[target.pane]
      const current = () => dragGeneration.current === generation && paneReady(modelsRef.current[pane]) && paneReady(modelsRef.current[target.pane]) &&
        modelsRef.current[pane].listing.connectionID === sourceConnectionID && modelsRef.current[target.pane].listing.connectionID === destinationConnectionID &&
        revisions.current[pane] === sourceRevision && revisions.current[target.pane] === destinationRevision
      if (!current()) return
      setOperationError('')
      void api.prepareDrop(pane, entry.path, target.pane, target.directory, sourceConnectionID, destinationConnectionID)
        .then((preview) => { if (current()) setDropPreview(preview) })
        .catch((reason) => { if (current()) setOperationError(String(reason)) })
    }
    const up = (current: PointerEvent) => {
      if (current.pointerId !== pointerID) return
      finish(current.button !== 0, started ? targetAt(current) : null)
    }
    const cancelPointer = (current: PointerEvent) => { if (current.pointerId === pointerID) finish(true) }
    dragCleanup.current = () => finish(true)
    window.addEventListener('pointermove', move, true)
    window.addEventListener('pointerup', up, true)
    window.addEventListener('pointercancel', cancelPointer, true)
    captureTarget?.addEventListener('lostpointercapture', cancelPointer)
  }

  const transfer = async (move: boolean) => {
    if (!dropPreview) return
    if (!paneReady(modelsRef.current[dropPreview.sourcePane]) || !paneReady(modelsRef.current[dropPreview.destinationPane]) ||
      modelsRef.current[dropPreview.sourcePane].listing.connectionID !== dropPreview.sourceConnectionID ||
      modelsRef.current[dropPreview.destinationPane].listing.connectionID !== dropPreview.destinationConnectionID) {
      setDropPreview(null)
      setOperationError('文件栏连接已改变，请重新选择并拖放')
      return
    }
    const request = { ...dropPreview, move, overwrite: dropPreview.conflict }
    if (await runAction(() => api.queueTransfer(request))) setDropPreview(null)
  }
  const currentHistory: HistoryEntry[] = jobs.filter((job) => ['succeeded', 'failed', 'cancelled'].includes(job.state)).map((job) => ({ id: job.id, operation: job.description, label: job.label, success: job.state === 'succeeded', message: job.message, output: job.output, method: job.method, state: job.state, finishedAt: job.finishedAt || '' }))
  const currentIDs = new Set(currentHistory.map((item) => item.id))
  const history = [...bootstrap.history.filter((item) => !currentIDs.has(item.id)), ...currentHistory]
  const select = (pane: PaneID, entry?: FileEntry) => setModels((old) => ({ ...old, [pane]: { ...old[pane], selected: entry } }))
  const themeLabel = bootstrap.theme === 'dark' ? '深色' : bootstrap.theme === 'light' ? '亮色' : '默认'

  return (
    <div className="workspace" data-theme={bootstrap.theme}>
      <header className="appbar">
        <div className="app-identity"><span className="logo">df</span><strong>dragfm</strong><span>安全双端点工作区</span></div>
        <div className="app-actions">
          <span className="theme-indicator" title="Ctrl+Shift+T 切换默认 / 亮色 / 深色">{themeLabel}</span>
          <button onClick={() => setSettings(true)}><Icon name="settings" />连接配置</button>
          <button onClick={onLock}><Icon name="lock" />锁定</button>
        </div>
      </header>
      {operationError && <div className="operation-error" role="alert"><span>{operationError}</span><button onClick={() => setOperationError('')} aria-label="关闭错误">关闭</button></div>}
      <main className="workspace-grid">
        {(['left', 'right'] as PaneID[]).map((pane) => <FilePane
          key={pane}
          pane={pane}
          model={models[pane]}
          hosts={bootstrap.hosts}
          active={activePane === pane}
          dropTarget={dropTarget}
          onFocus={() => setActivePane(pane)}
          onNavigate={(path, fromTerminal, navigationID) => {
            if (fromTerminal) {
              const connectionID = models[pane].listing.connectionID
              if (!connectionID || modelsRef.current[pane].listing.connectionID !== connectionID) return false
              latestShellCWD.current[pane] = { connectionID, path }
            }
            if (switching.current[pane]) return false
            if (fromTerminal && !cwdGates.current[pane].accept(path, navigationID)) return false
            // An unchanged shell prompt is a refresh, not new navigation. In
            // particular, it must not supersede an in-flight Backspace/List.
            if (fromTerminal && path === modelsRef.current[pane].listing.path) void load(pane, undefined, undefined, true)
            else void load(pane, path, undefined, false, Boolean(fromTerminal))
            return true
          }}
          onEndpoint={(endpoint) => void changeEndpoint(pane, endpoint)}
          onRefresh={() => {
            const model = modelsRef.current[pane]
            if (model.error) void load(pane, model.requestedPath || model.listing.path)
            else void load(pane, undefined, undefined, false, false, true)
          }}
          onSyncFailure={(navigationID) => modelsRef.current[pane].listing.connectionID === models[pane].listing.connectionID && cwdGates.current[pane].clear(navigationID)}
          onSelect={(entry) => select(pane, entry)}
          onBeginDrag={beginDrag}
          onDelete={() => openDelete(pane)}
          onHash={() => paneReady(models[pane]) && models[pane].selected && void runAction(() => api.queueHash(pane, models[pane].selected!.path, models[pane].listing.connectionID!))}
        />)}
        <TaskPane jobs={jobs} activity={activity} history={history} activePane={activePane} onCommand={(target, command) => runAction(() => {
          if (target === '控制机') return api.queueCommand(target, command, 0, '')
          const pane = target === '左栏' ? 'left' : 'right'
          const model = modelsRef.current[pane]
          const { connectionID, path } = models[pane].listing
          if (!connectionID || connectionID !== model.listing.connectionID || path !== model.listing.path ||
              switching.current[pane] || model.error || (model.loading && !model.refreshingLocation)) {
            throw new Error('文件栏尚未就绪，请等待连接或刷新后再提交命令')
          }
          return api.queueCommand(target, command, connectionID, path)
        })} onCancel={(id) => void runAction(() => api.cancelJob(id))} />
      </main>
      {drag && <div className="drag-ghost" style={{ transform: `translate(${drag.x + 14}px, ${drag.y + 12}px)` }}><Icon name={drag.entry.directory ? 'folder' : 'file'} /><span>{drag.entry.name}</span>{dropTarget && <small>放入 {dropTarget.directory}</small>}</div>}
      {dropPreview && <Modal title={dropPreview.conflict ? '目标中已有同名项目' : '确认传输'} onClose={() => setDropPreview(null)}>
        <div className="drop-confirm">
          <div className="transfer-path"><span>{dropPreview.name}</span><Icon name="move" /><span>{dropPreview.destinationDirectory}</span></div>
          <p>{dropPreview.conflict ? '目录使用合并语义；文件将原子替换。移动操作会在完整哈希校验后才删除源。' : '选择复制或移动。任务会进入全局单并发队列。'}</p>
          <div className="choice-grid">
            <button className="choice-button" onClick={() => void transfer(false)}><Icon name="copy" /><strong>{dropPreview.conflict ? '复制并覆盖' : '复制'}</strong><span>保留源项目</span></button>
            <button className="choice-button warning" onClick={() => void transfer(true)}><Icon name="move" /><strong>{dropPreview.conflict ? '移动并覆盖' : '移动'}</strong><span>校验后删除源</span></button>
            <button className="choice-button" type="button" onClick={() => setDropPreview(null)}><Icon name="close" /><strong>取消</strong><span>不加入队列</span></button>
          </div>
        </div>
      </Modal>}
      {deleteEntry && <Modal title="确认删除" onClose={deleteEntry.submitting ? undefined : () => setDeleteEntry(null)}>
        <div className="delete-confirm"><Icon name="trash" /><div>
          <strong>{deleteEntry.entry.name}</strong>
          <p>{models[deleteEntry.pane].listing.endpoint} · {deleteEntry.entry.path}</p>
          {deleteEntry.error && <p role="alert">{deleteEntry.error}</p>}
        </div></div>
        <footer className="modal-footer">
          <span aria-live="polite">{deleteEntry.error ? '未加入队列' : !deleteEntry.version ? '正在核对删除目标…' : deleteEntry.entry.directory ? '将永久删除整个目录及其内容。' : deleteEntry.entry.symlink ? '只删除符号链接，保留链接指向的内容。' : '将永久删除此文件。执行前会再次核对目标。'}</span>
          <button className="secondary-button" disabled={deleteEntry.submitting} onClick={() => setDeleteEntry(null)}>取消</button>
          <button className="danger-button" disabled={!deleteEntry.version || deleteEntry.submitting} onClick={() => void confirmDelete()}>{deleteEntry.submitting ? '正在提交…' : '删除'}</button>
        </footer>
      </Modal>}
      {settings && <ConfigEditor onClose={() => setSettings(false)} onSaved={(next, close = true) => {
        setBootstrap(next)
        if (close) setSettings(false)
        for (const pane of ['left', 'right'] as const) {
          const current = modelsRef.current[pane].listing.endpoint
          if (!next.hosts.includes(current)) void changeEndpoint(pane, '本机')
          else if (close) void changeEndpoint(pane, current)
        }
      }} />}
    </div>
  )
}
