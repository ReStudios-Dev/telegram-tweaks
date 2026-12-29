import { test } from 'node:test'
import assert from 'node:assert/strict'
import { ages, calendar, coincidences, median, upcoming } from './dates.ts'
const p = (day: number, month: number, year = 0, name = 'Я') => ({ chatId: 'u' + day + month + year, name, day, month, year }) as any
const now = new Date(2026, 11, 28, 15)
test('upcoming', () => {
  assert.deepEqual([upcoming(p(28, 12, 1996), now).days, upcoming(p(28, 12, 1996), now).turns], [0, 30])
  assert.deepEqual([upcoming(p(1, 1, 2000), now).days, upcoming(p(1, 1, 2000), now).turns], [4, 27])
  assert.equal(upcoming(p(27, 12), now).days, 364)
  assert.equal(upcoming(p(29, 2, 2000), now).next.getDate(), 28)
  assert.equal(upcoming(p(29, 2, 2000), new Date(2028, 0, 1)).next.getDate(), 29)
  assert.equal(upcoming(p(1, 1, 1900), now).turns, undefined)
})
test('ages', () => {
  assert.deepEqual(ages([p(29, 12, 2000), p(28, 12, 2000), p(1, 1, 1900), p(1, 1)], now), [25, 26])
  assert.equal(median([1, 2, 4, 9]), 3)
})
test('pairs', () => assert.equal(coincidences([p(1, 2, 1990), p(1, 2), p(2, 1)]).length, 1))
test('ics', () => {
  const s = calendar([p(29, 2, 2000, 'Очень, длинное; имя '.repeat(5))], now)
  assert.ok(s.split('\r\n').every((l) => Buffer.byteLength(l) <= 75))
  assert.match(s.replace(/\r\n /g, ''), /DTSTART;VALUE=DATE:20270228\r\nRRULE:FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=-1\r\nSUMMARY:День рождения: Очень\\, длинное\\; имя/)
})
