import { AudioLines, ChevronDown } from 'lucide-react'
import { useEffect } from 'react'
import { OutboxView } from '../../outbox/OutboxView'
import { Voice as Player } from '../../outbox/Player'
import { Button } from '../../ui/Button'
import { attach, loadVoices, MAX_TEXT, outbox, pickVoice, speak, useTts } from './store'

const languages: Record<string, string> = { ru: 'Русский', uk: 'Українська', en: 'English' }
const speeds: [number, string][] = [
  [0.85, 'Медленно'],
  [1, 'Обычно'],
  [1.2, 'Быстро'],
]

export default function TtsView() {
  useEffect(attach, [])
  return (
    <OutboxView title="Озвучка" hint="Сначала напишите текст и нажмите «Озвучить»." outbox={outbox}>
      <Composer />
    </OutboxView>
  )
}

function Composer() {
  const { voices, voiceId, text, speed, busy, error } = useTts()
  const { info, sending } = outbox.use()
  const over = text.length > MAX_TEXT

  if (voices && !voices.length)
    return (
      <div className="composer">
        <div className="composer-body">
          <h2>Голоса не установлены</h2>
          <p className="muted">Выполните в папке проекта команду make voices: она скачает около 1 ГБ. Потом нажмите «Проверить».</p>
          <Button onClick={loadVoices}>Проверить</Button>
        </div>
      </div>
    )
  return (
    <div className="composer">
      <form
        className="tts"
        onSubmit={(e) => {
          e.preventDefault()
          speak()
        }}
      >
        <label className="field">
          <span>Текст</span>
          <textarea
            rows={5}
            value={text}
            disabled={sending}
            aria-invalid={over}
            placeholder="Напишите, что нужно сказать"
            onChange={(e) => useTts.setState({ text: e.target.value })}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) e.currentTarget.form?.requestSubmit()
            }}
          />
        </label>
        <p className="tts-note muted small">
          <span>Ударение можно подсказать плюсом: з+амок, зам+ок.</span>
          <span className={over ? 'error-text' : ''}>
            {text.length} из {MAX_TEXT}
          </span>
        </p>
        <div className="tts-row">
          <label className="field">
            <span>Голос</span>
            <span className="select">
            <select value={voiceId} disabled={!voices || sending} onChange={(e) => pickVoice(e.target.value)}>
              {[...new Set(voices?.map((v) => v.language))].map((lang) => (
                <optgroup key={lang} label={languages[lang] ?? lang}>
                  {voices?.filter((v) => v.language === lang).map((v) => (
                    <option key={v.id} value={v.id}>
                      {v.name}, {v.female ? 'женский' : 'мужской'}
                    </option>
                  ))}
                </optgroup>
              ))}
            </select>
            <ChevronDown size={18} aria-hidden />
            </span>
          </label>
          <fieldset className="periods" disabled={sending}>
            <legend>Скорость</legend>
            {speeds.map(([value, label]) => (
              <label key={value}>
                <input type="radio" name="speed" checked={speed === value} onChange={() => useTts.setState({ speed: value })} />
                <span>{label}</span>
              </label>
            ))}
          </fieldset>
        </div>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        {info ? (
          <Player key={info.id} info={info} />
        ) : (
          <Button type="submit" kind="primary" busy={busy} disabled={!voiceId || !text.trim() || over}>
            <AudioLines size={18} />
            Озвучить
          </Button>
        )}
      </form>
    </div>
  )
}
