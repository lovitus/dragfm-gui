import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Bootstrap, DirectoryListing, DropPreview, PaneID } from '../types'

const { list, queueHash, queueDelete, prepareDrop, queueTransfer } = vi.hoisted(() => ({
  list: vi.fn<(pane: PaneID, endpoint: string, path: string) => Promise<DirectoryListing>>(),
  queueHash: vi.fn(),
  queueDelete: vi.fn(),
  prepareDrop: vi.fn(),
  queueTransfer: vi.fn(),
}))

vi.mock('../api', () => ({
  api: {
    list,
    jobSnapshot: vi.fn(async () => []),
    changeEndpoint: vi.fn(),
    setTheme: vi.fn(),
    queueHash,
    prepareDelete: vi.fn(async () => 'confirmed-version'),
    queueDelete,
    queueCommand: vi.fn(),
    cancelJob: vi.fn(),
    prepareDrop,
    queueTransfer,
  },
  onEvent: vi.fn(() => () => {}),
}))

vi.mock('./TerminalPane', () => ({
  default: ({ pane, path, onCWD }: { pane: PaneID; path: string; onCWD: (path: string) => void }) =>
    <button data-testid={`prompt-${pane}`} onClick={() => onCWD(path)}>prompt</button>,
}))

import Workspace from './Workspace'

const initial: Bootstrap = {
  unlocked: true,
  hosts: ['本机'],
  leftEndpoint: '本机',
  rightEndpoint: '本机',
  leftPath: '/left',
  rightPath: '/right',
  theme: 'system',
  history: [],
}

async function renderDraggableWorkspace(conflict = false) {
  list.mockImplementation(async (pane, endpoint, path) => ({ pane, endpoint, path, connectionID: pane === 'left' ? 1 : 2, entries: pane === 'left'
    ? [{ name: 'source.txt', path: '/left/source.txt', mode: '-rw-------', size: 4, modified: new Date(0).toISOString(), directory: false, symlink: false }]
    : ['archive', 'other'].map((name) => ({ name, path: '/right/' + name, mode: 'drwx------', size: 0, modified: new Date(0).toISOString(), directory: true, symlink: false })) }))
  prepareDrop.mockImplementation(async (sourcePane: PaneID, sourcePath: string, destinationPane: PaneID, destinationDirectory: string, sourceConnectionID: number, destinationConnectionID: number): Promise<DropPreview> => ({
    sourcePane, sourcePath, destinationPane, destinationDirectory, sourceConnectionID, destinationConnectionID,
    targetPath: destinationDirectory + '/source.txt', name: 'source.txt', conflict,
  }))
  render(<Workspace initial={initial} onLock={() => {}} />)
  const source = (await screen.findByText('source.txt')).closest<HTMLElement>('.file-row')!
  const archive = (await screen.findByText('archive')).closest<HTMLElement>('.file-row')!
  const other = (await screen.findByText('other')).closest<HTMLElement>('.file-row')!
  // jsdom has no layout. Only hit-testing is supplied; the production
  // Workspace owns the gesture, async preparation and visible confirmation.
  const hitTest = vi.fn<() => HTMLElement | null>(() => archive)
  Object.defineProperty(document, 'elementFromPoint', { configurable: true, value: hitTest })
  return { source, archive, other, hitTest }
}

