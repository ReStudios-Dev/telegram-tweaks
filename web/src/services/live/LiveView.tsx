import { useCallback, useEffect, useMemo } from 'react'
import { ChatList } from '../../chats/ChatList'
import { TwoPane } from '../../ui/TwoPane'
import MapPane from './MapPane'
import { Panel } from './Panel'
import { attach, openChat, toggleChat, useLive } from './store'
import { left, useNow } from './time'

export default function LiveView() {
  useEffect(attach, [])
  const { shares, selected } = useLive()
  const now = useNow(15_000)
  const list = useMemo(() => Object.values(shares), [shares])
  const status = useCallback(
    (id: string) =>
      shares[id] && (
        <span className="live-text">
          <i className="live-dot" />В эфире, {left(shares[id].expiresAt, now)}
        </span>
      ),
    [shares, now],
  )
  return (
    <TwoPane
      count={selected.length}
      next="Открыть карту"
      list={(show) => (
        <ChatList
          title="Лайв-метка"
          {...{ selected, status }}
          onOpen={(id) => {
            openChat(id)
            show()
          }}
          onToggle={toggleChat}
        />
      )}
      stage={(back) => (
        <>
          <MapPane shares={list} />
          <Panel onBack={back} />
        </>
      )}
    />
  )
}
