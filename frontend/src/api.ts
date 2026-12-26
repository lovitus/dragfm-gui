import type {
  Bootstrap, Challenge, ConfigTexts, DirectoryListing, DropPreview, FileEntry, JobUpdate,
  PaneID, TerminalCWD, TerminalData, TransferRequest, VaultStatus, ConnectionOverview,
} from './types'

type EventMap = {
  'job:update': JobUpdate
  'terminal:data': TerminalData
  'terminal:cwd': TerminalCWD
  challenge: Challenge
  'challenge:closed': { id: string }
  locked: Record<string, never>
}

// Never substitute simulated files or successful operations for a broken
// desktop bridge. Component tests inject mocks explicitly via their test runner.
async function invoke<T>(name: string, ...args: unknown[]): Promise<T> {
  const method = window.go?.webgui?.App?.[name]
  if (typeof method !== 'function') throw new Error(`Wails method ${name} is unavailable; no operation was performed`)
  return method(...args) as Promise<T>
}

export function onEvent<K extends keyof EventMap>(name: K, callback: (payload: EventMap[K]) => void): () => void {
  if (!window.runtime?.EventsOn) return () => {}
  const cancel = window.runtime.EventsOn(name, (...args) => callback(args[0] as EventMap[K]))
  return typeof cancel === 'function' ? cancel : () => window.runtime?.EventsOff?.(name)
}

export const api = {
  vaultStatus: (): Promise<VaultStatus> => invoke('VaultStatus'),
  unlock: (password: string): Promise<Bootstrap> => invoke('Unlock', password),
  createVault: (hint: string, password: string, confirm: string): Promise<Bootstrap> => invoke('CreateVault', hint, password, confirm),
  bootstrap: (): Promise<Bootstrap> => invoke('Bootstrap'),
  jobSnapshot: (): Promise<JobUpdate[]> => invoke('JobSnapshot'),
  list: (pane: PaneID, endpoint: string, path: string, revision: number): Promise<DirectoryListing> => invoke('List', pane, endpoint, path, revision),
  changeEndpoint: (pane: PaneID, endpoint: string, peer: string, revision: number): Promise<DirectoryListing> => invoke('ChangeEndpoint', pane, endpoint, peer, revision),
  prepareDrop: (sourcePane: PaneID, sourcePath: string, destinationPane: PaneID, destinationDirectory: string, sourceConnectionID: number, destinationConnectionID: number): Promise<DropPreview> => invoke('PrepareDrop', sourcePane, sourcePath, destinationPane, destinationDirectory, sourceConnectionID, destinationConnectionID),
  queueTransfer: (request: TransferRequest): Promise<string> => invoke('QueueTransfer', request),
  prepareDelete: (pane: PaneID, entry: FileEntry, connectionID: number): Promise<string> => invoke('PrepareDelete', pane, entry, connectionID),
  queueDelete: (pane: PaneID, path: string, recursive: boolean, connectionID: number, version: string): Promise<string> => invoke('QueueDelete', pane, path, recursive, connectionID, version),
  queueHash: (pane: PaneID, path: string, connectionID: number): Promise<string> => invoke('QueueHash', pane, path, connectionID),
  queueCommand: (target: string, command: string, connectionID: number, directory: string): Promise<string> => invoke('QueueCommand', target, command, connectionID, directory),
  cancelJob: (id: string): Promise<void> => invoke('CancelJob', id),
  startTerminal: (pane: PaneID, path: string, rows: number, columns: number, connectionID: number): Promise<string> => invoke('StartTerminal', pane, path, rows, columns, connectionID),
  terminalReady: (session: string): Promise<void> => invoke('TerminalReady', session),
  terminalInput: (session: string, data: string): Promise<void> => invoke('TerminalInput', session, data),
  terminalResize: (session: string, rows: number, columns: number): Promise<void> => invoke('TerminalResize', session, rows, columns),
  terminalChangeDirectory: (session: string, path: string): Promise<void> => invoke('TerminalChangeDirectory', session, path),
  closeTerminal: (session: string): Promise<void> => invoke('CloseTerminal', session),
  getConfigTexts: (): Promise<ConfigTexts> => invoke('GetConfigTexts'),
  saveConfigTexts: (markdown: string, revision?: string): Promise<Bootstrap> => revision ? invoke('SaveConfigTextsAtRevision', markdown, revision) : invoke('SaveConfigTexts', markdown),
  connectionOverview: (): Promise<ConnectionOverview> => invoke('GetConnectionOverview'),
  setConnectionPolicy: (kind: 'ssh' | 'socks', id: string, disabled: boolean, relayAllowed: boolean, revision: string): Promise<Bootstrap> => invoke('SetConnectionPolicy', kind, id, disabled, relayAllowed, revision),
  clearRelayCache: (left: string, right: string, revision: string): Promise<ConnectionOverview> => invoke('ClearRelayCache', left, right, revision),
  queueConnectionTest: (kind: 'ssh' | 'socks', id: string, targetID: string, revision: string): Promise<string> => invoke('QueueConnectionTest', { kind, id, targetID, revision }),
  setTheme: (theme: Bootstrap['theme']): Promise<void> => invoke('SetTheme', theme),
  resolveChallenge: (id: string, accepted: boolean, value: string, save: boolean): Promise<void> => invoke('ResolveChallenge', id, accepted, value, save),
  skipChallenge: (id: string): Promise<void> => invoke('SkipChallenge', id),
  lock: (): Promise<void> => invoke('Lock'),
}
