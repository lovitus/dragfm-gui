import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { EditorView } from '@codemirror/view'
import { undo } from '@codemirror/commands'
import type { JobUpdate } from '../types'

const backend = vi.hoisted(() => ({
  saveConfigTexts: vi.fn(async () => ({})), getConfigTexts: vi.fn(), connectionOverview: vi.fn(),
  setConnectionPolicy: vi.fn(), clearRelayCache: vi.fn(), queueConnectionTest: vi.fn(), jobSnapshot: vi.fn(),
  onEvent: vi.fn(), cancelJob: vi.fn(),
}))
const markdown = '#主机\n##test\nuser:secret@host:22\n#私钥\n#socks池\n'
vi.mock('../api', () => ({ api: backend, onEvent: backend.onEvent }))
import ConfigEditor from './ConfigEditor'

describe('configuration draft lifetime', () => {
  afterEach(cleanup)
  beforeEach(() => {
    vi.resetAllMocks()
    backend.getConfigTexts.mockResolvedValue({ markdown })
    backend.saveConfigTexts.mockResolvedValue({})
    backend.onEvent.mockReturnValue(() => {})
    backend.connectionOverview.mockResolvedValue({ revision: 'initial', hosts: [{ id: 'test', name: 'test', disabled: false, relayAllowed: true, relayReady: false, lastSuccess: '', lastRTT: 0 }], socks: [], relays: [] })
  })
  it('does not erase the Markdown draft when showing/hiding passwords', async () => {
    render(<ConfigEditor onClose={() => {}} onSaved={() => {}} />)
    await waitFor(() => expect(document.querySelector('.cm-content')).not.toBeNull())
    fireEvent.click(screen.getByText('显示密码'))
    fireEvent.click(screen.getByText('隐藏密码'))
    fireEvent.click(screen.getByText('验证并保存'))
    await waitFor(() => expect(backend.saveConfigTexts).toHaveBeenCalledWith(markdown))
  })

  it.each([
    { kind: 'SSH', initial: '#主机\n##test\nuser:draft-secret@host:22\n#私钥\n#socks池\n', address: '@host:22' },
    { kind: 'SOCKS', initial: '#主机\n#私钥\n#socks池\n##pool\nuser:draft-secret@192.0.2.10:1080\n', address: '@192.0.2.10:1080' },
  ])('keeps a deleted $kind address from revealing the draft password', async ({ initial, address }) => {
    backend.getConfigTexts.mockResolvedValue({ markdown: initial })
    render(<ConfigEditor onClose={() => {}} onSaved={() => {}} />)
    await waitFor(() => expect(document.querySelector('.cm-content')).not.toBeNull())
    const editor = () => EditorView.findFromDOM(document.querySelector('.cm-editor') as HTMLElement)!
    const content = () => document.querySelector('.cm-content')!
    expect(content().querySelector('.secret-mask')).not.toBeNull()
    expect(content().textContent).not.toContain('draft-secret')
    const from = initial.indexOf(address)
    // Actual CodeMirror editing, not a mocked editor or secret-range result.
    act(() => editor().dispatch({ changes: { from, to: from + address.length } }))
    const draft = initial.replace(address, '')
    expect(editor().state.doc.toString()).toBe(draft)
    expect(content().textContent, 'DRAFT_PASSWORD_VISIBLE_WITH_REVEAL_OFF').not.toContain('draft-secret')
    expect(content().querySelector('.secret-mask')).not.toBeNull()
    fireEvent.click(screen.getByText('显示密码'))
    expect(content().textContent).toContain('draft-secret')
    expect(editor().state.doc.toString()).toBe(draft)
    fireEvent.click(screen.getByText('隐藏密码'))
    expect(content().textContent, 'DRAFT_PASSWORD_VISIBLE_WITH_REVEAL_OFF').not.toContain('draft-secret')
    expect(editor().state.doc.toString()).toBe(draft)
    act(() => editor().dispatch({ changes: { from, insert: address } }))
    expect(editor().state.doc.toString()).toBe(initial)
    expect(content().textContent).not.toContain('draft-secret')
    expect(content().textContent).toContain(address)
    fireEvent.click(screen.getByText('验证并保存'))
    await waitFor(() => expect(backend.saveConfigTexts).toHaveBeenCalledWith(initial))
  })

  it.each([
    { field: 'sudo密码', body: '#fixture-leading', marker: 'MASK_LEADING_HASH' },
    { field: 'root密码', body: 'fixture-first\n\nfixture-continuation', marker: 'MASK_CONTINUATION' },
    { field: '口令', body: 'fixture-phrase\n#fixture-tail', marker: 'MASK_KEY_PHRASE' },
  ])('masks all physical lines of $field until the next field', async ({ field, body, marker }) => {
    const entry = field === '口令' ? '#私钥\n##key' : '##host\nuser@192.0.2.10:22'
    const next = field === '口令' ? '###私钥\nvisible-key' : '###默认socks\nvisible-pool\n#私钥'
    const source = `#主机\n${entry}\n###${field}\n${body}\n${next}\n#socks池\n##visible-pool\n192.0.2.20:1080`
    backend.getConfigTexts.mockResolvedValue({ markdown: source })
    render(<ConfigEditor onClose={() => {}} onSaved={() => {}} />)
    await waitFor(() => expect(document.querySelector('.cm-content')).not.toBeNull())
    const content = document.querySelector<HTMLElement>('.cm-content')!
    const values = body.split('\n').filter(Boolean)
    const checkMasked = () => {
      expect(content.textContent, marker).not.toContain('fixture-')
      expect(content.querySelectorAll('.secret-mask')).toHaveLength(values.length)
      expect(content.textContent).toContain(next.split('\n')[1])
      expect(content.textContent).toContain('192.0.2.20:1080')
    }
    checkMasked()
    fireEvent.click(screen.getByText('显示密码'))
    for (const value of values) expect(content.textContent).toContain(value)
    fireEvent.click(screen.getByText('隐藏密码'))
    checkMasked()
    expect(EditorView.findFromDOM(content)!.state.doc.toString()).toBe(source)
  })

  it('preserves edits made while a connection policy save is in flight', async () => {
    let finish!: (value: object) => void
    backend.setConnectionPolicy.mockReturnValue(new Promise((resolve) => { finish = resolve }))
    render(<ConfigEditor onClose={() => {}} onSaved={() => {}} />)
    await waitFor(() => expect(document.querySelector('.cm-content')).not.toBeNull())
    fireEvent.click(screen.getByText('连接、池与缓存'))
    const row = await screen.findByRole('article', { name: 'test' })
    fireEvent.click(within(row).getByRole('checkbox', { name: '启用' }))
    fireEvent.click(screen.getByText('文本配置'))
    // Real CodeMirror document transaction. This checks draft lifetime, not
    // native typing; production WebView/OS input has a separate hosted gate.
    act(() => {
      const editor = EditorView.findFromDOM(document.querySelector('.cm-editor') as HTMLElement)!
      editor.dispatch({ changes: { from: editor.state.doc.length, insert: '##new-host\nuser@192.0.2.11:22\n' } })
    })
    await act(async () => { finish({}); await Promise.resolve() })
    expect(await screen.findByText(/当前草稿已保留/)).toBeVisible()
    expect(document.querySelector('.cm-content')?.textContent).toContain('new-host')
    expect(screen.getByText('文本配置 · 未保存')).toBeVisible()
    // Explicit discard still waits for confirmation and must never happen as
    // a side effect of the policy response.
    fireEvent.click(screen.getByText('重新载入已保存配置'))
    fireEvent.click(screen.getByText('保留草稿'))
    expect(document.querySelector('.cm-content')?.textContent).toContain('new-host')
  })

  it('does not close or lose an edited Markdown draft until discard is explicit', async () => {
    const onClose = vi.fn()
    render(<ConfigEditor onClose={onClose} onSaved={() => {}} />)
    await waitFor(() => expect(document.querySelector('.cm-content')).not.toBeNull())
    const editor = EditorView.findFromDOM(document.querySelector('.cm-editor') as HTMLElement)!
    act(() => editor.dispatch({ changes: { from: editor.state.doc.length, insert: '##draft-host\nuser@192.0.2.12:22\n' } }))

    fireEvent.click(screen.getByRole('button', { name: '取消' }))
    expect(onClose).not.toHaveBeenCalled()
    expect(await screen.findByRole('alert')).toHaveTextContent('未保存的文本修改')
    expect(document.querySelector('.cm-content')?.textContent).toContain('draft-host')

    fireEvent.click(screen.getByRole('button', { name: '继续编辑' }))
    expect(onClose).not.toHaveBeenCalled()
    expect(document.querySelector('.cm-content')?.textContent).toContain('draft-host')

    fireEvent.click(screen.getByRole('button', { name: '取消' }))
    fireEvent.click(screen.getByRole('button', { name: '丢弃草稿并关闭' }))
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('keeps the editor open while configuration saving is in flight', async () => {
    const onClose = vi.fn()
    let finish!: (value: object) => void
    backend.saveConfigTexts.mockReturnValue(new Promise((resolve) => { finish = resolve }))
    render(<ConfigEditor onClose={onClose} onSaved={() => {}} />)
    await waitFor(() => expect(document.querySelector('.cm-content')).not.toBeNull())

    fireEvent.click(screen.getByRole('button', { name: '验证并保存' }))
    await waitFor(() => expect(screen.getByRole('button', { name: '验证中…' })).toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: '取消' }))
    expect(onClose).not.toHaveBeenCalled()
    expect(await screen.findByText('配置正在验证和保存，请等待结果后再关闭。')).toBeVisible()

    await act(async () => { finish({}); await Promise.resolve() })
    expect(onClose).not.toHaveBeenCalled()
  })

  it('only confirms the most recent discard action', async () => {
    const onClose = vi.fn()
    render(<ConfigEditor onClose={onClose} onSaved={() => {}} />)
    await waitFor(() => expect(document.querySelector('.cm-content')).not.toBeNull())
    const editor = EditorView.findFromDOM(document.querySelector('.cm-editor') as HTMLElement)!
    act(() => editor.dispatch({ changes: { from: 0, insert: 'draft' } }))
    const close = screen.getByRole('button', { name: '关闭' })
    const reload = screen.getByRole('button', { name: '重新载入已保存配置' })
    fireEvent.click(close)
    expect(screen.getByText('丢弃草稿并关闭')).toBeVisible()
    fireEvent.click(reload)
    expect(screen.getAllByRole('alert'), 'DRAFT_COLLIDING_CONFIRMATIONS').toHaveLength(1)
    expect(screen.getByText('丢弃草稿并载入')).toBeVisible()
    fireEvent.click(close)
    expect(screen.getByRole('alert')).toHaveTextContent('丢弃草稿并关闭')
    fireEvent.click(screen.getByText('继续编辑'))
    expect(editor.state.doc.toString()).toBe('draft' + markdown)
    expect(onClose).not.toHaveBeenCalled()
  })

  it('withdraws a discard prompt when the draft changes again', async () => {
    render(<ConfigEditor onClose={() => {}} onSaved={() => {}} />)
    await waitFor(() => expect(document.querySelector('.cm-content')).not.toBeNull())
    const editor = EditorView.findFromDOM(document.querySelector('.cm-editor') as HTMLElement)!
    act(() => editor.dispatch({ changes: { from: 0, insert: 'a' } }))
    fireEvent.click(screen.getByText('取消'))
    expect(screen.getByText('丢弃草稿并关闭')).toBeVisible()
    act(() => editor.dispatch({ changes: { from: 1, insert: 'b' } }))
    expect(screen.queryByRole('alert'), 'DRAFT_STALE_DISCARD').toBeNull()
    expect(editor.state.doc.toString()).toBe('ab' + markdown)
  })

  it('keeps selection and undo history across password visibility changes', async () => {
    render(<ConfigEditor onClose={() => {}} onSaved={() => {}} />)
    await waitFor(() => expect(document.querySelector('.cm-content')).not.toBeNull())
    const current = () => EditorView.findFromDOM(document.querySelector('.cm-editor') as HTMLElement)!
    const start = markdown.indexOf('test')
    act(() => current().dispatch({ changes: { from: start, to: start + 4, insert: 'renamed' }, selection: { anchor: start, head: start + 7 } }))
    fireEvent.click(screen.getByText('显示密码'))
    fireEvent.click(screen.getByText('隐藏密码'))
    const editor = current()
    expect(editor.contentDOM.textContent).not.toContain('secret')
    const { from, to } = editor.state.selection.main
    const selected = editor.state.sliceDoc(from, to)
    let undone = false
    act(() => { undone = undo(editor) })
    expect({ selected, undone }, 'DRAFT_SELECTION_AND_UNDO').toEqual({ selected: 'renamed', undone: true })
    expect(editor.state.doc.toString()).toBe(markdown)
    expect(editor.contentDOM.textContent).not.toContain('secret')
    expect(screen.getByText('文本配置')).toBeVisible()
  })

  it('ignores a late save from an editor replaced during a lock', async () => {
    let finish!: (value: object) => void
    backend.saveConfigTexts.mockReturnValue(new Promise(resolve => { finish = resolve }))
    const saved = vi.fn()
    const first = render(<ConfigEditor onClose={() => {}} onSaved={saved} />)
    await waitFor(() => expect(document.querySelector('.cm-content')).not.toBeNull())
    fireEvent.click(screen.getByText('验证并保存'))
    expect(screen.getByText('验证中…')).toBeDisabled()
    first.unmount()
    render(<ConfigEditor onClose={() => {}} onSaved={saved} />)
    await waitFor(() => expect(document.querySelector('.cm-content')).not.toBeNull())
    await act(async () => { finish({}); await Promise.resolve() })
    expect(saved, 'DRAFT_STALE_SAVE').not.toHaveBeenCalled()
  })

  it('distinguishes login eligibility from pair-specific route reuse', async () => {
    const host = { disabled: false, relayAllowed: true, relayReady: false, lastSuccess: '', lastRTT: 0 }
    backend.connectionOverview.mockResolvedValue({
      revision: 'initial', socks: [], relays: [],
      hosts: [
        { ...host, id: 'a', name: 'saved' },
        { ...host, id: 'b', name: 'signed-in', relayReady: true },
        { ...host, id: 'c', name: 'remembered', relayCached: true },
        { ...host, id: 'd', name: 'both', relayCached: true, relayReady: true },
        { ...host, id: 'e', name: 'disabled', disabled: true },
      ],
    })
    render(<ConfigEditor onClose={() => {}} onSaved={() => {}} />)
    fireEvent.click(screen.getByText('连接、池与缓存'))
    const saved = await screen.findByRole('article', { name: 'saved' })
    expect(saved, 'UNVERIFIED_RELAY_LABEL').toHaveTextContent('暂不作为跳板')
    expect(screen.getByRole('article', { name: 'signed-in' })).toHaveTextContent('本次已登录，可作为跳板候选')
    expect(screen.getByRole('article', { name: 'remembered' })).toHaveTextContent('仅对已缓存的主机对优先复用')
    expect(screen.getByRole('article', { name: 'both' })).toHaveTextContent('本次已登录 · 已缓存路线按主机对优先复用')
    expect(screen.getByRole('article', { name: 'disabled' })).toHaveTextContent('已停用')
    expect(backend.queueConnectionTest).not.toHaveBeenCalled()
  })

  it('distinguishes an endpoint-only session without changing the saved policy', async () => {
    backend.connectionOverview.mockResolvedValue({
      revision: 'initial', socks: [], relays: [],
      hosts: [{ id: 'local-only', name: 'endpoint', disabled: false, relayAllowed: false, relayReady: false, lastSuccess: '', lastRTT: 0 }],
    })
    render(<ConfigEditor onClose={() => {}} onSaved={() => {}} />)
    fireEvent.click(screen.getByText('连接、池与缓存'))
    const row = await screen.findByRole('article', { name: 'endpoint' })
    expect(row, 'ENDPOINT_ONLY_LABEL').toHaveTextContent('仅端点，不用作跳板')
    expect(row).not.toHaveTextContent('候选路由')
    expect(within(row).getByRole('checkbox', { name: '启用' })).toBeChecked()
    expect(backend.setConnectionPolicy).not.toHaveBeenCalled()
    expect(backend.queueConnectionTest).not.toHaveBeenCalled()
  })

  it('keeps the selected test successful when its older running snapshot arrives later', async () => {
    let snapshot!: (jobs: JobUpdate[]) => void
    let publish!: (job: JobUpdate) => void
    backend.onEvent.mockImplementation((_name, callback) => { publish = callback; return () => {} })
    backend.queueConnectionTest.mockResolvedValue('selected-test')
    backend.jobSnapshot.mockReturnValue(new Promise((resolve) => { snapshot = resolve }))
    render(<ConfigEditor onClose={() => {}} onSaved={() => {}} />)
    fireEvent.click(screen.getByText('连接、池与缓存'))
    const row = await screen.findByRole('article', { name: 'test' })
    fireEvent.click(within(row).getByRole('button', { name: '仅测试此会话' }))
    // Admission returns an ID before the read snapshot is released.
    await act(async () => { await Promise.resolve() })
    const job: JobUpdate = { id: 'selected-test', revision: 9, state: 'succeeded', description: 'Selected route', message: '完成当前路由登录', progress: 1, progressKnown: true, indeterminate: false }
    act(() => publish(job))
    expect(within(row).getByRole('status')).toHaveTextContent('成功')
    await act(async () => { snapshot([{ ...job, revision: 7, state: 'running', message: 'older running snapshot' }]); await Promise.resolve() })
    expect(within(row).getByRole('status')).toHaveTextContent('成功 · 完成当前路由登录')
    expect(within(row).getByRole('button', { name: '仅测试此会话' })).toBeEnabled()
  })
})
