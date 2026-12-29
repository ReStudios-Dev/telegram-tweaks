import { create } from 'zustand'
import { errorText } from '../../api/errors'
import { ApiError } from '../../api/socket'
import { createOutbox } from '../../outbox/outbox'
import { upload } from '../../outbox/upload'
import { RATE } from './dsp'
import { CUSTOM, presets } from './presets'
import { plain, type Knobs } from './shift'
import type { Done, Job } from './worker'

export const outbox = createOutbox()
export const MAX_SECONDS = 300
const MAX_FILE = 100 * 1024 * 1024
/** http:// pages get no microphone, except on localhost */
export const canRecord = window.isSecureContext && !!navigator.mediaDevices && 'MediaRecorder' in window

type State = {
  phase: 'idle' | 'asking' | 'recording' | 'working' | 'ready'
  preset: string
  /** the sliders of the custom voice */
  knobs: Knobs
  startedAt: number
  truncated: boolean
  error: string
}

const KNOBS_KEY = 'voice-knobs'
function savedKnobs(): Knobs | undefined {
  try {
    const saved = JSON.parse(localStorage.getItem(KNOBS_KEY) ?? '')
    if (Object.keys(plain).every((k) => Number.isFinite(saved[k]))) return saved
  } catch {
    // nothing saved yet
  }
}

export const useVoice = create<State>(() => ({ phase: 'idle', preset: presets[0]!.id, knobs: savedKnobs() ?? plain, startedAt: 0, truncated: false, error: '' }))
const { getState: get, setState: set } = useVoice

/** Everything asynchronous checks this number: a newer action makes older ones void. */
let turn = 0
let worker: Worker | undefined
let mic: { recorder: MediaRecorder; stream: MediaStream; audio: AudioContext; meter: AnalyserNode; timer: number } | undefined

export function attach() {
  return () => {
    reset()
    outbox.reset()
  }
}

/** Forgets the recording: it lives only in the worker. */
export function reset(error = '') {
  turn++
  clearTimeout(later)
  closeMic()
  worker?.terminate()
  worker = undefined
  outbox.setInfo()
  set({ phase: 'idle', startedAt: 0, truncated: false, error })
}

function closeMic() {
  if (!mic) return
  const m = mic
  mic = undefined
  clearTimeout(m.timer)
  m.recorder.onstop = null
  if (m.recorder.state !== 'inactive') m.recorder.stop()
  m.stream.getTracks().forEach((t) => t.stop())
  m.audio.close()
}

const samples = new Float32Array(1024)
/** Loudness right now, 0–1. */
export function level() {
  if (!mic) return 0
  mic.meter.getFloatTimeDomainData(samples)
  const rms = Math.sqrt(samples.reduce((a, b) => a + b * b, 0) / samples.length)
  return Math.min(1, Math.max(0, 1 + Math.log10(rms + 1e-6) / 2.2))
}

export async function record() {
  if (outbox.use.getState().sending) return
  reset()
  const mine = turn
  set({ phase: 'asking' })
  let stream: MediaStream
  try {
    stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true } })
  } catch (e) {
    if (mine !== turn) return
    const name = (e as DOMException).name
    return reset(
      name === 'NotAllowedError'
        ? 'Браузер не дал доступ к микрофону. Разрешите его в настройках сайта и попробуйте ещё раз.'
        : name === 'NotFoundError'
          ? 'Микрофон не найден.'
          : 'Не получилось включить микрофон. Возможно, его занимает другая программа.',
    )
  }
  if (mine !== turn) return stream.getTracks().forEach((t) => t.stop())
  const audio = new AudioContext()
  audio.resume()
  const meter = audio.createAnalyser()
  meter.fftSize = samples.length
  audio.createMediaStreamSource(stream).connect(meter)
  const recorder = new MediaRecorder(stream)
  const parts: Blob[] = []
  recorder.ondataavailable = (e) => parts.push(e.data)
  recorder.onstop = () => {
    const blob = new Blob(parts.splice(0))
    closeMic()
    convert(blob)
  }
  mic = { recorder, stream, audio, meter, timer: window.setTimeout(finish, MAX_SECONDS * 1000) }
  recorder.start()
  set({ phase: 'recording', startedAt: Date.now() })
}

