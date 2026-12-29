import { ArrowLeft, CalendarPlus, ContactRound, PartyPopper, Send } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { ChatList } from '../../chats/ChatList'
import { useChats } from '../../chats/store'
import { Chat_Kind, type BirthdayPerson, type Chat } from '../../gen/tgtweaks/v1/protocol_pb'
import { errorText } from '../../api/errors'
import { Avatar } from '../../ui/Avatar'
import { Button } from '../../ui/Button'
import { TwoPane } from '../../ui/TwoPane'
import { useNow } from '../live/time'
import { outbox, useTts } from '../tts/store'
import { Columns } from './Columns'
import { ages, calendar, coincidences, median, upcoming, type Upcoming } from './dates'
import { attach, CONTACTS, open, stop, useBirthdays } from './store'

const MIN_AGES = 10 // fewer people with a year make the average meaningless
const MIN_MONTHS = 5
const FIRST = 8

const rules = new Intl.PluralRules('ru')
const count = (n: number, one: string, few: string, many: string) => `${n} ${{ one, few, many }[rules.select(n) as 'one'] ?? few}`
const people = (n: number) => count(n, 'человек', 'человека', 'человек')
const years = (n: number) => count(n, 'год', 'года', 'лет')
const dayMonth = new Intl.DateTimeFormat('ru', { day: 'numeric', month: 'long' })
const months = 'январь февраль март апрель май июнь июль август сентябрь октябрь ноябрь декабрь'.split(' ')
const number = new Intl.NumberFormat('ru', { maximumFractionDigits: 1 })

const isGroup = (c: Chat) => c.kind === Chat_Kind.GROUP

export default function BirthdaysView() {
  useEffect(attach, [])
  const source = useBirthdays((s) => s.source)
  return (
    <TwoPane
      count={0}
      next=""
      list={(show) => {
        const pick = (id: string) => {
          open(id)
          show()
        }
        return (
          <ChatList
            title="Дни рождения"
            placeholder="Найти группу"
            selected={source ? [source] : []}
            filter={isGroup}
            onOpen={pick}
            top={
              <li className="row" data-on={source === CONTACTS || undefined}>
                <button type="button" className="row-main" aria-current={source === CONTACTS || undefined} onClick={() => pick(CONTACTS)}>
                  <span className="avatar contacts-icon" aria-hidden>
                    <ContactRound size={20} />
                  </span>
                  <span className="row-text">
                    <span className="row-title">Мои контакты</span>
                    <span className="muted">все, кто открыл дату</span>
                  </span>
                </button>
              </li>
            }
          />
        )
      }}
      stage={(back) => <Report onBack={back} />}
    />
  )
}

function Report({ onBack }: { onBack: () => void }) {
  const { source, loading, error, scan, people: found } = useBirthdays()
  const title = useChats((s) => (source === CONTACTS ? 'Мои контакты' : s.chats?.find((c) => c.id === source)?.title)) ?? 'Группа'
  const day = new Date().toDateString()
  const list = useMemo(() => {
    const now = new Date(day)
    return found.map((p) => upcoming(p, now)).sort((a, b) => a.days - b.days || a.person.name.localeCompare(b.person.name, 'ru'))
  }, [found, day])

  if (!source)
    return (
      <div className="report report-empty">
        <h2>Чьи дни рождения найти?</h2>
        <p className="muted">Откройте контакты или группу слева. Видны только те даты, которые люди сами открыли для вас в Telegram.</p>
      </div>
    )
  return (
    <div className="report">
      <button type="button" className="back" onClick={onBack}>
        <ArrowLeft size={18} />К списку
      </button>
      <header className="report-head">
        <h2 className="ellipsis">{title}</h2>
        {list.length > 0 && (
          <Button onClick={() => download(found)}>
            <CalendarPlus size={18} />В календарь
          </Button>
        )}
      </header>
      <Progress source={source} found={found.length} />
      {error && (
        <div className="report-error">
          <p className="error" role="alert">
            {error}
          </p>
          <Button onClick={() => open(source)}>Повторить</Button>
        </div>
      )}
      {scan && !scan.running && !loading && !error && !list.length && (
        <p className="muted">{scan.total ? 'Никто из проверенных не открыл вам дату рождения.' : 'Здесь некого проверять.'}</p>
      )}
      {list.length > 0 && (
        <>
          <Dates key={source} list={list} />
          <Charts found={found} day={day} />
          <Pairs found={found} />
        </>
      )}
    </div>
  )
}

function Progress({ source, found }: { source: string; found: number }) {
  const { scan, loading } = useBirthdays()
  const now = useNow()
  if (!scan) return loading ? <p className="muted blink">Загружаю список людей…</p> : null
  const pause = Math.ceil(Number(scan.pausedUntil) - now)
  return (
    <section className="scan" aria-label="Поиск">
      {scan.running && <progress value={scan.checked} max={scan.total || 1} aria-label="Проверено людей" />}
      <div className="scan-row">
        <p className="muted">
          {scan.running || scan.more ? `Проверено ${scan.checked} из ${scan.total}, с датой: ${found}` : `С датой ${found} из ${scan.total}`}
          {scan.truncated && '. Telegram показал не всех участников'}
          {scan.running && pause > 0 && `. Telegram просит паузу, ещё ${pause} с`}
        </p>
        {scan.running ? (
          <Button onClick={stop}>Остановить</Button>
        ) : (
          scan.more && (
            <Button onClick={() => open(source)} busy={loading}>
              Продолжить
            </Button>
          )
        )}
      </div>
      {scan.error && (
        <p className="error" role="alert">
          {errorText(scan.error)}
        </p>
      )}
    </section>
  )
}

