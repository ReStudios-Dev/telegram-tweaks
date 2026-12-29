/**
 * The clear voice changer: the speaker's own sound is cut into single periods
 * and laid out again (TD-PSOLA), so words stay as clear as they were. Unlike
 * dsp.ts it keeps the original sound and can be partly undone.
 */
import { fft, N, RATE, secureRandom } from './dsp.ts'

export type Knobs = {
  pitch: number // semitones
  size: number // -100…100, above zero is a bigger throat
  speed: number // percent
  tone: number // percent of the original intonation, 0 is a monotone
  whisper: number // 0…100, and the same for the rest
  metal: number
  radio: number
  echo: number
}

export const plain: Knobs = { pitch: 0, size: 0, speed: 100, tone: 100, whisper: 0, metal: 0, radio: 0, echo: 0 }

const HOP = 240 // 10 ms
const SLOW = 3 // the pitch is searched at 8 kHz
const LOW = 65, HIGH = 420 // Hz

/** Pitch in Hz every 10 ms, 0 where there is none. */
export function track(pcm: Float32Array): Float32Array {
  const rate = RATE / SLOW, size = 240
  const x = new Float32Array(Math.floor(pcm.length / SLOW))
  for (let i = 0; i < x.length; i++) x[i] = (pcm[i * 3]! + pcm[i * 3 + 1]! + pcm[i * 3 + 2]!) / 3
  const frames = Math.max(1, Math.ceil(pcm.length / HOP))
  const from = Math.floor(rate / HIGH), to = Math.ceil(rate / LOW)
  let peak = 0
  for (const v of x) peak = Math.max(peak, Math.abs(v))
  type Node = { hz: number; cost: number; prev: number }
  const path: Node[][] = []
  const score = new Float32Array(to + 2)
  for (let f = 0; f < frames; f++) {
    const start = Math.round((f * HOP) / SLOW) - ((size + to) >> 1)
    let e0 = 0
    for (let i = 0; i < size; i++) e0 += (x[start + i] ?? 0) ** 2
    const nodes: Node[] = [{ hz: 0, cost: 0.5, prev: 0 }]
    if (e0 / size > (peak * 0.01) ** 2) {
      for (let lag = from - 1; lag <= to + 1; lag++) {
        let c = 0, e = 0
        for (let i = 0; i < size; i++) {
          const a = x[start + i] ?? 0, b = x[start + i + lag] ?? 0
          c += a * b
          e += b * b
        }
        score[lag] = c / Math.sqrt(e0 * e + 1e-12)
      }
      const found: Node[] = []
      for (let lag = from; lag <= to; lag++) {
        const l = score[lag - 1]!, m = score[lag]!, r = score[lag + 1]!
        if (m < 0.35 || m < l || m <= r) continue
        const shift = (0.5 * (l - r)) / (l - 2 * m + r || 1)
        // Long lags match as well as short ones, so they cost a bit more.
        found.push({ hz: rate / (lag + shift), cost: 1 - m + (0.08 * lag) / to, prev: 0 })
      }
      nodes.push(...found.sort((a, b) => a.cost - b.cost).slice(0, 6))
    }
    const before = path[f - 1]
    if (before)
      for (const n of nodes) {
        let best = Infinity
        before.forEach((p, i) => {
          const jump = !p.hz && !n.hz ? 0 : !p.hz || !n.hz ? 0.25 : 1.2 * Math.abs(Math.log2(n.hz / p.hz))
          if (p.cost + jump < best) { best = p.cost + jump; n.prev = i }
        })
        n.cost += best
      }
    path.push(nodes)
  }
  const out = new Float32Array(frames)
  let at = path[frames - 1]!.reduce((b, n, i, all) => (n.cost < all[b]!.cost ? i : b), 0)
  for (let f = frames - 1; f >= 0; f--) {
    const n = path[f]![at]!
    out[f] = n.hz
    at = n.prev
  }
  return out
}

type Mark = { at: number; hz: number; /** distance to the neighbours */ left: number; right: number }

/** One mark per period, always at the same place of the wave; every 5 ms in noise and silence. */
function marks(pcm: Float32Array, hz: Float32Array): Mark[] {
  const out: Mark[] = []
  const pitch = (t: number) => hz[Math.min(hz.length - 1, Math.max(0, Math.round(t / HOP)))]!
  let last: Mark | undefined
  let t = 0
  while (t < pcm.length) {
    const f = pitch(t)
    if (!f) {
      last = { at: t, hz: 0, left: 120, right: 120 }
      out.push(last)
      t += 120
      continue
    }
    const period = RATE / f
    let at = t
    if (last?.hz) {
      // Best match with the previous period.
      let best = -Infinity
      const reach = Math.round(period * 0.15), half = Math.round(period / 2)
      for (let d = -reach; d <= reach; d++) {
        let c = 0, e = 0
        for (let i = -half; i < half; i += 2) {
          const b = pcm[t + d + i] ?? 0
          c += (pcm[last.at + i] ?? 0) * b
          e += b * b
        }
        const v = c / Math.sqrt(e + 1e-9)
        if (v > best) { best = v; at = t + d }
      }
    } else {
      let best = 0
      for (let i = t; i < t + period && i < pcm.length; i++) if (Math.abs(pcm[i]!) > best) { best = Math.abs(pcm[i]!); at = i }
    }
    last = { at, hz: f, left: period, right: period }
    out.push(last)
    t = at + Math.round(period)
  }
  for (let i = 1; i < out.length; i++) out[i]!.left = out[i - 1]!.right = Math.max(1, out[i]!.at - out[i - 1]!.at)
  return out
}

/** The slow part, done once per recording. */
export type Voice = { pcm: Float32Array; marks: Mark[]; middle: number }

