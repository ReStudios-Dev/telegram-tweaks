import { useEffect, useState } from 'react'

export function useNow(ms = 1000) {
  const [now, set] = useState(() => Date.now() / 1000)
  useEffect(() => {
    const t = setInterval(() => set(Date.now() / 1000), ms)
    return () => clearInterval(t)
  }, [ms])
  return now
}

export function left(expiresAt: bigint, now: number) {
  if (!expiresAt) return 'без ограничения'
  const s = Math.max(0, Number(expiresAt) - now)
  if (s < 60) return 'меньше минуты'
  const m = Math.ceil(s / 60)
  if (m < 60) return `ещё ${m} мин`
  return `ещё ${Math.floor(m / 60)} ч${m % 60 ? ` ${m % 60} мин` : ''}`
}

export function ago(at: bigint, now: number) {
  const s = Math.max(0, Math.floor(now - Number(at)))
  if (s < 5) return 'только что'
  if (s < 60) return `${s} с назад`
  const m = Math.floor(s / 60)
  return m < 60 ? `${m} мин назад` : `${Math.floor(m / 60)} ч назад`
}
