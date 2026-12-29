import { create } from 'zustand'
import { errorText } from '../../api/errors'
import { useSession } from '../../api/session'
import { call } from '../../api/socket'
import type { Voice } from '../../gen/tgtweaks/v1/protocol_pb'
import { createOutbox } from '../../outbox/outbox'

export const MAX_TEXT = 2000
const VOICE_KEY = 'tgtweaks.voice'

export const outbox = createOutbox()

type Request = { voiceId: string; text: string; speed: number }
type State = Request & {
  voices?: Voice[]
  busy: boolean
  error: string
  /** what the ready message was made from */
  made?: Request
}

export const useTts = create<State>(() => ({ voiceId: localStorage.getItem(VOICE_KEY) ?? '', text: '', speed: 1, busy: false, error: '' }))
const { getState: get, setState: set } = useTts

let job = 0

export function attach() {
  if (!get().voices) loadVoices()
  const off = useSession.subscribe((s, prev) => {
    if (s.epoch !== prev.epoch && !get().voices) loadVoices()
  })
  return () => {
    off()
    job++
    outbox.reset()
    // The text survives switching between services, but not signing out.
    if (useSession.getState().auth?.state.case !== 'ready') set(useTts.getInitialState(), true)
    else set({ busy: false, made: undefined, error: '' })
  }
}

export async function loadVoices() {
  set({ error: '' })
  try {
    const { voices } = await call({ case: 'listVoices', value: {} }, 'voiceList')
    set((s) => ({ voices, voiceId: voices.some((v) => v.id === s.voiceId) ? s.voiceId : (voices[0]?.id ?? '') }))
  } catch (e) {
    set({ error: errorText(e) })
  }
}

export function pickVoice(voiceId: string) {
  localStorage.setItem(VOICE_KEY, voiceId)
  set({ voiceId })
}

export const fresh = (s: State) => !!s.made && s.made.text === s.text && s.made.voiceId === s.voiceId && s.made.speed === s.speed

/** An outdated message must not be sent by mistake, so any edit drops it. */
useTts.subscribe((s) => {
  if (s.made && !fresh(s)) {
    set({ made: undefined })
    outbox.setInfo()
  }
})

export async function speak() {
  const { voiceId, text, speed, busy } = get()
  if (busy || outbox.use.getState().sending) return
  const mine = ++job
  set({ busy: true, error: '' })
  try {
    const info = await call({ case: 'synthesize', value: { voiceId, text, speed } }, 'mediaInfo')
    const now = get()
    if (mine !== job || now.text !== text || now.voiceId !== voiceId || now.speed !== speed) return
    outbox.setInfo(info)
    set({ made: { voiceId, text, speed } })
  } catch (e) {
    if (mine === job) set({ error: errorText(e) })
  } finally {
    if (mine === job) set({ busy: false })
  }
}
