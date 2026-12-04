import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { TerminalCWD } from '../types'

const { listeners, ready, changeDirectory } = vi.hoisted(() => ({
  listeners: new Map<string, (event: TerminalCWD) => void>(),
  ready: vi.fn(async () => {}),
  changeDirectory: vi.fn(async () => {}),
}))
vi.mock('../api', () => ({
  api: { startTerminal: async () => 'session', terminalReady: ready, closeTerminal: async () => {}, terminalChangeDirectory: changeDirectory },
  onEvent: (name: string, callback: (event: TerminalCWD) => void) => { listeners.set(name, callback); return () => listeners.delete(name) },
}))
vi.mock('@xterm/xterm', () => ({ Terminal: class {
  rows = 24; cols = 80
  loadAddon() {} open() {} focus() {} dispose() {} writeln() {}
  onData() { return { dispose() {} } }
} }))
vi.mock('@xterm/addon-fit', () => ({ FitAddon: class { fit() {} } }))
import TerminalPane from './TerminalPane'

afterEach(() => { cleanup(); listeners.clear(); ready.mockClear(); changeDirectory.mockReset(); changeDirectory.mockResolvedValue(undefined) })

it('shows a refused navigation outside the terminal instead of drawing over the live prompt', async () => {
  const { rerender } = render(<TerminalPane pane="left" path="/old" active={false} onCWD={() => {}} />)
  await waitFor(() => expect(ready).toHaveBeenCalled())
  act(() => listeners.get('terminal:cwd')!({ pane: 'left', session: 'session', path: '/old' }))
  changeDirectory.mockRejectedValueOnce(new Error('终端正在编辑输入或执行命令'))
  rerender(<TerminalPane pane="left" path="/new" active={false} onCWD={() => {}} />)
  const message = await screen.findByRole('status')
  expect(message.textContent).toContain('终端正在编辑输入或执行命令')
  expect(message.closest('.terminal-host')).toBeNull()
})

it.each(['ready shell', 'slow login'])('reconciles an unchanged fresh prompt after navigation was refused during %s', async (startup) => {
  const onCWD = vi.fn(), onSyncFailure = vi.fn()
  const { rerender } = render(<TerminalPane pane="left" path="/old" active={false} onCWD={onCWD} onSyncFailure={onSyncFailure} />)
  await waitFor(() => expect(ready).toHaveBeenCalled())
  const cwd = (sequence: number) => act(() => listeners.get('terminal:cwd')!({ pane: 'left', session: 'session', path: '/old', sequence }))
  if (startup === 'ready shell') cwd(1)
  onCWD.mockClear()
  changeDirectory.mockRejectedValueOnce(new Error('终端正在编辑输入或执行命令'))
  rerender(<TerminalPane pane="left" path="/new" active={false} onCWD={onCWD} onSyncFailure={onSyncFailure} />)
  if (startup === 'slow login') cwd(1)
  await screen.findByRole('status')
  expect(onSyncFailure).toHaveBeenCalledTimes(1)
  cwd(1) // A duplicate sequence is not the promised fresh shell prompt.
  expect(onCWD).not.toHaveBeenCalled()
  cwd(2)
  expect(onCWD, 'FRESH_PROMPT_RESTORES_CWD').toHaveBeenCalledExactlyOnceWith('/old', 0)
  rerender(<TerminalPane pane="left" path="/old" active={false} onCWD={onCWD} onSyncFailure={onSyncFailure} />)
  expect(changeDirectory).toHaveBeenCalledExactlyOnceWith('session', '/new')
})

