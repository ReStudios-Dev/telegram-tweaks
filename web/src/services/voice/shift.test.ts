import { test } from 'node:test'
import assert from 'node:assert/strict'
import { RATE } from './dsp.ts'
import { presets } from './presets.ts'
import { change, listen, plain, track } from './shift.ts'

/** A sliding hum with resonances, then half a second of silence. */
function hum(hz: number, seconds = 2) {
  const x = new Float32Array(seconds * RATE)
  let phase = 0
  for (let i = 0; i < x.length - RATE / 2; i++) {
    phase += (2 * Math.PI * hz * (1 + 0.1 * Math.sin((2 * Math.PI * i) / RATE))) / RATE
    for (let h = 1; h * hz < 5000; h++) x[i]! += (0.2 / h) * Math.cos(h * phase)
  }
  return x
}
const middle = (x: Float32Array) => listen(x).middle
const base = middle(hum(150))
const near = (a: number, b: number, part: number) => assert.ok(Math.abs(a / b - 1) < part, `${a} instead of ${b}`)

test('finds the pitch without octave errors', () => {
  for (const hz of [85, 130, 220, 330]) {
    const f = track(hum(hz)).slice(10, 140)
    assert.ok(f.every((v) => Math.abs(v / hz - 1) < 0.14), `${hz}: ${Math.min(...f)}–${Math.max(...f)}`)
  }
  assert.ok(track(new Float32Array(RATE)).every((v) => v === 0))
})

test('the pitch knob is in semitones and leaves the length alone', () => {
  const x = hum(150)
  for (const pitch of [-12, -5, 0, 7, 12]) {
    const y = change(listen(x), { ...plain, pitch })
    near(middle(y), base * 2 ** (pitch / 12), 0.03)
    assert.equal(y.length, x.length)
  }
})

test('the throat knob does not move the pitch', () => {
  for (const size of [-100, 100]) near(middle(change(listen(hum(150)), { ...plain, size })), base, 0.03)
})

test('speed changes the length only', () => {
  const y = change(listen(hum(150)), { ...plain, speed: 150 })
  near(y.length, (2 * RATE) / 1.5, 0.01)
  near(middle(y), base, 0.03)
})

test('zero intonation is a monotone', () => {
  const f = track(change(listen(hum(150)), { ...plain, tone: 0 })).slice(10, 140)
  assert.ok(Math.max(...f) / Math.min(...f) < 1.03)
})

test('neutral knobs give back the same wave', () => {
  const x = hum(150), y = change(listen(x), plain)
  let xy = 0, xx = 0, yy = 0
  for (let i = 0; i < x.length; i++) { xy += x[i]! * y[i]!; xx += x[i]! ** 2; yy += y[i]! ** 2 }
  assert.ok(xy / Math.sqrt(xx * yy) > 0.97, `${xy / Math.sqrt(xx * yy)}`)
})

test('every preset and every extreme is clean sound', () => {
  const v = listen(hum(150))
  const hard = [{ ...plain, pitch: 12, size: -100, speed: 150, tone: 200, whisper: 50, metal: 100, radio: 100, echo: 100 }, { ...plain, pitch: -12, size: 100, speed: 60, metal: 100, echo: 100 }]
  for (const k of [...presets.flatMap((p) => p.knobs ?? []), ...hard]) {
    const y = change(v, k), rms = Math.sqrt(y.reduce((a, b) => a + b * b, 0) / y.length)
    assert.ok(y.every((s) => Math.abs(s) <= 1) && rms > 0.05 && rms < 0.4, JSON.stringify(k) + rms)
  }
  for (const n of [0, 5, RATE]) assert.ok(change(listen(new Float32Array(n)), plain).every((s) => s === 0))
})
