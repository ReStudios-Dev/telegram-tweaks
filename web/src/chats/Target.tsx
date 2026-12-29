import type { ReactNode } from 'react'
import { Chat_Kind } from '../gen/tgtweaks/v1/protocol_pb'
import { Avatar } from '../ui/Avatar'
import { describe } from './ChatList'
import { useChats } from './store'

type Props = { id: string; fallbackTitle?: string; failure?: string; status?: ReactNode; action?: (title: string) => ReactNode }

/** A chosen recipient and what is happening with it. */
export function Target({ id, fallbackTitle, failure, status, action }: Props) {
  const chat = useChats((s) => s.chats?.find((c) => c.id === id))
  const title = chat?.title ?? fallbackTitle ?? 'Чат'
  return (
    <li className="target">
      <Avatar id={id} name={title} image={chat?.avatar} saved={chat?.kind === Chat_Kind.SELF} size={38} />
      <div className="row-text">
        <span className="ellipsis row-title">{title}</span>
        {failure ? <span className="error-text">{failure}</span> : <span className="muted ellipsis">{status || (chat ? describe(chat) : '')}</span>}
      </div>
      {action?.(title)}
    </li>
  )
}