describe('Workspace refresh integration', () => {
  afterEach(() => { cleanup(); vi.restoreAllMocks() })
  beforeEach(() => {
    list.mockReset()
    queueHash.mockReset()
    queueDelete.mockReset()
    prepareDrop.mockReset()
    queueTransfer.mockReset()
    list.mockImplementation(async (pane, endpoint, path) => ({ pane, endpoint, path, connectionID: pane === 'left' ? 1 : 2, entries: [] }))
  })

  it('refreshes the pane after every terminal prompt even when cwd is unchanged', async () => {
    render(<Workspace initial={initial} onLock={() => {}} />)
    await waitFor(() => expect(list).toHaveBeenCalledTimes(2))
    fireEvent.click(await screen.findByTestId('prompt-left'))
    await waitFor(() => expect(list).toHaveBeenCalledTimes(3))
    expect(list).toHaveBeenLastCalledWith('left', '本机', '/left', 2)
  })

  it('navigates to the active pane parent with no selected row', async () => {
    render(<Workspace initial={initial} onLock={() => {}} />)
    await waitFor(() => expect(list).toHaveBeenCalledTimes(2))
    const viewport = document.querySelector<HTMLElement>('.file-viewport')!
    viewport.focus()
    fireEvent.keyDown(viewport, { key: 'Backspace' })
    await waitFor(() => expect(list).toHaveBeenCalledTimes(3))
    expect(list).toHaveBeenLastCalledWith('left', '本机', '/', 2)
  })

  it('runs d and h only for the selected file in the active pane', async () => {
    list.mockImplementation(async (pane, endpoint, path) => ({ pane, endpoint, path, connectionID: pane === 'left' ? 1 : 2, entries: [{ name: `${pane}.txt`, path: `${path}/${pane}.txt`, mode: '-rw-------', size: 4, modified: new Date(0).toISOString(), directory: false, symlink: false }] }))
    render(<Workspace initial={initial} onLock={() => {}} />)
    const leftName = await screen.findByText('left.txt')
    fireEvent.pointerDown(leftName.closest('.file-row')!, { button: 0, clientX: 10, clientY: 10 })
    fireEvent.keyDown(document.body, { key: 'h' })
    await waitFor(() => expect(queueHash).toHaveBeenCalledWith('left', '/left/left.txt', 1))
    fireEvent.keyDown(document.body, { key: 'd' })
    expect(await screen.findByText('确认删除')).toBeInTheDocument()
    const confirm = within(screen.getByRole('dialog')).getByRole('button', { name: '删除' })
    await waitFor(() => expect(confirm).toBeEnabled())
    fireEvent.click(confirm)
    expect(queueDelete).toHaveBeenCalledWith('left', '/left/left.txt', false, 1, 'confirmed-version')
  })

  it('drops across panes onto the hovered directory without selecting page text', async () => {
    list.mockImplementation(async (pane, endpoint, path) => ({ pane, endpoint, path, connectionID: pane === 'left' ? 1 : 2, entries: pane === 'left'
      ? [{ name: 'source.txt', path: '/left/source.txt', mode: '-rw-------', size: 4, modified: new Date(0).toISOString(), directory: false, symlink: false }]
      : [{ name: 'archive', path: '/right/archive', mode: 'drwx------', size: 0, modified: new Date(0).toISOString(), directory: true, symlink: false }] }))
    prepareDrop.mockResolvedValue({ sourcePane: 'left', sourcePath: '/left/source.txt', destinationPane: 'right', destinationDirectory: '/right/archive', targetPath: '/right/archive/source.txt', name: 'source.txt', conflict: false, sourceConnectionID: 1, destinationConnectionID: 2 })
    render(<Workspace initial={initial} onLock={() => {}} />)
    const source = (await screen.findByText('source.txt')).closest('.file-row')!
    const destination = (await screen.findByText('archive')).closest('.file-row')!
    Object.defineProperty(document, 'elementFromPoint', { configurable: true, value: () => destination })
    fireEvent.pointerDown(source, { pointerId: 1, pointerType: 'mouse', button: 0, buttons: 1, clientX: 10, clientY: 10 })
    fireEvent.pointerMove(window, { pointerId: 1, pointerType: 'mouse', buttons: 1, clientX: 40, clientY: 40 })
    fireEvent.pointerUp(window, { pointerId: 1, pointerType: 'mouse', button: 0, clientX: 40, clientY: 40 })
    await waitFor(() => expect(prepareDrop).toHaveBeenCalledWith('left', '/left/source.txt', 'right', '/right/archive', 1, 2))
    expect(await screen.findByRole('dialog')).toHaveTextContent('/right/archive')
    expect(document.getSelection()?.toString() || '').toBe('')
  })

  it.each([false, true])('allows cancelling a prepared drop (conflict: %s)', async (conflict) => {
    const { source } = await renderDraggableWorkspace(conflict)
    const pointer = { pointerId: 7, pointerType: 'mouse', button: 0, buttons: 1, clientX: 40, clientY: 40 }
    fireEvent.pointerDown(source, { ...pointer, clientX: 10, clientY: 10 })
    fireEvent.pointerMove(window, pointer)
    fireEvent.pointerUp(window, { ...pointer, buttons: 0 })

    const dialog = await screen.findByRole('dialog', { name: conflict ? '目标中已有同名项目' : '确认传输' })
    expect(within(dialog).getByRole('button', { name: conflict ? /^复制并覆盖/ : /^复制(?!并覆盖)/ })).toBeEnabled()
    expect(within(dialog).getByRole('button', { name: conflict ? /^移动并覆盖/ : /^移动(?!并覆盖)/ })).toBeEnabled()
    const cancel = within(dialog).queryByRole('button', { name: /^取消/ })
    expect(cancel, 'DROP_CONFIRM_CANCEL_UNAVAILABLE').not.toBeNull()
    expect(cancel).toBeEnabled()
    fireEvent.click(cancel!)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(queueTransfer).not.toHaveBeenCalled()
  })

  it.each(['escape', 'blur', 'hidden', 'released-mouse', 'lost-capture'] as const)('clears interrupted drag on %s and rejects its late release', async (interruption) => {
    const { source, archive } = await renderDraggableWorkspace()
    const pointer = { pointerId: 7, pointerType: 'mouse', button: 0, buttons: 1, clientX: 40, clientY: 40 }
    fireEvent.pointerDown(source, { ...pointer, clientX: 10, clientY: 10 })
    fireEvent.pointerMove(window, pointer)
    expect(document.querySelector('.drag-ghost')).toBeInTheDocument()
    expect(archive).toHaveClass('drop-target')
    if (interruption === 'escape') fireEvent.keyDown(source, { key: 'Escape' })
    if (interruption === 'blur') fireEvent.blur(window)
    if (interruption === 'hidden') {
      vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
      fireEvent(document, new Event('visibilitychange'))
    }
    if (interruption === 'released-mouse') fireEvent.pointerMove(window, { ...pointer, buttons: 0 })
    if (interruption === 'lost-capture') fireEvent.lostPointerCapture(source.closest('.file-viewport')!, pointer)
    expect(document.querySelector('.drag-ghost'), 'DRAG_INTERRUPTION_LEFT_GHOST').toBeNull()
    expect(archive).not.toHaveClass('drop-target')
    expect(document.documentElement).not.toHaveClass('dragging-files')
    fireEvent.pointerUp(window, { ...pointer, buttons: 0 })
    await act(async () => {})
    expect(screen.queryByRole('dialog'), 'DRAG_INTERRUPTION_LEFT_GHOST').toBeNull()
    expect(prepareDrop).not.toHaveBeenCalled()
    vi.restoreAllMocks()
    fireEvent.pointerDown(source, { ...pointer, clientX: 10, clientY: 10 })
    fireEvent.pointerMove(window, pointer)
    fireEvent.pointerUp(window, { ...pointer, buttons: 0 })
    expect(await screen.findByRole('dialog')).toHaveTextContent('/right/archive')
  })

  it.each(['another-directory', 'outside-workspace'] as const)('uses the release location for %s instead of the last hover', async (location) => {
    const { source, other, hitTest } = await renderDraggableWorkspace()
    const pointer = { pointerId: 7, pointerType: 'mouse', button: 0, buttons: 1, clientX: 40, clientY: 40 }
    fireEvent.pointerDown(source, { ...pointer, clientX: 10, clientY: 10 })
    fireEvent.pointerMove(window, pointer)
    hitTest.mockReturnValue(location === 'another-directory' ? other : null)
    fireEvent.pointerUp(window, { ...pointer, buttons: 0, clientX: 80, clientY: 80 })
    await act(async () => {})
    if (location === 'outside-workspace') {
      expect(screen.queryByRole('dialog'), 'DRAG_RELEASE_USED_OLD_TARGET').toBeNull()
      expect(prepareDrop).not.toHaveBeenCalled()
    } else {
      expect(await screen.findByRole('dialog'), 'DRAG_RELEASE_USED_OLD_TARGET').toHaveTextContent('/right/other')
    }
    expect(document.querySelector('.drag-ghost')).toBeNull()
  })

  it.each(['resolved', 'rejected'] as const)('ignores a %s preview from the previous drag', async (outcome) => {
    const { source, other, hitTest } = await renderDraggableWorkspace()
    let resolve!: (preview: DropPreview) => void
    let reject!: (reason: Error) => void
    const pending = new Promise<DropPreview>((done, fail) => { resolve = done; reject = fail })
    prepareDrop.mockReturnValueOnce(pending)
    const pointer = { pointerId: 7, pointerType: 'mouse', button: 0, buttons: 1, clientX: 40, clientY: 40 }
    fireEvent.pointerDown(source, { ...pointer, clientX: 10, clientY: 10 })
    fireEvent.pointerMove(window, pointer)
    fireEvent.pointerUp(window, { ...pointer, buttons: 0 })
    hitTest.mockReturnValue(other)
    fireEvent.pointerDown(source, { ...pointer, clientX: 10, clientY: 10 })
    fireEvent.pointerMove(window, pointer)
    await act(async () => {
      if (outcome === 'resolved') resolve({ sourcePane: 'left', sourcePath: '/left/source.txt', destinationPane: 'right', destinationDirectory: '/right/archive', targetPath: '/right/archive/source.txt', name: 'source.txt', conflict: false, sourceConnectionID: 1, destinationConnectionID: 2 })
      else reject(new Error('obsolete preview failed'))
      await pending.catch(() => {})
    })
    expect(screen.queryByRole(outcome === 'resolved' ? 'dialog' : 'alert'), 'STALE_DRAG_PREVIEW_REAPPEARED').toBeNull()
    expect(document.querySelector('.drag-ghost')).toHaveTextContent('/right/other')
    fireEvent.pointerUp(window, { ...pointer, buttons: 0 })
    expect(await screen.findByRole('dialog')).toHaveTextContent('/right/other')
  })

  it('keeps a drag bound to its initiating pointer until that pointer releases', async () => {
    const { source } = await renderDraggableWorkspace()
    const pointer = { pointerId: 7, pointerType: 'mouse', button: 0, buttons: 1, clientX: 40, clientY: 40 }
    fireEvent.pointerDown(source, { ...pointer, clientX: 10, clientY: 10 })
    fireEvent.pointerMove(window, { ...pointer, pointerId: 8 })
    expect(document.querySelector('.drag-ghost'), 'DRAG_ACCEPTED_ANOTHER_POINTER').toBeNull()
    fireEvent.pointerMove(window, pointer)
    fireEvent.pointerUp(window, { ...pointer, pointerId: 8, buttons: 0 })
    fireEvent.pointerCancel(window, { ...pointer, pointerId: 8 })
    await act(async () => {})
    expect(screen.queryByRole('dialog'), 'DRAG_ACCEPTED_ANOTHER_POINTER').toBeNull()
    expect(document.querySelector('.drag-ghost')).toBeInTheDocument()
    fireEvent.pointerUp(window, { ...pointer, buttons: 0 })
    expect(await screen.findByRole('dialog')).toHaveTextContent('/right/archive')
  })
})
