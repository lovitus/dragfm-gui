import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { Bootstrap, DirectoryListing, PaneID, TerminalCWD } from '../types'

// Workspace, FilePane, TerminalPane and CWDGate are real. Only the native RPC,
// event transport and xterm's browser renderer are fixture boundaries.
const { list, changeEndpoint, changeDirectory, ready, startTerminal, closeTerminal, listeners } = vi.hoisted(() => ({
  list: vi.fn<(pane: PaneID, endpoint: string, path: string, revision: number) => Promise<DirectoryListing>>(),
  changeEndpoint: vi.fn<(pane: PaneID, endpoint: string, peer: string, revision: number) => Promise<DirectoryListing>>(),
  changeDirectory: vi.fn<(session: string, path: string) => Promise<void>>(),
  ready: vi.fn<(session: string) => Promise<void>>(),
  startTerminal: vi.fn<(pane: PaneID, path: string, rows: number, columns: number, connectionID: number) => Promise<string>>(),
  closeTerminal: vi.fn<(session: string) => Promise<void>>(),
  listeners: new Map<string, Set<(event: TerminalCWD) => void>>(),
}))
vi.mock('../api', () => ({
  api: { list, changeEndpoint, terminalChangeDirectory: changeDirectory, startTerminal, terminalReady: ready, closeTerminal, jobSnapshot: async () => [] },
  onEvent: (name: string, callback: (event: TerminalCWD) => void) => {
    const subscribers = listeners.get(name) ?? new Set<(event: TerminalCWD) => void>()
    subscribers.add(callback); listeners.set(name, subscribers)
    return () => { subscribers.delete(callback) }
  },
}))
vi.mock('@xterm/xterm', () => ({ Terminal: class {
  rows = 24; cols = 80
  loadAddon() {} open() {} focus() {} dispose() {} write() {}
  onData() { return { dispose() {} } }
} }))
vi.mock('@xterm/addon-fit', () => ({ FitAddon: class { fit() {} } }))
import Workspace from './Workspace'

const initial: Bootstrap = { unlocked: true, hosts: ['本机', 'Saved SSH'], leftEndpoint: '本机', rightEndpoint: '本机', leftPath: '/old', rightPath: '/target', theme: 'system', history: [] }
const listing = (pane: PaneID, endpoint: string, path: string, connectionID = pane === 'left' ? 1 : 2): DirectoryListing => ({ pane, endpoint, path, connectionID, entries: [] })
function deferred<T>() {
  let resolve!: (value: T) => void, reject!: (reason: Error) => void
  const promise = new Promise<T>((success, failure) => { resolve = success; reject = failure })
  return { promise, resolve, reject }
}
async function prompt(path: string, sequence: number, connectionID = 1) {
  await act(async () => {
    for (const callback of listeners.get('terminal:cwd') ?? []) callback({ pane: 'left', session: `left:${connectionID}`, path, sequence })
  })
}
async function settled() {
  await waitFor(() => expect(document.querySelectorAll('.loading-line')).toHaveLength(0))
}
async function startWorkspace() {
  render(<Workspace initial={initial} onLock={() => {}} />)
  await waitFor(() => { expect(ready).toHaveBeenCalledWith('left:1'); expect(ready).toHaveBeenCalledWith('right:2') })
  await prompt('/old', 1)
  await settled()
}
function navigate(path: string) {
  const input = screen.getByLabelText('left路径')
  fireEvent.change(input, { target: { value: path } })
  fireEvent.submit(input.closest('form')!)
}

beforeEach(() => {
  list.mockImplementation(async (pane, endpoint, path) => listing(pane, endpoint, path))
  changeDirectory.mockResolvedValue(undefined)
  ready.mockResolvedValue(undefined)
  closeTerminal.mockResolvedValue(undefined)
  startTerminal.mockImplementation(async (pane, _path, _rows, _columns, connectionID) => `${pane}:${connectionID}`)
})
afterEach(() => {
  cleanup(); listeners.clear()
  for (const mock of [list, changeEndpoint, changeDirectory, ready, startTerminal, closeTerminal]) mock.mockReset()
})

it('does not let a delayed shell prompt replace a pending Backspace navigation', async () => {
  const navigation = deferred<DirectoryListing>()
  list.mockImplementation(async (pane, endpoint, path) => pane === 'left' && path === '/' ? navigation.promise : listing(pane, endpoint, path))
  await startWorkspace()
  const previousReads = list.mock.calls.filter(([pane, , path]) => pane === 'left' && path === '/old').length
  const viewport = document.querySelector<HTMLElement>('.file-viewport')!
  viewport.focus()
  fireEvent.keyDown(viewport, { key: 'Backspace' })
  await waitFor(() => expect(list).toHaveBeenCalledWith('left', '本机', '/', expect.any(Number)))
  await prompt('/old', 2)
  expect(list.mock.calls.filter(([pane, , path]) => pane === 'left' && path === '/old')).toHaveLength(previousReads)
  await act(async () => { navigation.resolve(listing('left', '本机', '/')); await navigation.promise })
  await waitFor(() => expect(screen.getByLabelText('left路径')).toHaveValue('/'))
})

