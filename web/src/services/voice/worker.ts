import { analyse, anonymous, synthesise, wav, type Sketch } from './dsp'
import { change, listen, type Knobs, type Voice } from './shift'

export type Job = { id: number; pcm?: Float32Array; /** none: the one-way engine */ knobs?: Knobs }
export type Done = { id: number; blob?: Blob; error?: boolean }

// The recording lives here, in the memory of the page, until another one or reset().
let pcm: Float32Array | undefined
let voice: Voice | undefined
let sketch: Sketch | undefined

onmessage = ({ data }: MessageEvent<Job>) => {
  const reply = (d: Done) => postMessage(d)
  try {
    if (data.pcm) {
      pcm = data.pcm
      voice = sketch = undefined
    }
    if (!pcm) throw new Error('nothing to do')
    const out = data.knobs ? change((voice ??= listen(pcm)), data.knobs) : synthesise((sketch ??= analyse(pcm)), anonymous)
    reply({ id: data.id, blob: wav(out) })
  } catch {
    reply({ id: data.id, error: true })
  }
}
