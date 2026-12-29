import { Check, RefreshCw, Search, X } from 'lucide-react'
import { useDeferredValue, useMemo, useState, type ReactNode } from 'react'
import { Chat_Kind, type Chat } from '../gen/tgtweaks/v1/protocol_pb'
import { Avatar } from '../ui/Avatar'
import { Button } from '../ui/Button'
import { loadChats, useChats } from './store'

const plural = new Intl.PluralRules('ru')
const members = (n: number) => `${n} ${{ one: 'участник', few: 'участника', many: 'участников' }[plural.select(n) as 'one'] ?? 'участника'}`

export function describe(c: Chat) {
  if (c.kind === Chat_Kind.SELF) return 'видно только вам'
  if (c.kind === Chat_Kind.GROUP) return c.members ? members(c.members) : 'группа'
  if (c.username) return `@${c.username}`
  return c.kind === Chat_Kind.BOT ? 'бот' : 'личный чат'
}

const fold = (s: string) => s.toLocaleLowerCase('ru').replaceAll('ё', 'е')

type Props = {
  title: string
  selected: string[]
  /** replaces the usual second line; chats that have it go first */
  status?: (id: string) => ReactNode
  /** which chats make sense here */
  filter?: (c: Chat) => boolean
  /** rows above the chats, hidden while searching */
  top?: ReactNode
  placeholder?: string
  onOpen: (id: string) => void
  /** without it only one chat can be chosen */
  onToggle?: (id: string) => void
}

export function ChatList({ title, selected, status, filter, top, placeholder = 'Найти чат', onOpen, onToggle }: Props) {
  const { chats, loading, error, truncated } = useChats()
  const [query, setQuery] = useState('')
  const q = useDeferredValue(fold(query.trim().replace(/^@/, '')))

  const found = useMemo(() => {
    const list = (chats ?? []).filter((c) => (!filter || filter(c)) && (!q || fold(c.title).includes(q) || fold(c.username).includes(q)))
    if (!status) return list
    // The rest keep Telegram's order.
    return [...list.filter((c) => status(c.id)), ...list.filter((c) => !status(c.id))]
  }, [chats, q, status, filter])

  return (
    <section className="chats" aria-label="Чаты">
      <header className="chats-head">
        <h1>{title}</h1>
        <button type="button" className="icon-btn" aria-label="Обновить список чатов" title="Обновить список чатов" disabled={loading} onClick={() => loadChats(true)}>
          <RefreshCw size={18} className={loading ? 'spin' : ''} />
        </button>
      </header>
      <label className="search">
        <Search size={18} aria-hidden />
        <input type="search" placeholder={placeholder} aria-label={placeholder} value={query} onChange={(e) => setQuery(e.target.value)} />
        {query && (
          <button type="button" className="icon-btn sm" aria-label="Очистить поиск" onClick={() => setQuery('')}>
            <X size={16} />
          </button>
        )}
      </label>

      {error && (
        <div className="empty">
          <p role="alert">{error}</p>
          <Button onClick={() => loadChats()}>Повторить</Button>
        </div>
      )}
      {!chats && !error && (
        <ul className="rows" aria-label="Загружаю чаты">
          {[62, 45, 70, 38, 55, 48].map((w) => (
            <li key={w} className="row skeleton">
              <span className="avatar" />
              <span style={{ width: `${w}%` }} />
            </li>
          ))}
        </ul>
      )}
      {chats && !found.length && (q || !top) && (
        <div className="empty">
          <p>{q ? `По запросу «${query.trim()}» чатов нет.` : 'Здесь появятся ваши личные чаты и группы.'}</p>
        </div>
      )}
      <ul className="rows">
        {!q && top}
        {found.map((c) => {
          const on = selected.includes(c.id)
          return (
            <li key={c.id} className="row" data-on={on || undefined}>
              <button
                type="button"
                className="row-main"
                aria-current={on || undefined}
                onClick={() => onOpen(c.id)}
              >
                <Avatar id={c.id} name={c.title} image={c.avatar} saved={c.kind === Chat_Kind.SELF} />
                <span className="row-text">
                  <span className="ellipsis row-title">{c.title}</span>
                  {status?.(c.id) || <span className="muted ellipsis">{describe(c)}</span>}
                </span>
              </button>
              {onToggle && <button type="button" className="pick" role="checkbox" aria-checked={on} aria-label={`Выбрать «${c.title}»`} title="Выбрать несколько" onClick={() => onToggle(c.id)}>
                <span>{on && <Check size={14} strokeWidth={3} />}</span>
              </button>}
            </li>
          )
        })}
      </ul>
      {truncated && !q && <p className="muted list-note">Показаны последние 1000 чатов.</p>}
    </section>
  )
}
