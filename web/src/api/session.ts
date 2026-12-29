import { create } from 'zustand'
import type { AuthState } from '../gen/tgtweaks/v1/protocol_pb'
import { ApiError, socket, type Link, type Reply } from './socket'

type State = {
  link: Link
  /** undefined until the first frame arrives */
  auth?: AuthState
  /** bumps when an authorized connection opens, so services can resync */
  epoch: number
}

export const useSession = create<State>(() => ({ link: 'connecting', epoch: 0 }))

type Listener = (p: Reply) => void
const listeners = new Set<Listener>()
/** Services subscribe to their own push events here. */
export function onPush(fn: Listener) {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}

export function startSession() {
  socket.onLink = (link) => useSession.setState({ link })
  socket.onPush = (p) => {
    if (p.case !== 'authState') return listeners.forEach((fn) => fn(p))
    const auth = p.value
    if (auth.state.case === 'ticket') return void exchange(auth.state.value.ticket)
    useSession.setState((s) => ({ auth, epoch: auth.state.case === 'ready' ? s.epoch + 1 : s.epoch }))
  }
  socket.connect()
}

async function exchange(ticket: string) {
  try {
    await fetch('/api/session', { method: 'POST', body: ticket })
  } finally {
    // With the cookie in place the new connection is authorized.
    socket.connect()
  }
}

export async function logout() {
  let ok = false
  try {
    ok = (await fetch('/api/logout', { method: 'POST' })).ok
  } catch {
    throw new ApiError('OFFLINE')
  }
  if (!ok) throw new ApiError('INTERNAL')
  socket.connect()
}
