import { ArrowLeft, Send } from 'lucide-react'
import { Target } from '../chats/Target'
import { MediaInfo_Kind } from '../gen/tgtweaks/v1/protocol_pb'
import { Button } from '../ui/Button'
import type { Outbox } from './outbox'

type Props = { outbox: Outbox; /** what to do first while there is nothing to send */ hint: string; onBack: () => void }

export function SendPanel({ outbox, hint, onBack }: Props) {
  const { selected, info, sending, sent, failures, notice } = outbox.use()
  if (!selected.length)
    return (
      <div className="panel panel-empty">
        <p>Выберите чат слева. Чтобы отправить сразу нескольким, отметьте их кружками справа.</p>
      </div>
    )
  const left = selected.filter((id) => !sent.includes(id))
  const what = info?.kind === MediaInfo_Kind.ROUND ? 'кружок' : info ? 'голосовое' : ''
  return (
    <div className="panel">
      <button type="button" className="back" onClick={onBack}>
        <ArrowLeft size={18} />К чатам
      </button>
      <ul className="targets">
        {selected.map((id) => (
          <Target key={id} id={id} failure={failures[id]} status={sent.includes(id) && 'Отправлено'} />
        ))}
      </ul>
      <div className="actions">
        <Button kind="primary" busy={sending} disabled={!info || !left.length} onClick={() => outbox.send(left)}>
          <Send size={18} />
          {`Отправить ${what}`.trim()}
          {left.length > 1 && ` (${left.length})`}
        </Button>
      </div>
      <p className="hint" role="status" data-bad={notice.bad || undefined}>
        {notice.text || (info ? '' : hint)}
      </p>
    </div>
  )
}
