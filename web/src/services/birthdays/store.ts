import { create } from 'zustand'
import { errorText } from '../../api/errors'
import { onPush, useSession } from '../../api/session'
import { call, socket } from '../../api/socket'
import type { BirthdayPerson, BirthdayScan } from '../../gen/tgtweaks/v1/protocol_pb'

export const CONTACTS = 'contacts'

type State = {
  source?: string
  loading: boolean
  error: string
  scan?: BirthdayScan
  people: BirthdayPerson[]
}

export const useBirthdays = create<State>(() => ({ loading: false, error: '', people: [] }))
const { getState: get, setState: set } = useBirthdays

/** An event can overtake the reply it belongs to: people are always merged, the rest follows seq. */
function merge(u: BirthdayScan) {
  set((s) => {
    const same = s.scan?.scanId === u.scanId
    const known = new Set(same ? s.people.map((p) => p.chatId) : [])
    return {
      people: [...(same ? s.people : []), ...u.people.filter((p) => !known.has(p.chatId))],
      scan: same && s.scan!.seq > u.seq ? s.scan : u,
    }
  })
}

export function attach() {
  const offPush = onPush((p) => {
    if (p.case === 'birthdayScan' && p.value.source === get().source) merge(p.value)
  })
  // After a reconnect the same request returns everything found meanwhile.
  const offSession = useSession.subscribe((s, prev) => {
    const { source } = get()
    if (s.epoch !== prev.epoch && source) open(source)
  })
  return () => {
    offPush()
    offSession()
    set(useBirthdays.getInitialState(), true)
  }
}

export async function open(source: string) {
  set((s) => ({ source, loading: true, error: '', ...(s.source !== source && { scan: undefined, people: [] }) }))
  try {
    const u = await call({ case: 'startBirthdayScan', value: { source } }, 'birthdayScan')
    if (get().source === source) merge(u)
  } catch (e) {
    if (get().source === source) set({ error: errorText(e) })
  } finally {
    if (get().source === source) set({ loading: false })
  }
}

export const stop = () => socket.request({ case: 'stopBirthdayScan', value: {} }).catch((e) => set({ error: errorText(e) }))