function Dates({ list }: { list: Upcoming[] }) {
  const [all, setAll] = useState(false)
  const shown = all ? list : list.slice(0, FIRST)
  return (
    <section>
      <h3>Ближайшие</h3>
      <ul className="dates">
        {shown.map((u) => (
          <DateRow key={u.person.chatId} {...u} />
        ))}
      </ul>
      {list.length > FIRST && <Button onClick={() => setAll(!all)}>{all ? 'Свернуть' : `Показать все: ${list.length}`}</Button>}
    </section>
  )
}

const when = (days: number) => (days === 0 ? 'сегодня' : days === 1 ? 'завтра' : `через ${count(days, 'день', 'дня', 'дней')}`)

function DateRow({ person, days, turns }: Upcoming) {
  const known = useChats((s) => !!s.chats?.some((c) => c.id === person.chatId))
  return (
    <li className="date" data-today={days === 0 || undefined}>
      <Avatar id={person.chatId} name={person.name} image={person.avatar} size={38} />
      <div className="row-text">
        <span className="ellipsis row-title">{person.name}</span>
        <span className="muted ellipsis">
          {dayMonth.format(new Date(2000, person.month - 1, person.day))}
          {turns !== undefined && (days ? `, будет ${turns}` : `, ${years(turns)}`)}
        </span>
      </div>
      <span className={days === 0 ? 'date-today' : 'muted small'}>
        {days === 0 && <PartyPopper size={16} aria-hidden />}
        {when(days)}
      </span>
      {known ? (
        <button type="button" className="icon-btn" aria-label={`Поздравить голосом: ${person.name}`} title="Поздравить голосом" onClick={() => congratulate(person)}>
          <Send size={18} />
        </button>
      ) : person.username ? (
        <a className="icon-btn" href={`https://t.me/${person.username}`} target="_blank" rel="noreferrer" aria-label={`Открыть в Telegram: ${person.name}`} title="Открыть в Telegram">
          <Send size={18} />
        </a>
      ) : (
        <span className="icon-gap" />
      )}
    </li>
  )
}

/** Opens the text-to-speech service with the recipient and a greeting ready. */
function congratulate(p: BirthdayPerson) {
  outbox.reset()
  outbox.openChat(p.chatId)
  useTts.setState({ text: `${p.name.split(/\s+/)[0]}, с днём рождения! `, made: undefined })
  location.hash = '#/tts'
}

function Charts({ found, day }: { found: BirthdayPerson[]; day: string }) {
  const age = useMemo(() => ages(found, new Date(day)), [found, day])
  const byMonth = months.map((full, i) => ({ label: `${i + 1}`, full, value: found.filter((p) => p.month === i + 1).length }))
  if (found.length < MIN_MONTHS) return null
  return (
    <section className="charts">
      {age.length >= MIN_AGES && <Ages age={age} />}
      <Columns title="Дни рождения по месяцам" columns={byMonth} unit={people} />
    </section>
  )
}

function Ages({ age }: { age: number[] }) {
  const min = age[0]!
  const max = age[age.length - 1]!
  // At most about ten columns, on round boundaries.
  const step = [1, 2, 5, 10].find((s) => (Math.floor(max / s) - Math.floor(min / s) + 1) <= 10) ?? 20
  const from = Math.floor(min / step) * step
  const size = Math.floor(max / step) - Math.floor(min / step) + 1
  const mean = age.reduce((a, b) => a + b, 0) / age.length
  const columns = Array.from({ length: size }, (_, i) => {
    const lo = from + i * step
    return { label: step === 1 ? `${lo}` : `${lo}–${lo + step - 1}`, full: step === 1 ? years(lo) : `${lo}–${lo + step - 1} лет`, value: age.filter((a) => a >= lo && a < lo + step).length }
  })
  return (
    <div>
      <Columns title="Возраст" columns={columns} unit={people} marker={{ at: (mean - from + (step === 1 ? 0.5 : 0)) / step, label: `в среднем ${number.format(mean)}` }} />
      <p className="muted small">
        Половина моложе {number.format(median(age))}. Самому младшему {years(min)}, самому старшему {years(max)}. Год указали {people(age.length)}.
      </p>
    </div>
  )
}

function Pairs({ found }: { found: BirthdayPerson[] }) {
  const groups = coincidences(found)
  if (!groups.length) return null
  return (
    <section>
      <h3>Родились в один день</h3>
      <ul className="pairs">
        {groups.slice(0, 10).map((g) => (
          <li key={g[0]!.chatId}>
            <span className="muted">{dayMonth.format(new Date(2000, g[0]!.month - 1, g[0]!.day))}</span>
            <span>{g.map((p) => p.name).join(', ')}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}

function download(found: BirthdayPerson[]) {
  const url = URL.createObjectURL(new Blob([calendar(found, new Date())], { type: 'text/calendar;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = 'birthdays.ics'
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}
