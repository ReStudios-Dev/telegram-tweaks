import { test } from 'node:test'
import assert from 'node:assert/strict'
import { analyse, anonymous, RATE, synthesise } from './dsp.ts'

/** Pulses through three resonances: a crude vowel, with half-second pauses. */
function vowel(pitch: number, seconds = 4) {
  const x = new Float64Array(seconds * RATE)
  let phase = 0
  for (let i = 0; i < x.length; i++) if ((phase += pitch / RATE) >= 1) { phase -= 1; x[i] = 1 }
  let y: Float64Array = x
  for (const [f, bw] of [[650, 90], [1100, 110], [2500, 160]] as const) {
    const r = Math.exp((-Math.PI * bw) / RATE), a = 2 * r * Math.cos((2 * Math.PI * f) / RATE)
    const z = new Float64Array(y.length)
    for (let i = 0; i < z.length; i++) z[i] = y[i]! + a * (z[i - 1] ?? 0) - r * r * (z[i - 2] ?? 0)
    y = z
  }
  const top = y.reduce((a, b) => Math.max(a, Math.abs(b)), 0)
  return Float32Array.from(y, (v, i) => (i % RATE < RATE / 2 ? (0.5 * v) / top : 0))
}

function pitchOf(x: Float32Array, from: number) {
  const score: number[] = []
  for (let lag = 60; lag < 450; lag++) {
    let c = 0, e = 0
    for (let i = from; i < from + 2400; i++) { c += x[i]! * x[i + lag]!; e += x[i]! ** 2 + x[i + lag]! ** 2 }
    score.push((2 * c) / e)
  }
  // Two periods match as well as one: take the first peak that is nearly the best.
  const best = Math.max(...score)
  let at = score.findIndex((v) => v > best * 0.85)
  while (score[at + 1]! > score[at]!) at++
  return RATE / (60 + at)
}

const fixed = () => 0.5 // switches the random bending off
const robot = { pitch: 110, drift: 0, throat: 1 }

test('the speaker’s pitch does not reach the result', () => {
  for (const hz of [95, 180, 240]) {
    const got = pitchOf(synthesise(analyse(vowel(hz), fixed), robot, fixed), 4000)
    assert.ok(Math.abs(got - robot.pitch) < 4, `${hz} Hz in, ${got} Hz out`)
  }
})

test('the sketch hardly depends on the pitch', () => {
  const a = analyse(vowel(110), fixed), b = analyse(vowel(200), fixed)
  let sum = 0, n = 0
  for (let i = 0; i < a.levels.length; i++) if (a.levels[i]! > -60 && b.levels[i]! > -60) { sum += (a.levels[i]! - b.levels[i]!) ** 2; n++ }
  assert.ok(n > 500 && Math.sqrt(sum / n) < 5, `${Math.sqrt(sum / n)} dB`)
})

test('the sketch is tiny and rounded', () => {
  const x = vowel(150), s = analyse(x)
  assert.ok((s.levels.length + s.voiced.length) * 25 < x.length)
  assert.ok(s.levels.every((v) => v === -70 || v % 3 === 0))
})

test('two takes of the same sound differ', () => {
  const x = vowel(150)
  assert.notDeepEqual(analyse(x).levels, analyse(x).levels)
})

test('gives clean, audible sound and keeps silence silent', () => {
  const y = synthesise(analyse(vowel(150)), anonymous)
  const rms = Math.sqrt(y.reduce((a, b) => a + b * b, 0) / y.length)
  assert.ok(y.every((v) => Math.abs(v) <= 1)) // also catches NaN
  assert.ok(rms > 0.03 && rms < 0.4, `${rms}`)
  assert.ok(synthesise(analyse(new Float32Array(RATE)), robot).every((v) => v === 0))
  assert.ok(synthesise(analyse(new Float32Array(0)), robot).every((v) => v === 0))
})
