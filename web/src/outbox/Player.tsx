import { Pause, Play } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { MediaInfo } from '../gen/tgtweaks/v1/protocol_pb'

const clock = (s: number) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, '0')}`

function usePlayer<T extends HTMLMediaElement>(duration: number) {
  const ref = useRef<T>(null)
  const [playing, setPlaying] = useState(false)
  const [at, setAt] = useState(0)
  useEffect(() => {
    if (!playing) return
    let frame = requestAnimationFrame(function tick() {
      setAt(ref.current?.currentTime ?? 0)
      frame = requestAnimationFrame(tick)
    })
    return () => cancelAnimationFrame(frame)
  }, [playing])
  const events = {
    onPlay: () => setPlaying(true),
    onPause: () => setPlaying(false),
    onEnded: () => {
      setPlaying(false)
      setAt(0)
    },
  }
  const toggle = () => {
    const el = ref.current
    if (el?.paused) el.play().catch(() => setPlaying(false))
    else el?.pause()
  }
  return { ref, playing, toggle, events, at, part: Math.min(1, at / Math.max(1, duration)) }
}

export function Voice({ info, file }: { info: MediaInfo; file?: File }) {
  const p = usePlayer<HTMLAudioElement>(info.durationSec)
  // Older Safari can't play Opus; the original file sounds the same.
  const [src, setSrc] = useState(`/api/media/${info.id}`)
  const spare = useRef('')
  useEffect(() => () => URL.revokeObjectURL(spare.current), [])
  // Pairs of levels: 50 bars fit a phone.
  const bars = Array.from({ length: 50 }, (_, i) => Math.max(info.waveform[i * 2] ?? 0, info.waveform[i * 2 + 1] ?? 0))
  return (
    <div className="voice">
      <audio
        ref={p.ref}
        src={src}
        {...p.events}
        onError={() => {
          if (file && !spare.current) setSrc((spare.current = URL.createObjectURL(file)))
        }}
      />
      <button type="button" className="play" aria-label={p.playing ? 'Пауза' : 'Прослушать'} onClick={p.toggle}>
        {p.playing ? <Pause size={22} fill="currentColor" /> : <Play size={22} fill="currentColor" />}
      </button>
      <div className="wave" aria-hidden>
        {bars.map((v, i) => (
          <i key={i} data-on={i / bars.length < p.part || undefined} style={{ height: `${10 + (v / 31) * 90}%` }} />
        ))}
      </div>
      <span className="muted">{clock(p.playing || p.at ? p.at : info.durationSec)}</span>
    </div>
  )
}

export function Round({ info }: { info: MediaInfo }) {
  const p = usePlayer<HTMLVideoElement>(info.durationSec)
  return (
    <button type="button" className="round" aria-label={p.playing ? 'Пауза' : 'Посмотреть кружок'} onClick={p.toggle}>
      <video ref={p.ref} src={`/api/media/${info.id}#t=0.01`} playsInline preload="auto" {...p.events} />
      <svg viewBox="0 0 100 100" aria-hidden>
        <circle cx="50" cy="50" r="48.5" pathLength={1} strokeDasharray={`${p.part} 1`} />
      </svg>
      {!p.playing && (
        <span className="round-play">
          <Play size={26} fill="currentColor" />
        </span>
      )}
      <span className="round-time">{clock(p.playing || p.at ? p.at : info.durationSec)}</span>
    </button>
  )
}
