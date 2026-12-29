import { create } from 'zustand'
import { errorText } from '../../api/errors'
import { onPush, useSession } from '../../api/session'
import { call } from '../../api/socket'
import { MAX_SELECTED, toggled } from '../../chats/store'
import type { Share, ShareResults } from '../../gen/tgtweaks/v1/protocol_pb'

export type Point = { lat: number; lng: number }

type State = {
  /** active shares by chat id */
  shares: Record<string, Share>
  sharesReady: boolean
  selected: string[]
  /** where the user has put the pin; not sent until a button is pressed */
  draft?: Point
  /** bumps to make the map fly to the draft */
  focus: number
  period: number
  busy?: 'start' | 'move' | 'stop'
  /** last failure per chat */
  failures: Record<string, string>
  notice: { text: string; bad: boolean; n: number }
}

export const useLive = create<State>(() => ({
  shares: {},
  sharesReady: false,
  selected: [],
  focus: 0,
  period: 3600,
  failures: {},
  notice: { text: '', bad: false, n: 0 },
}))

const { getState: get, setState: set } = useLive

export const same = (a?: Point, b?: Point) => !!a && !!b && Math.abs(a.lat - b.lat) < 1e-6 && Math.abs(a.lng - b.lng) < 1e-6

const say = (text: string, bad = false) => set((s) => ({ notice: { text, bad, n: s.notice.n + 1 } }))

function put(share: Share) {
  set((s) => {
    const shares = { ...s.shares }
    if (!share.ended) shares[share.chatId] = share
    // An older location's end must not hide a newer one in the same chat.
    else if (shares[share.chatId]?.id === share.id) delete shares[share.chatId]
    return { shares }
  })
}

async function loadShares() {
  try {
    const { shares } = await call({ case: 'listShares', value: {} }, 'shareList')
    set({ shares: Object.fromEntries(shares.map((s) => [s.chatId, s])), sharesReady: true })
  } catch (e) {
    say(errorText(e), true)
  }
}

/** Runs while the service is mounted; resyncs after every reconnect. */
export function attach() {
  const offPush = onPush((p) => p.case === 'shareUpdated' && put(p.value))
  const offSession = useSession.subscribe((s, prev) => {
    if (s.epoch !== prev.epoch) loadShares()
  })
  const timer = setInterval(expire, 1000)
  loadShares()
  return () => {
    offPush()
    offSession()
    clearInterval(timer)
    set(useLive.getInitialState(), true)
  }
}

function expire() {
  const now = Date.now() / 1000
  const over = Object.values(get().shares).filter((s) => s.expiresAt && Number(s.expiresAt) <= now)
  if (over.length) set((s) => ({ shares: Object.fromEntries(Object.entries(s.shares).filter(([, x]) => !over.includes(x))) }))
}

/** Opening a live chat moves the pin to where that chat sees it. */
function adopt(ids: string[]) {
  const live = ids.map((id) => get().shares[id]).find(Boolean)
  if (live?.point) set((s) => ({ draft: { lat: live.point!.lat, lng: live.point!.lng }, focus: s.focus + 1 }))
}

export function openChat(id: string) {
  set({ selected: [id], failures: {} })
  adopt([id])
}

export function toggleChat(id: string) {
  const { selected } = get()
  if (!selected.includes(id) && selected.length >= MAX_SELECTED) return say(`Можно выбрать не больше ${MAX_SELECTED} чатов за раз.`, true)
  set({ selected: toggled(selected, id) })
  if (!selected.includes(id) && !get().draft) adopt([id])
}

export const setDraft = (draft: Point, fly = false) => set((s) => ({ draft, focus: s.focus + (fly ? 1 : 0) }))

async function run(kind: NonNullable<State['busy']>, done: string, req: () => Promise<ShareResults>) {
  if (get().busy) return
  set({ busy: kind, failures: {} })
  try {
    const { results } = await req()
    const failures: Record<string, string> = {}
    let ok = 0
    for (const r of results) {
      if (r.outcome.case === 'share') {
        ok++
        put(r.outcome.value)
      } else if (r.outcome.case === 'error') failures[r.chatId] = errorText(r.outcome.value)
    }
    set({ failures })
    const bad = results.length - ok
    if (!bad) say(results.length > 1 ? `${done}: ${ok}` : done)
    else say(ok ? `${done}: ${ok} из ${results.length}` : (Object.values(failures)[0] ?? ''), true)
  } catch (e) {
    say(errorText(e), true)
  } finally {
    set({ busy: undefined })
  }
}

export function start(chatIds: string[]) {
  const { draft, period } = get()
  if (draft) return run('start', 'Метка отправлена', () => call({ case: 'startShare', value: { chatIds, point: draft, periodSec: period } }, 'shareResults'))
}

export function move(shares: Share[]) {
  const { draft } = get()
  if (draft) return run('move', 'Метка обновлена', () => call({ case: 'moveShare', value: { shareIds: shares.map((s) => s.id), point: draft } }, 'shareResults'))
}

export function stop(shares: Share[]) {
  return run('stop', 'Метка остановлена', () => call({ case: 'stopShare', value: { shareIds: shares.map((s) => s.id) } }, 'shareResults'))
}
