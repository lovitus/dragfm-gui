import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import App from './App'
import type { Challenge } from './types'

const listeners = new Map<string, (...args: unknown[]) => void>()
const resolve = vi.fn<(...args: unknown[]) => Promise<void>>()
const first: Challenge = { id: 'first', kind: 'confirm-host-key', title: 'First connection', message: 'Fingerprint of the first fixture', secret: false, allowSave: false }
const second: Challenge = { id: 'second', kind: 'password', title: 'Second connection', message: 'Password of the second fixture', secret: true, allowSave: true }
const emit = (event: string, payload: unknown) => act(() => { listeners.get(event)?.(payload) })

beforeEach(() => {
  resolve.mockReset()
  resolve.mockResolvedValue(undefined)
  window.go = { webgui: { App: {
    VaultStatus: async () => ({ exists: true, hint: 'Fixture hint', unlocked: false }),
    ResolveChallenge: resolve,
  } } }
  window.runtime = { EventsOn: (name, callback) => { listeners.set(name, callback); return () => { listeners.delete(name) } } }
})
afterEach(() => { cleanup(); listeners.clear(); delete window.go; delete window.runtime })

it('dismisses only the cancelled connection challenge and keeps the next prompt usable', async () => {
  render(<App />)
  await screen.findByText('Fixture hint')
  emit('challenge', first)
  emit('challenge', second)
  expect(await screen.findByRole('heading', { name: first.title })).toBeInTheDocument()
  emit('challenge:closed', { id: first.id })
  await waitFor(() => expect(screen.queryByRole('heading', { name: first.title }), 'cancelled challenge remains actionable').not.toBeInTheDocument())
  expect(screen.getByRole('heading', { name: second.title })).toBeInTheDocument()
  expect(screen.getByLabelText('认证密码')).toHaveValue('')
  expect(screen.getByRole('button', { name: '继续' })).not.toBeDisabled()
  emit('challenge:closed', { id: first.id })
  expect(screen.getByRole('heading', { name: second.title })).toBeInTheDocument()
  emit('challenge', first) // The emit that raced its own cancellation arrives late.
  emit('challenge:closed', { id: second.id })
  expect(screen.queryByRole('dialog'), 'cancelled challenge remains actionable').not.toBeInTheDocument()
  emit('locked', {})
  emit('challenge', second) // Lock must not erase withdrawal knowledge.
  expect(screen.queryByRole('dialog'), 'cancelled challenge remains actionable').not.toBeInTheDocument()
})

it('does not attach a late cancelled challenge error to a different active confirmation', async () => {
  let reject!: (reason: Error) => void
  resolve.mockReturnValueOnce(new Promise<void>((_done, fail) => { reject = fail }))
  render(<App />)
  await screen.findByText('Fixture hint')
  emit('challenge', first)
  fireEvent.click(await screen.findByRole('button', { name: '继续' }))
  expect(screen.getByRole('button', { name: '继续' })).toBeDisabled()
  emit('challenge', second)
  emit('challenge:closed', { id: first.id })
  await screen.findByRole('heading', { name: second.title })
  fireEvent.change(screen.getByLabelText('认证密码'), { target: { value: 'disposable-input' } })
  await act(async () => { reject(new Error('old cancelled response')); await Promise.resolve() })
  expect(screen.queryByRole('alert'), 'obsolete challenge error contaminated the current prompt').not.toBeInTheDocument()
  expect(screen.getByLabelText('认证密码')).toHaveValue('disposable-input')
  expect(screen.getByRole('button', { name: '继续' })).not.toBeDisabled()
})
