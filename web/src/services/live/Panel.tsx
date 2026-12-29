import { ArrowLeft, CircleStop, Send } from 'lucide-react'
import { Target } from '../../chats/Target'
import type { Share } from '../../gen/tgtweaks/v1/protocol_pb'
import { Button } from '../../ui/Button'
import { move, same, start, stop, useLive } from './store'
import { ago, left, useNow } from './time'

const periods: [number, string][] = [
  [900, '15 мин'],
  [3600, '1 час'],
  [28800, '8 часов'],
  [0, 'Без срока'],
]

export function Panel({ onBack }: { onBack: () => void }) {
  const { selected, shares, draft, period, busy, failures, notice } = useLive()
  const now = useNow()

  const live = selected.map((id) => shares[id]).filter((s): s is Share => !!s)
  const idle = selected.filter((id) => !shares[id])
  const moved = live.filter((s) => !same(s.point, draft))
  const many = selected.length > 1

  if (!selected.length)
    return (
      <div className="panel panel-empty">
        <p>Выберите чат слева, чтобы отправить метку. Чтобы отправить сразу нескольким, отметьте их кружками справа.</p>
      </div>
    )

  return (
    <div className="panel">
      <button type="button" className="back" onClick={onBack}>
        <ArrowLeft size={18} />К чатам
      </button>
      <ul className="targets">
        {selected.map((id) => (
          <Target
            key={id}
            id={id}
            fallbackTitle={shares[id]?.chatTitle}
            failure={failures[id]}
            status={shares[id] && <LiveStatus share={shares[id]} now={now} short={many} />}
            action={(title) =>
              shares[id] &&
              many && (
                <button
                  type="button"
                  className="icon-btn"
                  aria-label={`Остановить в «${title}»`}
                  title="Остановить"
                  disabled={!!busy}
                  onClick={() => shares[id] && stop([shares[id]])}
                >
                  <CircleStop size={20} />
                </button>
              )
            }
          />
        ))}
      </ul>

      {idle.length > 0 && (
        <fieldset className="periods">
          <legend>Сколько показывать</legend>
          {periods.map(([sec, label]) => (
            <label key={sec}>
              <input type="radio" name="period" checked={period === sec} onChange={() => useLive.setState({ period: sec })} />
              <span>{label}</span>
            </label>
          ))}
        </fieldset>
      )}

      <div className="actions">
        {live.length > 0 && (
          <Button kind={moved.length || !idle.length ? 'primary' : 'plain'} busy={busy === 'move'} disabled={!moved.length || !!busy} onClick={() => move(moved)}>
            {moved.length > 1 ? `Обновить (${moved.length})` : 'Обновить'}
          </Button>
        )}
        {idle.length > 0 && (
          <Button kind={moved.length ? 'plain' : 'primary'} busy={busy === 'start'} disabled={!draft || !!busy} onClick={() => start(idle)}>
            <Send size={18} />
            {idle.length > 1 || live.length ? `Отправить (${idle.length})` : 'Отправить'}
          </Button>
        )}
        {live.length > 0 && (
          <Button kind="danger" busy={busy === 'stop'} disabled={!!busy} onClick={() => stop(live)}>
            {live.length > 1 ? `Остановить (${live.length})` : 'Остановить'}
          </Button>
        )}
      </div>
      <p className="hint" role="status" data-bad={notice.bad || undefined} key={notice.n}>
        {!draft
          ? 'Нажмите на карту, чтобы поставить точку.'
          : moved.length && !busy
            ? 'Нажмите «Обновить», чтобы показать новую точку.'
            : notice.text || (live.length ? 'Перетащите метку, чтобы показать новое место.' : '')}
      </p>
    </div>
  )
}

function LiveStatus({ share, now, short }: { share: Share; now: number; short: boolean }) {
  return (
    <>
      <span className="live-text">
        <i className="live-dot" />В эфире
      </span>
      , {left(share.expiresAt, now)}
      {!short && `, обновлено ${ago(share.updatedAt, now)}`}
    </>
  )
}