it.each(['pending', 'acknowledged'])('ignores an old refused navigation when the newer navigation is %s', async (state) => {
  const onCWD = vi.fn(), onSyncFailure = vi.fn()
  let rejectOld!: (reason: Error) => void
  changeDirectory.mockReturnValueOnce(new Promise<void>((_resolve, reject) => { rejectOld = reject }))
  const { rerender } = render(<TerminalPane pane="left" path="/old" active={false} onCWD={onCWD} onSyncFailure={onSyncFailure} />)
  await waitFor(() => expect(ready).toHaveBeenCalled())
  const cwd = (path: string, sequence: number) => act(() => listeners.get('terminal:cwd')!({ pane: 'left', session: 'session', path, sequence }))
  cwd('/old', 1)
  onCWD.mockClear()
  rerender(<TerminalPane pane="left" path="/obsolete" active={false} onCWD={onCWD} onSyncFailure={onSyncFailure} />)
  await waitFor(() => expect(changeDirectory).toHaveBeenCalledWith('session', '/obsolete'))
  rerender(<TerminalPane pane="left" path="/new" active={false} onCWD={onCWD} onSyncFailure={onSyncFailure} />)
  await waitFor(() => expect(changeDirectory).toHaveBeenCalledWith('session', '/new'))
  if (state === 'acknowledged') cwd('/new', 2)
  await act(async () => { rejectOld(new Error('old request refused')); await Promise.resolve() })
  expect(onSyncFailure, 'OBSOLETE_REFUSAL_CLEARED_NAVIGATION').not.toHaveBeenCalled()
  expect(screen.queryByRole('status')).toBeNull()
  if (state === 'pending') {
    cwd('/old', 2)
    expect(onCWD).not.toHaveBeenCalled()
    cwd('/new', 3)
  }
  expect(onCWD).toHaveBeenCalledExactlyOnceWith('/new')
})

it('reconciles a resumed prompt delivered before the navigation refusal response', async () => {
  const onCWD = vi.fn(), onSyncFailure = vi.fn()
  let reject!: (reason: Error) => void
  changeDirectory.mockReturnValueOnce(new Promise<void>((_resolve, rejectRequest) => { reject = rejectRequest }))
  const { rerender } = render(<TerminalPane pane="left" path="/old" active={false} onCWD={onCWD} onSyncFailure={onSyncFailure} />)
  await waitFor(() => expect(ready).toHaveBeenCalled())
  const cwd = (sequence: number) => act(() => listeners.get('terminal:cwd')!({ pane: 'left', session: 'session', path: '/old', sequence }))
  cwd(1)
  onCWD.mockClear()
  rerender(<TerminalPane pane="left" path="/new" active={false} onCWD={onCWD} onSyncFailure={onSyncFailure} />)
  await waitFor(() => expect(changeDirectory).toHaveBeenCalledWith('session', '/new'))
  cwd(2)
  expect(onCWD).not.toHaveBeenCalled()
  await act(async () => { reject(new Error('navigation refused')); await Promise.resolve() })
  expect(onSyncFailure).toHaveBeenCalledTimes(1)
  expect(onCWD, 'EARLY_PROMPT_RESTORES_CWD').toHaveBeenCalledExactlyOnceWith('/old', 0)
})

it('ignores delayed duplicate cwd prompts without losing genuine shell navigation or command refresh', async () => {
  const onCWD = vi.fn()
  const { rerender } = render(<TerminalPane pane="left" path="/old" active={false} onCWD={onCWD} />)
  await waitFor(() => expect(ready).toHaveBeenCalled())
  const cwd = (path: string) => act(() => listeners.get('terminal:cwd')!({ pane: 'left', session: 'session', path }))
  cwd('/old')
  expect(onCWD).toHaveBeenCalledWith('/old')
  onCWD.mockClear()
  rerender(<TerminalPane pane="left" path="/new" active={false} onCWD={onCWD} />)
  await waitFor(() => expect(changeDirectory).toHaveBeenCalledWith('session', '/new'))
  cwd('/old')
  expect(onCWD).not.toHaveBeenCalled()
  cwd('/new')
  expect(onCWD).toHaveBeenLastCalledWith('/new')
  cwd('/new')
  expect(onCWD).toHaveBeenCalledTimes(2)
  cwd('/old')
  expect(onCWD).toHaveBeenLastCalledWith('/old')
  expect(changeDirectory).toHaveBeenCalledTimes(1)
})

it('ignores reordered native cwd events after a newer acknowledgement', async () => {
  const onCWD = vi.fn()
  render(<TerminalPane pane="left" path="/new" active={false} onCWD={onCWD} />)
  await waitFor(() => expect(ready).toHaveBeenCalled())
  act(() => listeners.get('terminal:cwd')!({pane: 'left', session: 'session', path: '/new', sequence: 2}))
  act(() => listeners.get('terminal:cwd')!({pane: 'left', session: 'session', path: '/old', sequence: 1}))
  expect(onCWD).toHaveBeenCalledTimes(1)
  expect(onCWD).toHaveBeenCalledWith('/new')
})
