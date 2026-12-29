/**
 * One-way voice changer. A pitch shift can be shifted back, so nothing of the
 * original sound is reused here. analyse() reduces speech to a coarse sketch:
 * 17 loudness values and one "voiced" bit every 20 ms. The melody of the voice,
 * its fine spectrum and phase are never written down; its average colour is
 * replaced by a standard one, resonances and tempo are bent by random curves
 * that are thrown away. synthesise() then speaks the sketch with an artificial
 * source. Words, accent and manner of speaking do survive.
 */

export const RATE = 24000
export const N = 1024
const HOP = 480 // of the sketch, 20 ms
const STEP = 240 // of the synthesis
const FRAME_SEC = HOP / RATE
const FLOOR = -70 // dB, silence
const GRID = 3 // dB, loudness is rounded to this

// Every band is wider than the gap between harmonics of any voice, otherwise the pitch would show through.
const BANDS = [200, 450, 700, 950, 1200, 1500, 1800, 2150, 2500, 2900, 3350, 3850, 4450, 5200, 6100, 7200, 8500]
/** Average speech, dB: everybody gets this one instead of their own. */
const COLOUR = [0, 0, -4, -8, -11, -13, -15, -17, -18, -20, -21, -23, -25, -26, -27, -29, -32]
/** How much each band moves around its average, dB; also the same for everybody. */
const SWING = 14
const B = BANDS.length

/** All that is left of a recording. */
export type Sketch = { frames: number; levels: Float32Array; voiced: Uint8Array }

/** The artificial voice that reads the sketch. */
export type Source = {
  pitch: number // Hz
  /** how far the pitch wanders, in octaves; the path is random, not the speaker's */
  drift: number
  /** size of the "throat": above 1 is smaller */
  throat: number
}

export const anonymous: Source = { pitch: 92, drift: 0.16, throat: 0.92 }

/** Uniform numbers in [0, 1) that can't be predicted or replayed. */
export function secureRandom() {
  const pool = new Uint32Array(16384)
  let at = pool.length
  return () => {
    if (at === pool.length) {
      crypto.getRandomValues(pool)
      at = 0
    }
    return pool[at++]! / 2 ** 32
  }
}
type Random = () => number

/** A smooth random curve within -1…1 with a new target every `every` seconds. */
function wander(random: Random, every: number) {
  let from = random() * 2 - 1
  let to = random() * 2 - 1
  let t = 0
  return (dt: number) => {
    t += dt / every
    while (t >= 1) {
      t -= 1
      from = to
      to = random() * 2 - 1
    }
    return from + (to - from) * (0.5 - 0.5 * Math.cos(Math.PI * t))
  }
}

const cos = Float64Array.from({ length: N / 2 }, (_, i) => Math.cos((2 * Math.PI * i) / N))
const sin = Float64Array.from({ length: N / 2 }, (_, i) => Math.sin((2 * Math.PI * i) / N))
const hann = Float64Array.from({ length: N }, (_, i) => 0.5 - 0.5 * Math.cos((2 * Math.PI * i) / N))
const root = hann.map(Math.sqrt)

/** In-place FFT; the inverse is the same with re and im swapped, divided by N. */
export function fft(re: Float64Array, im: Float64Array) {
  for (let i = 1, j = 0; i < N; i++) {
    let bit = N >> 1
    for (; j & bit; bit >>= 1) j ^= bit
    j ^= bit
    if (i < j) {
      const a = re[i]!, b = im[i]!
      re[i] = re[j]!; im[i] = im[j]!
      re[j] = a; im[j] = b
    }
  }
  for (let len = 2; len <= N; len <<= 1) {
    const half = len >> 1, stride = N / len
    for (let i = 0; i < N; i += len)
      for (let k = 0; k < half; k++) {
        const c = cos[k * stride]!, s = sin[k * stride]!, p = i + k, q = p + half
        const x = re[q]! * c + im[q]! * s, y = im[q]! * c - re[q]! * s
        re[q] = re[p]! - x; im[q] = im[p]! - y
        re[p]! += x; im[p]! += y
      }
  }
}

const bin = (hz: number) => (hz * N) / RATE

/** Position of a frequency between bands: index of the left one plus a fraction. */
function place(hz: number) {
  if (hz <= BANDS[0]!) return 0
  let i = 0
  while (i < B - 1 && BANDS[i + 1]! <= hz) i++
  return i === B - 1 ? B - 1 : i + (hz - BANDS[i]!) / (BANDS[i + 1]! - BANDS[i]!)
}

