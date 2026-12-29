import { LogOut } from 'lucide-react'
import { Suspense, useEffect, useRef, useState } from 'react'
import { errorText } from './api/errors'
import { logout, useSession } from './api/session'
import { Login } from './auth/Login'
import type { Profile } from './gen/tgtweaks/v1/protocol_pb'
import { attachChats } from './chats/store'
import { services } from './services'
import { Avatar } from './ui/Avatar'
import { Button } from './ui/Button'

export function App() {
  const { auth, link } = useSession()
  // A short drop of the connection shouldn't flash a banner.
  const [lost, setLost] = useState(false)
  useEffect(() => {
    if (link === 'online') return setLost(false)
    const t = setTimeout(() => setLost(true), 1500)
    return () => clearTimeout(t)
  }, [link])

  return (
    <>
      {lost && (
        <div className="offline" role="status">
          Нет связи с сервером, переподключаюсь…
        </div>
      )}
      {!auth ? null : auth.state.case === 'ready' ? <Shell profile={auth.state.value} demo={auth.demo} /> : <Login auth={auth} />}
    </>
  )
}

function useHash() {
  const read = () => location.hash.replace(/^#\/?/, '')
  const [hash, set] = useState(read)
  useEffect(() => {
    const on = () => set(read())
    addEventListener('hashchange', on)
    return () => removeEventListener('hashchange', on)
  }, [])
  return hash
}

function Shell({ profile, demo }: { profile: Profile; demo: boolean }) {
  useEffect(attachChats, [])
  const hash = useHash()
  const active = services.find((s) => s.id === hash) ?? services[0]!
  const dialog = useRef<HTMLDialogElement>(null)
  const View = active.view
  return (
    <div className="shell">
      <nav className="rail" aria-label="Сервисы">
        <div className="brand">
          <img src="/icon.svg" alt="" width={28} height={28} />
          Tweaks
          {demo && <span className="demo">демо</span>}
        </div>
        <ul>
          {services.map((s) => (
            <li key={s.id}>
              <a href={`#/${s.id}`} className="rail-item" aria-current={s === active ? 'page' : undefined}>
                <s.icon size={20} />
                <span className={s.short && 'full'}>{s.title}</span>
                {s.short && <span className="short" aria-hidden>{s.short}</span>}
              </a>
            </li>
          ))}
        </ul>
        <button type="button" className="rail-item me" onClick={() => dialog.current?.showModal()}>
          <Avatar id={`u${profile.userId}`} name={profile.name} image={profile.avatar} size={28} />
          <span className="ellipsis">{profile.name}</span>
        </button>
      </nav>
      <Suspense fallback={<div className="loading-view" />}>
        <View />
      </Suspense>
      <Account ref={dialog} profile={profile} />
    </div>
  )
}

function Account({ ref, profile }: { ref: React.RefObject<HTMLDialogElement | null>; profile: Profile }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const out = async () => {
    setBusy(true)
    setError('')
    try {
      await logout()
    } catch (e) {
      setError(errorText(e))
      setBusy(false)
    }
  }
  return (
    <dialog ref={ref} className="dialog" aria-labelledby="account-title" onClick={(e) => e.target === e.currentTarget && ref.current?.close()}>
      <div className="dialog-body">
        <div className="person">
          <Avatar id={`u${profile.userId}`} name={profile.name} image={profile.avatar} size={48} />
          <div>
            <h2 id="account-title">{profile.name}</h2>
            {profile.username && <p className="muted">@{profile.username}</p>}
          </div>
        </div>
        <p className="muted">При выходе все метки в эфире остановятся, а сессия Telegram и данные аккаунта удалятся с сервера.</p>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        <div className="dialog-actions">
          <Button onClick={() => ref.current?.close()}>Закрыть</Button>
          <Button kind="danger" busy={busy} onClick={out}>
            <LogOut size={18} />
            Выйти
          </Button>
        </div>
      </div>
    </dialog>
  )
}
