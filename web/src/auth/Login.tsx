import QRCode from 'qrcode'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { errorText } from '../api/errors'
import { useSession } from '../api/session'
import { socket, type Payload } from '../api/socket'
import { WaitCode_Channel, type AuthState } from '../gen/tgtweaks/v1/protocol_pb'
import { Button } from '../ui/Button'

const sentTo: Record<WaitCode_Channel, string> = {
  [WaitCode_Channel.UNSPECIFIED]: 'Telegram отправил код.',
  [WaitCode_Channel.APP]: 'Код пришёл в приложение Telegram на другом устройстве.',
  [WaitCode_Channel.SMS]: 'Код пришёл в SMS.',
  [WaitCode_Channel.CALL]: 'Сейчас позвонит Telegram и продиктует код.',
  [WaitCode_Channel.EMAIL]: 'Код пришёл на почту, привязанную к аккаунту.',
}

export function Login({ auth }: { auth: AuthState }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const link = useSession((s) => s.link)

  // Every step ends with a new state from the server.
  useEffect(() => {
    setBusy(false)
    setError(auth.error ? errorText(auth.error) : '')
  }, [auth])
  useEffect(() => {
    if (link !== 'online') setBusy(false)
  }, [link])

  async function send(p: Payload) {
    setBusy(true)
    setError('')
    try {
      await socket.request(p)
    } catch (e) {
      setBusy(false)
      setError(errorText(e))
    }
  }
  const step = auth.state
  const back = () => send({ case: 'cancelLogin', value: {} })

  return (
    <main className="login">
      <div className="login-box">
        <div className="brand brand-lg">
          <img src="/icon.svg" alt="" width={36} height={36} />
          Tweaks
        </div>
        {step.case === 'waitCode' ? (
          <Step
            key="code"
            title="Введите код"
            text={sentTo[step.value.channel]}
            label="Код из Telegram"
            inputProps={{ inputMode: 'numeric', autoComplete: 'one-time-code', maxLength: step.value.length || 10, className: 'code' }}
            autoSubmit={step.value.length}
            action="Продолжить"
            {...{ busy, error, back }}
            onSubmit={(code) => send({ case: 'submitCode', value: { code } })}
          />
        ) : step.case === 'waitPassword' ? (
          <Step
            key="password"
            title="Облачный пароль"
            text={step.value.hint ? `На аккаунте включена двухэтапная проверка. Подсказка: ${step.value.hint}` : 'На аккаунте включена двухэтапная проверка.'}
            label="Пароль"
            inputProps={{ type: 'password', autoComplete: 'current-password' }}
            action="Войти"
            {...{ busy, error, back }}
            onSubmit={(password) => send({ case: 'submitPassword', value: { password } })}
          />
        ) : step.case === 'waitQr' ? (
          <Qr url={step.value.url} back={back} busy={busy} />
        ) : (
          <>
            <Step
              key="phone"
              title="Вход через Telegram"
              text="Аккаунт в Tweaks создастся сам и будет привязан к вашему Telegram."
              label="Номер телефона"
              inputProps={{ type: 'tel', autoComplete: 'tel', placeholder: '+380 50 123 45 67' }}
              action="Получить код"
              {...{ busy, error }}
              onSubmit={(phone) => send({ case: 'startPhoneLogin', value: { phone } })}
            />
            <Button className="wide" disabled={busy} onClick={() => send({ case: 'startQrLogin', value: {} })}>
              Войти по QR-коду
            </Button>
          </>
        )}
        {auth.demo ? (
          <p className="login-note">Это демо: Telegram не подключён. Подойдёт любой номер, код 12345. Номер с двойкой на конце попросит пароль demo.</p>
        ) : (
          <p className="login-note">Tweaks появится в Telegram в разделе «Устройства». Отключить его можно там или кнопкой «Выйти».</p>
        )}
      </div>
    </main>
  )
}

type StepProps = {
  title: string
  text: string
  label: string
  action: string
  busy: boolean
  error: string
  autoSubmit?: number
  inputProps: React.InputHTMLAttributes<HTMLInputElement>
  onSubmit: (v: string) => void
  back?: () => void
}

function Step({ title, text, label, action, busy, error, autoSubmit, inputProps, onSubmit, back }: StepProps) {
  const [value, setValue] = useState('')
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (!error) return
    input.current?.focus()
    input.current?.select()
  }, [error])
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (value.trim() && !busy) onSubmit(value)
  }
  return (
    <form className="step" onSubmit={submit}>
      <h1>{title}</h1>
      <p className="muted">{text}</p>
      <label className="field">
        <span>{label}</span>
        <input
          ref={input}
          autoFocus
          {...inputProps}
          value={value}
          aria-invalid={!!error}
          aria-describedby="login-error"
          onChange={(e) => {
            const v = e.target.value
            setValue(v)
            if (autoSubmit && v.length === autoSubmit && v.length > value.length && !busy) onSubmit(v)
          }}
        />
      </label>
      <p id="login-error" className="error" role="alert">
        {error}
      </p>
      <Button type="submit" kind="primary" className="wide" busy={busy} disabled={!value.trim()}>
        {action}
      </Button>
      {back && (
        <Button className="wide" onClick={back}>
          Назад
        </Button>
      )}
    </form>
  )
}

function Qr({ url, back, busy }: { url: string; back: () => void; busy: boolean }) {
  const [svg, setSvg] = useState('')
  useEffect(() => {
    let live = true
    QRCode.toString(url, { type: 'svg', margin: 0, errorCorrectionLevel: 'M' }).then((s) => live && setSvg(s))
    return () => void (live = false)
  }, [url])
  return (
    <div className="step">
      <h1>Вход по QR-коду</h1>
      <p className="muted">В Telegram на телефоне откройте «Настройки», «Устройства», «Подключить устройство» и наведите камеру.</p>
      <div className="qr" role="img" aria-label="QR-код для входа" dangerouslySetInnerHTML={{ __html: svg }} />
      <Button className="wide" onClick={back} disabled={busy}>
        Войти по номеру
      </Button>
    </div>
  )
}