it('restores the original connection latest cwd after a failed endpoint switch', async () => {
  const connecting = deferred<DirectoryListing>()
  changeEndpoint.mockReturnValue(connecting.promise)
  await startWorkspace()
  fireEvent.change(screen.getByLabelText('left主机'), { target: { value: 'Saved SSH' } })
  await prompt('/middle', 2)
  await prompt('/new', 3)
  expect(screen.getByLabelText('left路径')).toHaveValue('/old')
  await act(async () => { connecting.reject(new Error('saved route unavailable')) })
  await waitFor(() => expect(screen.getByLabelText('left路径'), 'SWITCH_FAILURE_CWD_RECOVERY').toHaveValue('/new'))
  await settled()
  expect(screen.getByLabelText('left主机')).toHaveValue('本机')
  expect(screen.getByRole('alert')).toHaveTextContent('saved route unavailable')
  expect(startTerminal).toHaveBeenCalledTimes(2)
  expect(closeTerminal).not.toHaveBeenCalled()
  expect(changeDirectory).not.toHaveBeenCalled()
  const reads = list.mock.calls.length
  await prompt('/new', 4)
  await settled()
  expect(list.mock.calls.length).toBe(reads + 1)
  expect(list).toHaveBeenLastCalledWith('left', '本机', '/new', expect.any(Number))
})

it('discards the previous connection cwd when the endpoint switch succeeds', async () => {
  const connecting = deferred<DirectoryListing>()
  changeEndpoint.mockReturnValue(connecting.promise)
  await startWorkspace()
  fireEvent.change(screen.getByLabelText('left主机'), { target: { value: 'Saved SSH' } })
  await prompt('/new', 2)
  await act(async () => { connecting.resolve(listing('left', 'Saved SSH', '/remote', 3)); await connecting.promise })
  await waitFor(() => expect(ready).toHaveBeenCalledWith('left:3'))
  list.mockImplementation(async (pane, endpoint, path) => listing(pane, endpoint, path, pane === 'left' ? 3 : 2))
  await prompt('/remote', 1, 3)
  await prompt('/obsolete', 3, 1)
  await settled()
  expect(screen.getByLabelText('left主机')).toHaveValue('Saved SSH')
  expect(screen.getByLabelText('left路径')).toHaveValue('/remote')
  expect(list.mock.calls.some(([, , path]) => path === '/new' || path === '/obsolete')).toBe(false)
  expect(changeDirectory).not.toHaveBeenCalled()
  expect(closeTerminal).toHaveBeenCalledWith('left:1')
})

it.each([
  ['/two', 'before'], ['/two', 'after'], ['/one', 'before'], ['/one', 'after'],
])('keeps newer user navigation to %s when the resumed prompt is %s an old cd refusal', async (nextPath, order) => {
  const refused = deferred<void>(), navigation = deferred<DirectoryListing>()
  changeDirectory.mockReturnValueOnce(refused.promise)
  await startWorkspace()
  navigate('/one')
  await waitFor(() => expect(changeDirectory).toHaveBeenCalledWith('left:1', '/one'))
  list.mockImplementation(async (pane, endpoint, path) => pane === 'left' && path === nextPath ? navigation.promise : listing(pane, endpoint, path))
  const oldReads = list.mock.calls.filter(([pane, , path]) => pane === 'left' && path === '/old').length
  const before = list.mock.calls.length
  navigate(nextPath)
  await waitFor(() => expect(list.mock.calls.length).toBe(before + 1))
  if (order === 'before') await prompt('/old', 2)
  await act(async () => { refused.reject(new Error('obsolete navigation refused')) })
  if (order === 'after') await prompt('/old', 2)
  expect(list.mock.calls.filter(([pane, , path]) => pane === 'left' && path === '/old'), 'NEWER_LIST_OWNS_CWD_GATE').toHaveLength(oldReads)
  const readingStatus = screen.getByRole('status')
  expect(readingStatus).toHaveAttribute('title', nextPath)
  expect(readingStatus).toHaveTextContent(`正在读取 ${nextPath} · 列表仍显示上次读取结果`)
  expect(screen.queryByText('obsolete navigation refused', { exact: false })).not.toBeInTheDocument()
  await act(async () => { navigation.resolve(listing('left', '本机', nextPath)); await navigation.promise })
  await waitFor(() => expect(changeDirectory, 'NEWER_LIST_OWNS_CWD_GATE').toHaveBeenCalledTimes(2))
  expect(changeDirectory).toHaveBeenLastCalledWith('left:1', nextPath)
  await prompt(nextPath, 3)
  await settled()
  expect(screen.queryByRole('status')).not.toBeInTheDocument()
  expect(screen.getByLabelText('left路径'), 'NEWER_LIST_OWNS_CWD_GATE').toHaveValue(nextPath)
})

it('keeps pending cd ownership through a background file refresh', async () => {
  const refused = deferred<void>()
  changeDirectory.mockReturnValueOnce(refused.promise)
  await startWorkspace()
  navigate('/one')
  await waitFor(() => expect(changeDirectory).toHaveBeenCalledWith('left:1', '/one'))
  const reads = list.mock.calls.length
  fireEvent.click(document.querySelector('.file-pane[data-pane="left"] button[title="刷新"]')!)
  await settled()
  expect(list.mock.calls.length).toBe(reads + 1)
  await act(async () => { refused.reject(new Error('terminal busy')) })
  expect(screen.getByRole('status')).toHaveTextContent('terminal busy')
  await prompt('/old', 2)
  await waitFor(() => expect(screen.getByLabelText('left路径')).toHaveValue('/old'))
  expect(changeDirectory).toHaveBeenCalledExactlyOnceWith('left:1', '/one')
})