export function finish() {
  if (mic?.recorder.state === 'recording') mic.recorder.stop()
}

export function pickFile(file: File) {
  if (outbox.use.getState().sending) return
  reset()
  if (file.size > MAX_FILE) return set({ error: 'Файл больше 100 МБ. Выберите запись покороче.' })
  convert(file)
}

async function convert(source: Blob) {
  const mine = ++turn
  set({ phase: 'working' })
  let pcm: Float32Array<ArrayBuffer>
  let truncated: boolean
  try {
    // Decoding for this context also brings the sound to the right sample rate.
    const sound = await new OfflineAudioContext(1, 1, RATE).decodeAudioData(await source.arrayBuffer())
    truncated = sound.duration > MAX_SECONDS + 1
    pcm = new Float32Array(Math.min(sound.length, MAX_SECONDS * RATE))
    for (let c = 0; c < sound.numberOfChannels; c++) {
      const ch = sound.getChannelData(c)
      for (let i = 0; i < pcm.length; i++) pcm[i]! += ch[i]! / sound.numberOfChannels
    }
  } catch {
    if (mine === turn) reset('Не получилось прочитать звук из этой записи.')
    return
  }
  if (mine !== turn) return
  if (pcm.length < RATE / 2) return reset('Запись слишком короткая.')
  if (pcm.every((v) => Math.abs(v) < 0.002)) return reset('В записи тишина. Проверьте, тот ли микрофон выбран.')
  set({ truncated })
  await render(mine, pcm)
}

export function choose(preset: string) {
  if (outbox.use.getState().sending) return
  clearTimeout(later)
  // The first time the sliders start from the preset that was on.
  const from = presets.find((p) => p.id === get().preset)?.knobs
  set({ preset, ...(preset === CUSTOM && from && !savedKnobs() && { knobs: from }) })
  redo()
}

let later = 0
/** Sliders send many values in a row, only the last one is worth rendering. */
export function turnKnobs(part: Partial<Knobs>) {
  if (outbox.use.getState().sending) return
  const knobs = { ...get().knobs, ...part }
  localStorage.setItem(KNOBS_KEY, JSON.stringify(knobs))
  set({ knobs })
  clearTimeout(later)
  // The old sound must not be sent with the new settings on the screen.
  if (get().phase === 'ready' || get().phase === 'working') {
    outbox.setInfo()
    later = window.setTimeout(redo, 350)
  }
}

function redo() {
  const { phase } = get()
  // While the sound is still being decoded, convert() will pick the new settings up itself.
  if (phase === 'ready' || (phase === 'working' && worker)) render(++turn)
}

async function render(mine: number, pcm?: Float32Array<ArrayBuffer>) {
  outbox.setInfo()
  set({ phase: 'working', error: '' })
  const { preset, knobs } = get()
  try {
    worker ??= new Worker(new URL('./worker.ts', import.meta.url), { type: 'module' })
    const blob = await ask(worker, { id: mine, knobs: preset === CUSTOM ? knobs : presets.find((p) => p.id === preset)?.knobs, pcm })
    if (mine !== turn) return
    const info = await upload(blob)
    if (mine !== turn) return
    outbox.setInfo(info)
    set({ phase: 'ready' })
  } catch (e) {
    // The recording is still in the worker, so another preset or a retry works.
    if (mine === turn) set({ phase: 'ready', error: errorText(e) })
  }
}

const ask = (w: Worker, job: Job) =>
  new Promise<Blob>((resolve, reject) => {
    const off = () => {
      w.removeEventListener('message', done)
      w.removeEventListener('error', broken)
    }
    const done = ({ data }: MessageEvent<Done>) => {
      if (data.id !== job.id) return
      off()
      if (data.blob) resolve(data.blob)
      else reject(new ApiError('INTERNAL'))
    }
    const broken = () => {
      off()
      reject(new ApiError('INTERNAL'))
    }
    w.addEventListener('message', done)
    w.addEventListener('error', broken)
    // Transferred, not copied.
    w.postMessage(job, job.pcm ? [job.pcm.buffer] : [])
  })

export const retry = redo
