import type { ReactNode } from 'react'
import { ChatList } from '../chats/ChatList'
import { TwoPane } from '../ui/TwoPane'
import type { Outbox } from './outbox'
import { SendPanel } from './SendPanel'

/** Chats on the left, a composer and the send panel on the right. */
export function OutboxView({ title, hint, outbox, children }: { title: string; hint: string; outbox: Outbox; children: ReactNode }) {
  const selected = outbox.use((s) => s.selected)
  return (
    <TwoPane
      count={selected.length}
      next="Дальше"
      list={(show) => (
        <ChatList
          title={title}
          selected={selected}
          onOpen={(id) => {
            outbox.openChat(id)
            show()
          }}
          onToggle={outbox.toggleChat}
        />
      )}
      stage={(back) => (
        <>
          {children}
          <SendPanel outbox={outbox} hint={hint} onBack={back} />
        </>
      )}
    />
  )
}