export function analyse(pcm: Float32Array, random: Random = secureRandom()): Sketch {
  const count = Math.max(1, Math.ceil(pcm.length / HOP))
  const raw = new Float32Array(count * B)
  const loud = new Float32Array(count)
  const tone = new Uint8Array(count)
  const re = new Float64Array(N), im = new Float64Array(N), power = new Float64Array(N / 2 + 1)
  const weights = BANDS.map((c, b) => {
    const lo = BANDS[b - 1] ?? 60, hi = BANDS[b + 1] ?? 10500
    const out: [number, number][] = []
    for (let k = Math.ceil(bin(lo)); k <= bin(hi) && k < N / 2; k++) {
      const hz = (k * RATE) / N
      out.push([k, hz < c ? (hz - lo) / (c - lo) : (hi - hz) / (hi - c)])
    }
    const sum = out.reduce((a, [, w]) => a + w, 0)
    return out.map(([k, w]) => [k, w / sum] as const)
  })
  // Autocorrelation of the window itself, to undo its bias.
  re.set(hann); im.fill(0); fft(re, im)
  for (let k = 0; k < N; k++) { re[k] = re[k]! ** 2 + im[k]! ** 2; im[k] = 0 }
  fft(re, im)
  const bias = re.slice(0, N / 2)

  for (let f = 0; f < count; f++) {
    const start = f * HOP - N / 2
    for (let i = 0; i < N; i++) { re[i] = (pcm[start + i] ?? 0) * hann[i]!; im[i] = 0 }
    fft(re, im)
    let low = 0, high = 0
    for (let k = 0; k <= N / 2; k++) {
      const p = re[k]! ** 2 + im[k]! ** 2
      power[k] = p
      const hz = (k * RATE) / N
      if (hz > 70 && hz < 1500) low += p
      else if (hz > 3000) high += p
    }
    for (let b = 0; b < B; b++) {
      let e = 0
      for (const [k, w] of weights[b]!) e += w * power[k]!
      raw[f * B + b] = 10 * Math.log10(e + 1e-12)
    }
    loud[f] = 10 * Math.log10(low + high + 1e-12)
    // Is there any pitch at all? Which one is not remembered.
    for (let k = 0; k < N; k++) {
      const m = k <= N / 2 ? k : N - k
      const hz = (m * RATE) / N
      re[k] = hz > 70 && hz < 1500 ? power[m]! : 0
      im[k] = 0
    }
    fft(re, im)
    let best = 0
    for (let lag = Math.floor(RATE / 400); lag <= RATE / 65; lag++) best = Math.max(best, re[lag]! / re[0]! / (bias[lag]! / bias[0]!))
    tone[f] = best > 0.5 && low > high ? 1 : 0
  }

  const sorted = loud.slice().sort()
  const at = (q: number) => sorted[Math.floor(q * (count - 1))]!
  const peak = at(0.95)
  const gate = Math.max(-60, peak - 50, Math.min(at(0.1) + 6, peak - 30))
  const speech = Array.from({ length: count }, (_, f) => loud[f]! > gate)
  const active = speech.filter(Boolean).length
  // In a very short recording the average is mostly the words themselves.
  const own = Math.max(0.5, Math.min(1, (active * FRAME_SEC) / 3))
  // Everything random here is secret and lives only inside this call.
  const tint = wander(random, 5) // a slightly different colour every time, smooth across bands
  for (let b = 0; b < B; b++) {
    let sum = 0, square = 0
    for (let f = 0; f < count; f++) if (speech[f]) { sum += raw[f * B + b]!; square += raw[f * B + b]! ** 2 }
    const mean = active ? sum / active : 0
    const swing = active ? Math.sqrt(Math.max(0, square / active - mean ** 2)) : 0
    const stretch = 1 + own * (Math.min(1.6, Math.max(0.6, SWING / Math.max(1, swing))) - 1)
    const target = own * COLOUR[b]! + (1 - own) * (mean - peak + 25) + 3 * tint(1)
    for (let f = 0; f < count; f++) raw[f * B + b] = (raw[f * B + b]! - mean) * stretch + target
  }

  const throat = random() * 0.3 - 0.15
  const bend = wander(random, 0.7), tempo = wander(random, 0.5)
  const levels: number[] = []
  const voiced: number[] = []
  for (let pos = 0; pos < count; pos += 1 + 0.1 * tempo(FRAME_SEC)) {
    const f = Math.floor(pos), g = Math.min(count - 1, f + 1), t = pos - f
    const near = t < 0.5 ? f : g
    const scale = 2 ** (throat + 0.05 * bend(FRAME_SEC))
    for (let b = 0; b < B; b++) {
      if (!speech[near]) { levels.push(FLOOR); continue }
      const x = place(BANDS[b]! * scale), i = Math.floor(x), j = Math.min(B - 1, i + 1), u = x - i
      const read = (n: number) => raw[n * B + i]! * (1 - u) + raw[n * B + j]! * u
      const db = read(f) * (1 - t) + read(g) * t
      levels.push(Math.max(FLOOR, Math.min(24, Math.round(db / GRID) * GRID)))
    }
    const votes = tone[Math.max(0, near - 1)]! + tone[near]! + tone[Math.min(count - 1, near + 1)]!
    voiced.push(speech[near] && votes > 1 ? 1 : 0)
  }
  return { frames: voiced.length, levels: Float32Array.from(levels), voiced: Uint8Array.from(voiced) }
}

