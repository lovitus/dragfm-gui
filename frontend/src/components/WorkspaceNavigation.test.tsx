import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Bootstrap, DirectoryListing, JobUpdate, PaneID } from '../types'

const { list, listeners, queueCommand, changeEndpoint } = vi.hoisted(() => ({
  queueCommand: vi.fn(), changeEndpoint: vi.fn(),
  list: vi.fn<(pane: PaneID, endpoint: string, path: string) => Promise<DirectoryListing>>(),
  listeners: new Map<string, (value: JobUpdate) => void>(),
}))
vi.mock('../api', () => ({
  api: { list, queueCommand, changeEndpoint, jobSnapshot: async () => [] },
  onEvent: (name: string, callback: (value: JobUpdate) => void) => { listeners.set(name, callback); return () => listeners.delete(name) },
}))
vi.mock('./TerminalPane', () => ({ default: () => null }))
import Workspace from './Workspace'

const initial: Bootstrap = {
  unlocked: true, hosts: ['本机'], leftEndpoint: '本机', rightEndpoint: '本机',
  leftPath: '/source', rightPath: '/target', theme: 'system', history: [],
}

describe('navigation wins over automatic task refresh', () => {
  afterEach(() => { cleanup(); list.mockReset(); queueCommand.mockReset(); changeEndpoint.mockReset(); listeners.clear() })

  it('accepts one bound command during a completion refresh but blocks changing locations', async () => {
    let finish!: (listing: DirectoryListing) => void
    const refresh = new Promise<DirectoryListing>((resolve) => { finish = resolve })
    const right: DirectoryListing = { pane: 'right', endpoint: '本机', path: '/target', connectionID: 22, entries: [] }
    const updated = { ...right, entries: [{ name: 'result.txt', path: '/target/result.txt', mode: '-rw-------', size: 4, modified: new Date(0).toISOString(), directory: false, symlink: false }] }
    let reads = 0
    list.mockImplementation(async (pane, endpoint, path) => pane === 'left'
      ? { pane, endpoint, path, connectionID: 11, entries: [] } : [right, refresh, updated][reads++] ?? new Promise<DirectoryListing>(() => {}))
    changeEndpoint.mockReturnValue(new Promise<DirectoryListing>(() => {}))
    queueCommand.mockResolvedValue('admitted')
    render(<Workspace initial={{ ...initial, hosts: ['本机', 'other'] }} onLock={() => {}} />)
    const busy = () => document.querySelector('.file-pane[data-pane="right"] .file-list-shell')?.getAttribute('aria-busy')
    await waitFor(() => expect(busy()).toBe('false'))
    const field = screen.getByPlaceholderText('输入命令，回车入队')
    fireEvent.change(screen.getByLabelText('命令目标'), { target: { value: '右栏' } })
    fireEvent.change(field, { target: { value: 'pwd' } })
    act(() => listeners.get('job:update')!({
      id: 'transfer', revision: 1, state: 'succeeded', description: 'copy',
      message: 'done', progress: 1, progressKnown: true, indeterminate: false, finishedAt: new Date().toISOString(),
    }))
    await waitFor(() => expect(busy()).toBe('true'))
    await act(async () => { fireEvent.submit(field.closest('form')!) })
    expect((field as HTMLInputElement).value, 'COMMAND_BLOCKED_BY_REFRESH').toBe('')
    expect(queueCommand.mock.calls).toEqual([['右栏', 'pwd', 22, '/target']])

    act(() => listeners.get('job:update')!({
      id: 'admitted', revision: 2, state: 'succeeded', description: 'command',
      message: 'done', progress: 1, progressKnown: true, indeterminate: false, finishedAt: new Date().toISOString(),
    }))
    await waitFor(() => expect(list.mock.calls.filter(([pane]) => pane === 'left')).toHaveLength(3))
    await act(async () => { finish(right); await refresh })
    expect(await screen.findByText('result.txt')).toBeVisible()
    expect(reads).toBe(3)

    const path = screen.getByLabelText('right路径')
    fireEvent.change(path, { target: { value: '/different' } })
    fireEvent.submit(path.closest('form')!)
    fireEvent.change(field, { target: { value: 'keep draft' } })
    await act(async () => { fireEvent.submit(field.closest('form')!) })
    expect(field).toHaveValue('keep draft')
    expect(queueCommand).toHaveBeenCalledTimes(1)
    fireEvent.change(screen.getByLabelText('right主机'), { target: { value: 'other' } })
    await act(async () => { fireEvent.submit(field.closest('form')!) })
    expect(field).toHaveValue('keep draft')
    expect(queueCommand).toHaveBeenCalledTimes(1)
  })

  it('does not replace pending Backspace navigation with the old rendered path', async () => {
    let finishNavigation!: (listing: DirectoryListing) => void
    const navigation = new Promise<DirectoryListing>((resolve) => { finishNavigation = resolve })
    list.mockImplementation(async (pane, endpoint, path) => path === '/' && pane === 'left'
      ? navigation : { pane, endpoint, path, connectionID: pane === 'left' ? 1 : 2, entries: [] })
    render(<Workspace initial={initial} onLock={() => {}} />)
    await waitFor(() => expect(list).toHaveBeenCalledTimes(2))
    const viewport = document.querySelector<HTMLElement>('.file-viewport')!
    viewport.focus()
    fireEvent.keyDown(viewport, { key: 'Backspace' })
    await waitFor(() => expect(list).toHaveBeenCalledWith('left', '本机', '/', 2))
    act(() => listeners.get('job:update')!({
      id: 'completed-transfer', revision: 1, state: 'succeeded', description: 'copy',
      message: 'done', progress: 1, progressKnown: true, indeterminate: false,
      finishedAt: new Date().toISOString(),
    }))
    // The right pane proves that the completion-refresh timer really fired.
    await waitFor(() => expect(list.mock.calls.filter(([pane]) => pane === 'right')).toHaveLength(2))
    expect(list.mock.calls.filter(([pane, , path]) => pane === 'left' && path === '/source')).toHaveLength(1)
    await act(async () => { finishNavigation({ pane: 'left', endpoint: '本机', path: '/', connectionID: 1, entries: [] }); await navigation })
    await waitFor(() => expect(screen.getByLabelText('left路径')).toHaveValue('/'))
  })
})
