import { FileAudio, Lock, Mic, RotateCcw, SlidersHorizontal, Square, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { OutboxView } from '../../outbox/OutboxView'
import { Voice as Player } from '../../outbox/Player'
import { Button } from '../../ui/Button'
import { CUSTOM, presets } from './presets'
import { plain, type Knobs } from './shift'
import { attach, canRecord, choose, finish, level, MAX_SECONDS, outbox, pickFile, record, reset, retry, turnKnobs, useVoice } from './store'

export default function VoiceView() {
  useEffect(attach, [])
  return (
    <OutboxView title="Смена голоса" hint="Сначала запишите голос." outbox={outbox}>
      <Composer />
    </OutboxView>
  )
}

function Composer() {
  const { phase, preset, truncated, error } = useVoice()
  const { info, sending } = outbox.use()
  return (
    <div className="composer">
      <div className="composer-body changer">
        {phase === 'recording' ? (
          <Recording />
        ) : phase === 'working' ? (
          <div className="changer-top changer-result" role="status">
            <progress aria-label="Обработка" />
            <p className="muted">Меняю голос…</p>
          </div>
        ) : phase === 'ready' ? (
          <div className="changer-top changer-result">
            {info && <Player key={info.id} info={info} />}
            {truncated && <p className="small">Взяты первые 5 минут записи.</p>}
            {error && <Button onClick={retry}>Повторить</Button>}
          </div>
        ) : (
          <Start asking={phase === 'asking'} />
        )}
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        <fieldset className="periods presets" disabled={sending}>
          <legend>Каким голосом</legend>
          {presets.map((p) => (
            <label key={p.id}>
              <input type="radio" name="preset" checked={preset === p.id} onChange={() => choose(p.id)} />
              <span>{p.title}</span>
            </label>
          ))}
          <label>
            <input type="radio" name="preset" checked={preset === CUSTOM} onChange={() => choose(CUSTOM)} />
            <span>
              <SlidersHorizontal size={16} aria-hidden />
              Свой
            </span>
          </label>
        </fieldset>
        {preset === CUSTOM && <Sliders disabled={sending} />}
        {phase === 'ready' ? (
          <Button disabled={sending} onClick={() => reset()}>
            <RotateCcw size={18} />
            Записать заново
          </Button>
        ) : (
          <p className="muted small changer-note">
            <Lock size={16} aria-hidden />
            <span>
              {preset === 'anon'
                ? 'Речь собирается заново искусственным голосом: исходный из записи не восстановить, но слова слышны хуже.'
                : 'Оригинал остаётся в браузере и никуда не отправляется. Если важно, чтобы голос нельзя было вернуть обратно, выберите «Аноним».'}
            </span>
          </p>
        )}
      </div>
    </div>
  )
}

const signed = (n: number) => (n > 0 ? `+${n}` : `${n}`.replace('-', '−'))
const percent = (n: number) => `${n}%`
const sliders: { key: keyof Knobs; title: string; min: number; max: number; step: number; show: (n: number) => string }[] = [
  { key: 'pitch', title: 'Высота', min: -12, max: 12, step: 1, show: signed },
  { key: 'size', title: 'Размер', min: -100, max: 100, step: 5, show: signed },
  { key: 'speed', title: 'Скорость', min: 60, max: 150, step: 5, show: percent },
  { key: 'tone', title: 'Интонация', min: 0, max: 200, step: 10, show: percent },
  { key: 'whisper', title: 'Шёпот', min: 0, max: 100, step: 5, show: percent },
  { key: 'metal', title: 'Металл', min: 0, max: 100, step: 5, show: percent },
  { key: 'radio', title: 'Рация', min: 0, max: 100, step: 5, show: percent },
  { key: 'echo', title: 'Эхо', min: 0, max: 100, step: 5, show: percent },
]

function Sliders({ disabled }: { disabled: boolean }) {
  const knobs = useVoice((s) => s.knobs)
  const same = sliders.every(({ key }) => knobs[key] === plain[key])
  return (
    <fieldset className="knobs" disabled={disabled} aria-label="Настройки голоса">
      {sliders.map(({ key, title, min, max, step, show }) => (
        <label key={key}>
          <span>{title}</span>
          <input
            type="range"
            min={min}
            max={max}
            step={step}
            value={knobs[key]}
            aria-label={title}
            aria-valuetext={show(knobs[key])}
            onChange={(e) => turnKnobs({ [key]: e.target.valueAsNumber })}
          />
          <output>{show(knobs[key])}</output>
        </label>
      ))}
      <Button disabled={same} onClick={() => turnKnobs(plain)}>
        Сбросить
      </Button>
    </fieldset>
  )
}

function Start({ asking }: { asking: boolean }) {
  const input = useRef<HTMLInputElement>(null)
  const secure = `https://${location.host}/#/voice`
  return (
    <div className="changer-top">
      <input
        ref={input}
        type="file"
        accept="audio/*,.ogg,.oga,.opus,.m4a,.flac"
        hidden
        onChange={(e) => {
          const f = e.target.files?.[0]
          e.target.value = ''
          if (f) pickFile(f)
        }}
      />
      {canRecord ? (
        <>
          <button type="button" className="mic" aria-label="Начать запись" disabled={asking} onClick={record}>
            <Mic size={32} />
          </button>
          <p className="muted">{asking ? 'Разрешите доступ к микрофону' : 'Нажмите и говорите, до 5 минут'}</p>
        </>
      ) : window.isSecureContext ? (
        <p>Этот браузер не умеет записывать звук. Выберите готовый файл.</p>
      ) : (
        <>
          <p>Микрофон работает только на защищённой странице. Браузер предупредит о сертификате: он создан вашим же сервером, выберите «Всё равно перейти».</p>
          <a className="btn btn-primary" href={secure}>
            <Lock size={18} />
            Открыть защищённую
          </a>
        </>
      )}
      <Button disabled={asking} onClick={() => input.current?.click()}>
        <FileAudio size={18} />
        Готовая запись
      </Button>
    </div>
  )
}

const clock = (s: number) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`

function Recording() {
  const startedAt = useVoice((s) => s.startedAt)
  const button = useRef<HTMLButtonElement>(null)
  const [seconds, setSeconds] = useState(0)
  useEffect(() => {
    let smooth = 0
    let frame = requestAnimationFrame(function tick() {
      smooth = Math.max(level(), smooth * 0.9)
      button.current?.style.setProperty('--level', smooth.toFixed(3))
      setSeconds(Math.min(MAX_SECONDS, Math.floor((Date.now() - startedAt) / 1000)))
      frame = requestAnimationFrame(tick)
    })
    return () => cancelAnimationFrame(frame)
  }, [startedAt])
  return (
    <div className="changer-top">
      <button ref={button} type="button" className="mic" data-on aria-label="Закончить запись" onClick={finish}>
        <Square size={26} fill="currentColor" />
      </button>
      <p className="changer-time" role="timer">
        {clock(seconds)}
      </p>
      <Button onClick={() => reset()}>
        <X size={18} />
        Отменить
      </Button>
    </div>
  )
}
