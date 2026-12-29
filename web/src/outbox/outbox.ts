import { create } from 'zustand'
import { errorText } from '../api/errors'
import { call } from '../api/socket'
import { MAX_SELECTED, toggled } from '../chats/store'
import type { MediaInfo } from '../gen/tgtweaks/v1/protocol_pb'

type State = {
  /** the message ready to be sent */
  info?: MediaInfo
  selected: string[]
  sending: boolean
  sent: string[]
  failures: Record<string, string>
  notice: { text: string; bad: boolean }
}

const quiet = { text: '', bad: false }

/** Recipients and delivery of a voice or round message; each service has its own. */
export function createOutbox() {
  const use = create<State>(() => ({ selected: [], sending: false, sent: [], failures: {}, notice: quiet }))
  const { getState: get, setState: set } = use
  return {
    use,
    reset: () => set(use.getInitialState(), true),
    /** a new message starts with a clean delivery status */
    setInfo: (info?: MediaInfo) => set({ info, sent: [], failures: {}, notice: quiet }),
    openChat: (id: string) => {
      if (!get().sending) set({ selected: [id], sent: [], failures: {}, notice: quiet })
    },
    toggleChat: (id: string) => {
      const { selected, sent, sending } = get()
      if (sending) return
      if (!selected.includes(id) && selected.length >= MAX_SELECTED)
        return set({ notice: { text: `Можно выбрать не больше ${MAX_SELECTED} чатов за раз.`, bad: true } })
      set({ selected: toggled(selected, id), sent: sent.filter((x) => x !== id), notice: quiet })
    },
    send: async (chatIds: string[]) => {
      const { info, sending } = get()
      if (!info || sending) return
      set({ sending: true, failures: {}, notice: quiet })
      try {
        const { results } = await call({ case: 'sendMedia', value: { mediaId: info.id, chatIds } }, 'mediaResults')
        const ok = results.filter((r) => !r.error).map((r) => r.chatId)
        set((s) => ({
          failures: Object.fromEntries(results.filter((r) => r.error).map((r) => [r.chatId, errorText(r.error)])),
          sent: [...s.sent, ...ok],
          notice: ok.length === results.length ? { text: 'Отправлено.', bad: false } : { text: `Отправлено: ${ok.length} из ${results.length}`, bad: true },
        }))
      } catch (e) {
        set({ notice: { text: errorText(e), bad: true } })
      } finally {
        set({ sending: false })
      }
    },
  }
}

export type Outbox = ReturnType<typeof createOutbox>
