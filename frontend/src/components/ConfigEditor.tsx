import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { Compartment, EditorState } from '@codemirror/state'
import { Decoration, type DecorationSet, EditorView, ViewPlugin, type ViewUpdate, WidgetType, drawSelection, dropCursor, highlightActiveLine, highlightActiveLineGutter, highlightSpecialChars, keymap, lineNumbers, rectangularSelection } from '@codemirror/view'
import { defaultKeymap, history, historyKeymap } from '@codemirror/commands'
import { api } from '../api'
import type { Bootstrap, ConfigTexts } from '../types'
import Icon from './Icon'
import Modal from './Modal'
import ConnectionsPanel from './ConnectionsPanel'

class MaskWidget extends WidgetType {
  toDOM(): HTMLElement {
    const span = document.createElement('span')
    span.className = 'secret-mask'
    span.textContent = '••••••'
    span.title = '密码已隐藏；点击右上角“显示密码”查看'
    return span
  }
}

export type SecretRange = { from: number; to: number }

export function secretRanges(document: string): SecretRange[] {
  const ranges: SecretRange[] = []
  let maskMetadataValue = false
  let section = '', metadata = false
  let offset = 0
  for (const text of document.split('\n')) {
    const trimmed = text.trim()
    if (trimmed.startsWith('###')) {
      const field = trimmed.slice(3).trim()
      metadata = true
      maskMetadataValue = field === 'sudo密码' || field === 'root密码' || field === '口令' || field === '待核对旧密码'
      offset += text.length + 1
      continue
    }
    // Match ParseMarkdown: only the three exact section names and ## entries
    // end a field. A single leading # can be part of the value itself.
    const sectionHeader = trimmed === '#主机' || trimmed === '#私钥' || trimmed === '#socks池'
    if (sectionHeader || trimmed.startsWith('##')) {
      if (sectionHeader) section = trimmed
      metadata = false
      maskMetadataValue = false
      offset += text.length + 1
      continue
    }
    if (maskMetadataValue && trimmed !== '') {
      const leading = text.length - text.trimStart().length
      const trailing = text.trimEnd().length
      // metadataValue joins every body line. Keep each replacement inline
      // so CodeMirror retains physical line numbers and editable newlines.
      ranges.push({ from: offset + leading, to: offset + trailing })
    } else if (section === '#socks池' && !metadata) {
      // Shorthand passwords may contain literal @, %, # and colons. The
      // final @ separates the address. SSH token quoting does not apply here.
      const leading = text.length - text.trimStart().length
      const start = text.startsWith('socks5://', leading) ? leading + 'socks5://'.length : leading
      const colon = text.indexOf(':', start)
      const at = text.lastIndexOf('@')
      const address = text.slice(at >= 0 ? at + 1 : start).trim()
      // A complete host:port without authentication is not a password. Until
      // an address is complete, hide the ambiguous credential suffix rather
      // than exposing it when the user removes or edits the @address.
      const hostPort = /^(?:\[[^\]\s/?#@]+\]|[^:\s/?#@]+):([0-9]+)$/u.exec(address)
      const completeAddress = hostPort !== null && Number(hostPort[1]) >= 1 && Number(hostPort[1]) <= 65535
      const end = completeAddress ? at : text.length
      if (colon >= 0 && end > colon + 1) ranges.push({ from: offset + colon + 1, to: offset + end })
    } else {
      // Match FlySSH's argument boundaries and its last unquoted/unescaped @.
      // An earlier @ (including \@) is part of the password, not its end.
      let start = 0, colon = -1, at = -1, quote = '', escaped = false, keySlot = false
      for (let index = 0; index <= text.length; index++) {
        const char = text[index]
        if (index === text.length || (!quote && !escaped && /\s/u.test(char))) {
          const argument = text.slice(start, index)
          if (argument) {
            if (keySlot) keySlot = false
            else if (argument === '--keys') keySlot = true
            else if (!argument.startsWith('-') && colon >= start) {
              // A draft route may not have its address separator yet. Keep
              // its password hidden, including unclosed quotes/escapes, but
              // never treat the port after user@host as a password.
              // Retain complete-token masks even while a section heading is
              // being edited. Only the conservative draft fallback belongs
              // to a host's primary field, not a private key or metadata.
              const draft = section === '#主机' && !metadata && (at < 0 || at > colon) && (at < 0 || quote !== '' || escaped)
              const end = draft ? index : at
              if (end > colon + 1) ranges.push({ from: offset + colon + 1, to: offset + end })
            }
          }
          start = index + 1; colon = -1; at = -1
          continue
        }
        if (escaped) { escaped = false; continue }
        if (char === '\\') { escaped = true; continue }
        if (quote) { if (char === quote) quote = ''; continue }
        if (char === '"' || char === "'") { quote = char; continue }
        if (char === ':' && colon < 0) colon = index
        if (char === '@') at = index
      }
    }
    offset += text.length + 1
  }
  return ranges
}

function secretMasks(view: EditorView): DecorationSet {
  return Decoration.set(secretRanges(view.state.doc.toString()).map(({ from, to }) => Decoration.replace({ widget: new MaskWidget() }).range(from, to)), true)
}

const secretMaskPlugin = ViewPlugin.fromClass(class {
  decorations: DecorationSet
  constructor(view: EditorView) { this.decorations = secretMasks(view) }
  update(update: ViewUpdate) { if (update.docChanged) this.decorations = secretMasks(update.view) }
}, { decorations: (plugin) => plugin.decorations })

function CodeEditor({ editor, value, onChange, revealSecrets, readOnly }: {
  editor: RefObject<EditorView | null>
  value: string
  onChange: (value: string) => void
  revealSecrets: boolean
  readOnly: boolean
}) {
  const host = useRef<HTMLDivElement>(null)
  const editing = useRef(new Compartment())
  const masking = useRef(new Compartment())
  const change = useRef(onChange)
  change.current = onChange
  useEffect(() => {
    if (!host.current) return
    const view = new EditorView({
      parent: host.current,
      state: EditorState.create({
        doc: value,
        extensions: [
          lineNumbers(), highlightActiveLineGutter(), highlightSpecialChars(), history(), drawSelection(), dropCursor(), rectangularSelection(), highlightActiveLine(),
          keymap.of([...defaultKeymap, ...historyKeymap]),
          editing.current.of(EditorState.readOnly.of(readOnly)),
          masking.current.of(revealSecrets ? [] : secretMaskPlugin),
          EditorView.updateListener.of((update) => { if (update.docChanged) change.current(update.state.doc.toString()) }),
          EditorView.theme({
            '&': { height: '100%', fontSize: '12px', backgroundColor: 'var(--editor-bg)', color: 'var(--text)' },
            '.cm-scroller': { overflow: 'auto', fontFamily: 'var(--mono)', lineHeight: '1.55' },
            '.cm-content': { minWidth: 'max-content', padding: '10px 0', caretColor: 'var(--accent)' },
            '.cm-line': { padding: '0 14px' },
            '.cm-gutters': { backgroundColor: 'var(--editor-gutter)', color: 'var(--muted)', borderRight: '1px solid var(--border)' },
            '.cm-activeLine, .cm-activeLineGutter': { backgroundColor: 'var(--active-line)' },
            '.cm-selectionBackground, &.cm-focused .cm-selectionBackground': { backgroundColor: 'var(--selection) !important' },
          }, { dark: false }),
          EditorView.contentAttributes.of({ 'aria-label': 'Markdown 连接与私钥配置', spellcheck: 'false' }),
        ],
      }),
    })
    editor.current = view
    return () => { editor.current = null; view.destroy() }
    // Initial value is loaded once; subsequent edits belong to CodeMirror.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  // Change only the decorations. Recreating the editor would lose both
  // the user's selection and the undo stack for the current draft.
  useLayoutEffect(() => {
    editor.current?.dispatch({ effects: masking.current.reconfigure(revealSecrets ? [] : secretMaskPlugin) })
  }, [revealSecrets])
  useLayoutEffect(() => {
    editor.current?.dispatch({ effects: editing.current.reconfigure(EditorState.readOnly.of(readOnly)) })
  }, [readOnly])
  return <div className="code-editor" ref={host} />
}

export default function ConfigEditor({ onClose, onSaved }: { onClose: () => void; onSaved: (bootstrap: Bootstrap, close?: boolean) => void }) {
  const [texts, setTexts] = useState<ConfigTexts | null>(null)
  const [savedText, setSavedText] = useState('')
  const [editorRevision, setEditorRevision] = useState(0)
  const [tab, setTab] = useState<'markdown' | 'connections'>('markdown')
  const [openedConnections, setOpenedConnections] = useState(false)
  const [discard, setDiscard] = useState<'reload' | 'close' | null>(null)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [revealSecrets, setRevealSecrets] = useState(false)
  const editor = useRef<EditorView | null>(null)
  const draft = useRef<ConfigTexts | null>(null)
  const saved = useRef('')
  const edits = useRef(0)
  const loadID = useRef(0)
  const alive = useRef(true)
  const reload = async (discardDraft = false) => {
    if (!discardDraft && draft.current && draft.current.markdown !== saved.current) {
      setError('已保存配置发生变化；当前草稿已保留。请复制需要的修改，再重新载入并合并。')
      return
    }
    const request = ++loadID.current, before = edits.current
    let next: ConfigTexts
    try { next = await api.getConfigTexts() }
    catch (reason) {
      if (alive.current && request === loadID.current) setError(String(reason))
      return
    }
    if (!alive.current || request !== loadID.current) return
    if (before !== edits.current) {
      setError('载入期间有新的文本修改，已保留草稿。需要丢弃时请再次确认重新载入。')
      return
    }
    draft.current = next; saved.current = next.markdown
    setTexts(next); setSavedText(next.markdown); setEditorRevision((value) => value + 1); setDiscard(null); setError('')
  }
  useEffect(() => {
    alive.current = true
    void reload()
    return () => { alive.current = false; loadID.current++ }
  }, [])
  const dirty = texts !== null && texts.markdown !== savedText
  const save = async () => {
    if (!texts || saving) return
    ++loadID.current
    setSaving(true); setDiscard(null); setError('')
    try {
      const next = await (texts.revision ? api.saveConfigTexts(texts.markdown, texts.revision) : api.saveConfigTexts(texts.markdown))
      if (alive.current) onSaved(next)
    } catch (reason) {
      if (alive.current) setError(String(reason))
    } finally {
      if (alive.current) setSaving(false)
    }
  }
  const requestClose = () => {
    if (saving) {
      setError('配置正在验证和保存，请等待结果后再关闭。')
      return
    }
    if (dirty) {
      setDiscard('close')
      return
    }
    onClose()
  }
  const confirmDiscard = () => {
    if (!discard || saving) return
    setDiscard(null)
    if (discard === 'close') onClose()
    else void reload(true)
  }
  const keepEditing = () => {
    const view = editor.current
    setDiscard(null)
    setTab('markdown')
    // The confirmation may be on the connections tab. Focus only once the
    // original text pane is visible and never steal focus after a reload.
    requestAnimationFrame(() => {
      if (view && editor.current === view && !view.dom.closest('[hidden]')) view.focus()
    })
  }
  return (
    <Modal title="Markdown 配置" onClose={requestClose} width={1180}>
      <nav className="config-tabs" aria-label="配置页面">
        <button type="button" aria-pressed={tab === 'markdown'} onClick={() => setTab('markdown')}>文本配置{dirty ? ' · 未保存' : ''}</button>
        <button type="button" aria-pressed={tab === 'connections'} onClick={() => { setOpenedConnections(true); setTab('connections') }}>连接、池与缓存</button>
        <button type="button" disabled={saving} onClick={() => dirty ? setDiscard('reload') : void reload()}>重新载入已保存配置</button>
      </nav>
      {discard && <div className="config-discard" role="alert">
        <span>{discard === 'close' ? '关闭会丢弃当前未保存的文本修改。' : '重新载入会丢弃当前未保存的文本修改。'}</span>
        <button type="button" className="secondary-button" onClick={keepEditing}>{discard === 'close' ? '继续编辑' : '保留草稿'}</button>
        <button type="button" className="danger-button" onClick={confirmDiscard}>{discard === 'close' ? '丢弃草稿并关闭' : '丢弃草稿并载入'}</button>
      </div>}
      <div className="config-tab-content" hidden={tab !== 'markdown'}>
      <div className="config-security-bar"><span>私钥正文保持可见；SSH、SOCKS、sudo、root 和私钥口令默认遮罩。</span><button type="button" className="secondary-button" onClick={() => setRevealSecrets((shown) => !shown)}>{revealSecrets ? '隐藏密码' : '显示密码'}</button></div>
      <div className="config-markdown-layout">
        <div className="config-content">
          {!texts && !error && <div className="empty-state">正在解密配置…</div>}
          {texts && <CodeEditor key={editorRevision} editor={editor} value={texts.markdown} revealSecrets={revealSecrets} readOnly={saving} onChange={(markdown) => {
            edits.current++
            setDiscard(null)
            if (draft.current) draft.current = { ...draft.current, markdown }
            setTexts(draft.current)
          }} />}
        </div>
        <aside className="config-reference">
          <strong>格式参考</strong>
          <p><code>##</code> 后面是名称，下一行是内容。不要缩进，不需要空行。</p>
          <pre>{`#主机
##主机名1
uhome:"EXAMPLE_PASSWORD_1"@192.0.2.10:41122,/bin/bash
##主机名2
uhome:"EXAMPLE_PASSWORD_2"@192.0.2.20:41122  uhome:"EXAMPLE_PASSWORD_3"@198.51.100.30:41122   uhome@203.0.113.40:41122 --keys ",,keyname1" ,/bin/zsh
##主机名3我不写shell你用登录默认的
user:EXAMPLE_PASSWORD_4@192.0.2.50:22
#私钥
##keyname1
abc...
#socks池
##socksname1
user1:EXAMPLE_PROXY_PASSWORD@192.0.2.60:1080`}</pre>
          <p>主机可写一跳或整条 FlySSH 多跳路由。末尾的 <code>,/bin/zsh</code> 是指定 Shell；省略时使用登录默认 Shell。<code>--keys</code> 引用本配置中同名私钥。</p>
          <p>SOCKS 简写的密码按字面输入，<code>% # @</code> 不需要编码。旧配置迁移后的 <code>socks5://</code> 前缀表示保留 URL 编码语义。</p>
          <p><code>###root私钥</code> 每行写一个本保险库的私钥名，仅用于最后一跳的高权账户；不填写 <code>###root用户</code> 时使用 root。可只配私钥、不配 root 密码。普通路由的 <code>--keys</code> 不会自动借给不同的 root 账户；前面的跳板凭据不变。</p>
          <p><code>###待核对旧密码</code> 仅保留旧版归属不可靠的密码，不参与连接。请显示密码、核对所属主机，将需要的密码写入正确的路由行，再删除这个字段；不要按旧下标自动分配。</p>
          <strong>可选字段</strong>
          <pre>{`##需要提权的主机
user@host:22
###sudo密码
sudo-password
###root用户
root
###root密码
root-password
###root私钥
keyname1
###默认socks
socksname1
###禁用
true
###允许跳板
false
##有口令的私钥
###口令
key-passphrase
###私钥
-----BEGIN OPENSSH PRIVATE KEY-----
...
-----END OPENSSH PRIVATE KEY-----`}</pre>
        </aside>
      </div>
      </div>
      <div className="config-tab-content" hidden={tab !== 'connections'}>{openedConnections && <ConnectionsPanel dirty={dirty || saving} revision={texts?.revision} onChanged={async (next) => { if (!alive.current) return; if (next) onSaved(next, false); await reload() }} />}</div>
      <footer className="modal-footer">
        <div className={`save-status ${error ? 'error' : ''}`}>{error ? <><Icon name="alert" />{error}</> : '保存后自动去掉空行，并验证主机、私钥引用和 SOCKS。'}</div>
        <button className="secondary-button" onClick={requestClose}>取消</button>
        <button className="primary-button" disabled={!texts || saving} onClick={save}>{saving ? '验证中…' : '验证并保存'}</button>
      </footer>
    </Modal>
  )
}