export function listen(pcm: Float32Array): Voice {
  const m = marks(pcm, track(pcm))
  const logs = m.filter((x) => x.hz).map((x) => Math.log2(x.hz)).sort((a, b) => a - b)
  return { pcm, marks: m, middle: logs.length ? 2 ** logs[logs.length >> 1]! : 0 }
}

export function change(v: Voice, k: Knobs): Float32Array {
  let y = relay(v, k)
  if (k.whisper) y = whisper(y, k.whisper / 100)
  if (k.metal) metal(y, k.metal / 100)
  if (k.radio) radio(y, k.radio / 100)
  if (k.echo) y = echo(y, k.echo / 100)
  let sum = 0, n = 0
  for (const s of y) if (Math.abs(s) > 0.01) { sum += s * s; n++ }
  const gain = n ? 0.16 / Math.sqrt(sum / n) : 0
  return y.map((s) => Math.tanh(s * gain) * 0.95)
}

function relay({ pcm, marks, middle }: Voice, k: Knobs) {
  const speed = k.speed / 100
  const out = new Float32Array(Math.ceil(pcm.length / speed))
  const up = 2 ** (k.pitch / 12), squeeze = 2 ** (-k.size / 200) // up to 41 % either way
  let i = 0
  for (let t = 0; t < out.length && marks.length; ) {
    const from = t * speed
    while (i + 1 < marks.length && Math.abs(marks[i + 1]!.at - from) <= Math.abs(marks[i]!.at - from)) i++
    const m = marks[i]!
    const want = m.hz ? Math.min(700, Math.max(40, middle * up * (m.hz / middle) ** (k.tone / 100))) : 0
    const step = m.hz ? (m.right * m.hz) / want : m.right
    // A voiced grain is one period to each side of the source, however it is stretched.
    const left = m.hz ? m.left / squeeze : m.left, right = m.hz ? m.right / squeeze : m.right
    const gain = m.hz ? Math.min(2, Math.max(0.5, Math.sqrt(step / right))) : 1
    for (let j = Math.max(0, Math.ceil(t - left)); j < t + right && j < out.length; j++) {
      const p = m.at + (j - t) * squeeze, a = Math.floor(p), u = p - a
      out[j]! += gain * (0.5 + 0.5 * Math.cos((Math.PI * (j - t)) / (j < t ? left : right))) * ((pcm[a] ?? 0) * (1 - u) + (pcm[a + 1] ?? 0) * u)
    }
    t += step
  }
  return out
}

/** Replaces the hum of the vocal cords with noise of the same colour. */
function whisper(x: Float32Array, amount: number) {
  const random = secureRandom()
  const out = new Float32Array(x.length + N)
  const half = N / 2, step = N / 4, wide = 7 // ±160 Hz hides the harmonics
  const window = Float64Array.from({ length: N }, (_, i) => Math.sin((Math.PI * (i + 0.5)) / N))
  const re = new Float64Array(N), im = new Float64Array(N), power = new Float64Array(half + 1)
  for (let start = -half; start < x.length; start += step) {
    for (let i = 0; i < N; i++) { re[i] = (x[start + i] ?? 0) * window[i]!; im[i] = 0 }
    fft(re, im)
    for (let b = 0; b <= half; b++) power[b] = re[b]! ** 2 + im[b]! ** 2
    for (let b = 0; b <= half; b++) {
      let sum = 0, n = 0
      for (let d = -wide; d <= wide; d++) if (b + d >= 0 && b + d <= half) { sum += power[b + d]!; n++ }
      const hz = (b * RATE) / N
      const tilt = Math.min(1.8, 0.25 + hz / 1500) // whispering has little bass
      const a = Math.sqrt(sum / n) * tilt, phase = 2 * Math.PI * random()
      re[b] = a * Math.cos(phase); im[b] = b && b < half ? a * Math.sin(phase) : 0
      if (b && b < half) { re[N - b] = re[b]!; im[N - b] = -im[b]! }
    }
    fft(im, re)
    for (let i = 0; i < N; i++) if (start + i >= 0) out[start + i]! += (re[i]! * window[i]!) / N / 2
  }
  const own = Math.cos((amount * Math.PI) / 2), air = Math.sin((amount * Math.PI) / 2)
  return x.map((v, i) => v * own + out[i]! * air)
}

/** A short resonating pipe. */
function metal(x: Float32Array, amount: number) {
  const d = Math.round(RATE / 95)
  for (let i = d; i < x.length; i++) x[i] = x[i]! * (1 - 0.35 * amount) + x[i - d]! * 0.7 * amount
}

/** Narrow band and an overloaded amplifier. */
function radio(x: Float32Array, amount: number) {
  const low = 1 - Math.exp((-2 * Math.PI * 350) / RATE), high = 1 - Math.exp((-2 * Math.PI * 3600) / RATE)
  let peak = 1e-6
  for (const v of x) peak = Math.max(peak, Math.abs(v))
  let a = 0, b = 0, c = 0, d = 0
  for (let i = 0; i < x.length; i++) {
    a += low * (x[i]! - a)
    b += low * (x[i]! - a - b)
    const h = x[i]! - a - b
    c += high * (h - c)
    d += high * (c - d)
    x[i] = x[i]! * (1 - amount) + amount * peak * 0.6 * Math.tanh((d / peak) * 5)
  }
}

function echo(x: Float32Array, amount: number) {
  const d = Math.round(RATE * 0.21), y = new Float32Array(x.length + d * 4)
  for (let i = 0; i < y.length; i++) y[i] = (x[i] ?? 0) + (y[i - d] ?? 0) * 0.5 * amount
  return y
}
