import { create } from 'zustand'
import { errorText } from '../api/errors'
import { useSession } from '../api/session'
import { call } from '../api/socket'
import type { Chat } from '../gen/tgtweaks/v1/protocol_pb'

export const MAX_SELECTED = 20

type State = { chats?: Chat[]; truncated: boolean; error: string; loading: boolean }

/** The chat list is shared by all services, so switching between them is instant. */
export const useChats = create<State>(() => ({ truncated: false, error: '', loading: false }))
const { getState: get, setState: set } = useChats

export async function loadChats(refresh = false) {
  if (get().loading) return
  set({ loading: true, error: '' })
  try {
    const { chats, truncated } = await call({ case: 'listChats', value: { refresh } }, 'chatList')
    set({ chats, truncated })
  } catch (e) {
    set({ error: errorText(e) })
  } finally {
    set({ loading: false })
  }
}

/** Called once by the shell; another account must never see the previous list. */
export function attachChats() {
  const sync = () => void (get().chats || loadChats())
  const off = useSession.subscribe((s, prev) => s.epoch !== prev.epoch && sync())
  sync()
  return () => {
    off()
    set(useChats.getInitialState(), true)
  }
}

export function toggled(selected: string[], id: string) {
  return selected.includes(id) ? selected.filter((x) => x !== id) : [...selected, id]
}