/** Pulses of unit power, whatever the pitch. */
function pulses(out: Float32Array, voice: Source, random: Random) {
  const drift = wander(random, 0.35)
  let phase = random(), octave = 0
  for (let i = 0; i < out.length; i++) {
    if (i % 64 === 0) octave = voice.drift * drift(64 / RATE)
    const step = (voice.pitch * 2 ** octave) / RATE
    phase += step
    if (phase < 1) continue
    phase -= 1
    const late = phase / step, amp = 1 / Math.sqrt(step)
    out[i]! += amp * (1 - late)
    if (i) out[i - 1]! += amp * late
  }
}

export function synthesise(s: Sketch, voice: Source, random: Random = secureRandom()): Float32Array {
  const size = s.frames * HOP
  const source = new Float32Array(size + N)
  const tuned = { ...voice, pitch: voice.pitch * 2 ** (random() * 0.3 - 0.15) } // no two takes alike
  pulses(source, tuned, random)
  const out = new Float32Array(size + N)
  // Both sources are real, so one complex FFT carries them together.
  const re = new Float64Array(N), im = new Float64Array(N)
  const half = N / 2
  const bands = Array.from({ length: half + 1 }, (_, k) => place((k * RATE) / N / voice.throat))
  const edge = Array.from({ length: half + 1 }, (_, k) => {
    const hz = (k * RATE) / N
    return Math.min(1, Math.max(0, (hz - 40) / 60)) * Math.min(1, Math.max(0, (11000 - hz) / 1500))
  })
  // Real voices get noisier towards the top.
  const breath = Array.from({ length: half + 1 }, (_, k) => Math.min(0.75, Math.max(0.02, ((k * RATE) / N - 2500) / 6000)))
  const noise = new Float32Array(size + N)
  for (let i = 0; i < noise.length; i++) noise[i] = (random() * 2 - 1) * Math.sqrt(3)

  for (let start = 0; start < size; start += STEP) {
    const pos = Math.min(s.frames - 1, start / HOP), f = Math.floor(pos), g = Math.min(s.frames - 1, f + 1), t = pos - f
    const v = s.voiced[f]! * (1 - t) + s.voiced[g]! * t
    for (let i = 0; i < N; i++) { re[i] = source[start + i]! * root[i]!; im[i] = noise[start + i]! * root[i]! }
    fft(re, im)
    for (let k = 0; k <= half; k++) {
      const m = (N - k) % N
      const x = bands[k]!, i = Math.floor(x), j = Math.min(B - 1, i + 1), u = x - i
      const read = (n: number) => s.levels[n * B + i]! * (1 - u) + s.levels[n * B + j]! * u
      const db = read(f) * (1 - t) + read(g) * t
      const gain = db <= FLOOR + 0.1 ? 0 : edge[k]! * 10 ** (db / 20)
      const n2 = 1 - v * (1 - breath[k]!)
      const a = gain * Math.sqrt(1 - n2), b = gain * Math.sqrt(n2)
      // Split the pair: P = (Z[k] + Z*[-k]) / 2, Q = (Z[k] - Z*[-k]) / 2i.
      const pr = (re[k]! + re[m]!) / 2, pi = (im[k]! - im[m]!) / 2
      const qr = (im[k]! + im[m]!) / 2, qi = (re[m]! - re[k]!) / 2
      const r = a * pr + b * qr, y = a * pi + b * qi
      re[k] = r; im[k] = y
      re[m] = r; im[m] = -y
    }
    im[0] = 0; im[half] = 0
    fft(im, re)
    for (let i = 0; i < N; i++) out[start + i]! += re[i]! * root[i]!
  }

  const res = out.subarray(half, half + size) // frames are centred, as in analyse()
  let sum = 0, n = 0
  for (const x of res) if (Math.abs(x) > 1e-3) { sum += x * x; n++ }
  const gain = n ? 0.16 / Math.sqrt(sum / n) : 0
  const wav = new Float32Array(size)
  for (let i = 0; i < size; i++) wav[i] = Math.tanh(res[i]! * gain) * 0.95
  return wav
}

export function wav(pcm: Float32Array): Blob {
  const v = new DataView(new ArrayBuffer(44 + pcm.length * 2))
  const text = (at: number, s: string) => [...s].forEach((c, i) => v.setUint8(at + i, c.charCodeAt(0)))
  text(0, 'RIFF'); v.setUint32(4, 36 + pcm.length * 2, true); text(8, 'WAVEfmt ')
  v.setUint32(16, 16, true); v.setUint16(20, 1, true); v.setUint16(22, 1, true)
  v.setUint32(24, RATE, true); v.setUint32(28, RATE * 2, true); v.setUint16(32, 2, true); v.setUint16(34, 16, true)
  text(36, 'data'); v.setUint32(40, pcm.length * 2, true)
  for (let i = 0; i < pcm.length; i++) v.setInt16(44 + i * 2, Math.round(Math.max(-1, Math.min(1, pcm[i]!)) * 32767), true)
  return new Blob([v.buffer], { type: 'audio/wav' })
}
