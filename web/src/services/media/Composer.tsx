import { Upload, X } from 'lucide-react'
import { useRef, useState, type DragEvent } from 'react'
import { MediaInfo_Kind } from '../../gen/tgtweaks/v1/protocol_pb'
import { Round, Voice } from '../../outbox/Player'
import { Button } from '../../ui/Button'
import { clearFile, outbox, pickFile, useMedia } from './store'

// Extensions help phones, which don't know the type of every audio file.
const ACCEPT = 'audio/*,video/*,.ogg,.oga,.opus,.m4a,.flac,.amr'

export function Composer() {
  const { file, progress, fileError } = useMedia()
  const { info, sending } = outbox.use()
  const [over, setOver] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const drop = (e: DragEvent) => {
    e.preventDefault()
    setOver(false)
    const f = e.dataTransfer.files[0]
    if (f) pickFile(f)
  }
  return (
    <div
      className="composer"
      data-over={over || undefined}
      onDragOver={(e) => {
        e.preventDefault()
        setOver(true)
      }}
      onDragLeave={(e) => e.currentTarget.contains(e.relatedTarget as Node) || setOver(false)}
      onDrop={drop}
    >
      <input
        ref={input}
        type="file"
        accept={ACCEPT}
        hidden
        onChange={(e) => {
          const f = e.target.files?.[0]
          e.target.value = '' // the same file can be picked again
          if (f) pickFile(f)
        }}
      />
      {!file ? (
        <div className="composer-body">
          <h2>Выберите файл</h2>
          <p className="muted">Звук станет голосовым сообщением, видео станет кружком: до минуты, кадр обрежется по центру.</p>
          <Button kind="primary" onClick={() => input.current?.click()}>
            <Upload size={18} />
            Выбрать файл
          </Button>
          <p className="muted small only-mouse">Или перетащите его сюда.</p>
          {fileError && (
            <p className="error" role="alert">
              {fileError}
            </p>
          )}
        </div>
      ) : !info ? (
        <div className="composer-body" role="status">
          <h2 className="ellipsis">{file.name}</h2>
          <progress value={progress < 1 ? progress : undefined} max={1} aria-label="Загрузка файла" />
          <p className="muted">{progress < 1 ? `Загружаю, ${Math.floor(progress * 100)}%` : 'Готовлю сообщение…'}</p>
          <Button onClick={clearFile}>
            <X size={18} />
            Отменить
          </Button>
        </div>
      ) : (
        <div className="composer-body">
          {info.kind === MediaInfo_Kind.ROUND ? <Round key={info.id} info={info} /> : <Voice key={info.id} info={info} file={file} />}
          <p className="muted small ellipsis file-name">{file.name}</p>
          {info.truncated && (
            <p className="small">{info.kind === MediaInfo_Kind.ROUND ? 'Взята первая минута: длиннее кружки не бывают.' : 'Взят первый час записи.'}</p>
          )}
          <Button disabled={sending} onClick={() => input.current?.click()}>
            Другой файл
          </Button>
        </div>
      )}
    </div>
  )
}
