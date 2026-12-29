import type { BirthdayPerson } from '../../gen/tgtweaks/v1/protocol_pb'

export type Upcoming = { person: BirthdayPerson; next: Date; days: number; turns?: number }

/** People with a real-looking year; joke years like 1900 would spoil the average. */
const MAX_AGE = 100

const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate())

/** In common years 29 February is celebrated on the 28th. */
function inYear(p: BirthdayPerson, year: number) {
  const last = new Date(year, p.month, 0).getDate()
  return new Date(year, p.month - 1, Math.min(p.day, last))
}

export function upcoming(person: BirthdayPerson, now: Date): Upcoming {
  const today = midnight(now)
  let next = inYear(person, today.getFullYear())
  if (next < today) next = inYear(person, today.getFullYear() + 1)
  const turns = person.year ? next.getFullYear() - person.year : undefined
  // Rounding absorbs the hour that daylight saving time adds or removes.
  return { person, next, days: Math.round((+next - +today) / 86_400_000), turns: turns && turns > 0 && turns <= MAX_AGE ? turns : undefined }
}

export function ages(people: BirthdayPerson[], now: Date) {
  const today = midnight(now)
  return people
    .filter((p) => p.year)
    .map((p) => today.getFullYear() - p.year - (inYear(p, today.getFullYear()) > today ? 1 : 0))
    .filter((a) => a >= 0 && a <= MAX_AGE)
    .sort((a, b) => a - b)
}

export function median(sorted: number[]) {
  const m = sorted.length >> 1
  return sorted.length % 2 ? sorted[m]! : (sorted[m - 1]! + sorted[m]!) / 2
}

/** Same day and month, two people or more. */
export function coincidences(people: BirthdayPerson[]) {
  const byDay = new Map<number, BirthdayPerson[]>()
  for (const p of people) {
    const k = p.month * 100 + p.day
    byDay.set(k, [...(byDay.get(k) ?? []), p])
  }
  return [...byDay.values()].filter((g) => g.length > 1).sort((a, b) => b.length - a.length || a[0]!.month - b[0]!.month || a[0]!.day - b[0]!.day)
}

const pad = (n: number) => String(n).padStart(2, '0')
const stamp = (d: Date) => `${d.getFullYear()}${pad(d.getMonth() + 1)}${pad(d.getDate())}`
const escape = (s: string) => s.replace(/[\\;,]/g, '\\$&').replace(/\r?\n/g, '\\n')

/** RFC 5545 limits a line to 75 bytes; Cyrillic takes two per letter. */
function fold(line: string) {
  const out: string[] = []
  let cur = ''
  let size = 0
  for (const ch of line) {
    const n = new TextEncoder().encode(ch).length
    if (size + n > 74) {
      out.push(cur)
      cur = ' '
      size = 1
    }
    cur += ch
    size += n
  }
  return [...out, cur].join('\r\n')
}

export function calendar(people: BirthdayPerson[], now: Date) {
  const lines = ['BEGIN:VCALENDAR', 'VERSION:2.0', 'PRODID:-//tgtweaks//birthdays//RU', 'X-WR-CALNAME:Дни рождения']
  for (const p of people) {
    const { next } = upcoming(p, now)
    lines.push(
      'BEGIN:VEVENT',
      `UID:${p.chatId}-birthday@tgtweaks`,
      `DTSTAMP:${now.toISOString().replace(/[-:]|\.\d+/g, '')}`,
      `DTSTART;VALUE=DATE:${stamp(next)}`,
      // The last day of February works for leap and common years alike.
      p.month === 2 && p.day === 29 ? 'RRULE:FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=-1' : 'RRULE:FREQ=YEARLY',
      `SUMMARY:${escape(`День рождения: ${p.name}`)}`,
      ...(p.year ? [`DESCRIPTION:Год рождения: ${p.year}`] : []),
      'TRANSP:TRANSPARENT',
      'BEGIN:VALARM',
      'ACTION:DISPLAY',
      'DESCRIPTION:День рождения',
      'TRIGGER:PT9H',
      'END:VALARM',
      'END:VEVENT',
    )
  }
  return [...lines, 'END:VCALENDAR', ''].map(fold).join('\r\n')
}
