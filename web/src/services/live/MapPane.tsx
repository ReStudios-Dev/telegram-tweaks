import 'maplibre-gl/dist/maplibre-gl.css'
import { LocateFixed } from 'lucide-react'
import * as maplibregl from 'maplibre-gl'
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import type { Share } from '../../gen/tgtweaks/v1/protocol_pb'
import { same, setDraft, useLive, type Point } from './store'

// MapLibre looks for its worker next to its own file, which bundling breaks.
maplibregl.setWorkerUrl(workerUrl)

const dark = matchMedia('(prefers-color-scheme: dark)')
const calm = matchMedia('(prefers-reduced-motion: reduce)')
const style = () => `https://tiles.openfreemap.org/styles/${dark.matches ? 'dark' : 'positron'}`

const VIEW_KEY = 'tgtweaks.map'
type View = { lng: number; lat: number; zoom: number }
function savedView(): View {
  try {
    const v = JSON.parse(localStorage.getItem(VIEW_KEY) ?? '') as View
    if ([v.lng, v.lat, v.zoom].every(Number.isFinite)) return v
  } catch {
    /* first visit */
  }
  return { lng: 30.5234, lat: 50.4501, zoom: 10 }
}

const PIN = `<svg viewBox="0 0 36 46" width="36" height="46" aria-hidden="true"><path d="M18 45C14 37 2 29 2 17.5a16 16 0 0 1 32 0C34 29 22 37 18 45Z"/><circle cx="18" cy="17.5" r="6"/></svg>`

export default function MapPane({ shares }: { shares: Share[] }) {
  const box = useRef<HTMLDivElement>(null)
  const map = useRef<maplibregl.Map>(null)
  const pin = useRef<maplibregl.Marker>(null)
  const dots = useRef(new Map<string, maplibregl.Marker>())
  const { draft, focus } = useLive()
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    const v = savedView()
    let m: maplibregl.Map
    try {
      m = new maplibregl.Map({
        container: box.current!,
        style: style(),
        center: [v.lng, v.lat],
        zoom: v.zoom,
        dragRotate: false,
        pitchWithRotate: false,
        attributionControl: { compact: true },
        locale: { 'NavigationControl.ZoomIn': 'Приблизить', 'NavigationControl.ZoomOut': 'Отдалить', 'Map.Title': 'Карта' },
      })
    } catch (e) {
      console.error(e) // no WebGL
      setFailed(true)
      return
    }
    m.touchZoomRotate.disableRotation()
    m.addControl(new maplibregl.NavigationControl({ showCompass: false }), 'bottom-right')
    m.on('click', (e) => {
      const p = e.lngLat.wrap()
      setDraft({ lat: p.lat, lng: p.lng })
    })
    m.on('moveend', () => {
      const c = m.getCenter().wrap()
      localStorage.setItem(VIEW_KEY, JSON.stringify({ lng: c.lng, lat: c.lat, zoom: m.getZoom() }))
    })
    const restyle = () => m.setStyle(style())
    dark.addEventListener('change', restyle)
    map.current = m
    const known = dots.current
    return () => {
      dark.removeEventListener('change', restyle)
      m.remove()
      map.current = pin.current = null
      known.clear()
    }
  }, [])

  // The draggable pin is the draft.
  useEffect(() => {
    const m = map.current
    if (!m) return
    if (!draft) {
      pin.current?.remove()
      pin.current = null
      return
    }
    if (!pin.current) {
      const el = document.createElement('div')
      el.className = 'pin'
      el.innerHTML = PIN
      const marker = new maplibregl.Marker({ element: el, anchor: 'bottom', draggable: true }).setLngLat(draft).addTo(m)
      marker.on('dragend', () => {
        const p = marker.getLngLat().wrap()
        setDraft({ lat: p.lat, lng: p.lng })
      })
      pin.current = marker
    } else pin.current.setLngLat(draft)
  }, [draft])

  useEffect(() => {
    const p = useLive.getState().draft
    const m = map.current
    if (!focus || !p || !m) return
    m.easeTo({ center: p, zoom: Math.max(m.getZoom(), 14), duration: calm.matches ? 0 : 500 })
  }, [focus])

  // Pulsing dots are what the recipients see right now.
  useEffect(() => {
    const m = map.current
    if (!m) return
    const seen = new Set<string>()
    for (const s of shares) {
      if (!s.point) continue
      seen.add(s.id)
      const old = dots.current.get(s.id)
      if (old) {
        old.setLngLat(s.point)
        continue
      }
      const el = document.createElement('div')
      el.className = 'here'
      el.title = s.chatTitle
      dots.current.set(s.id, new maplibregl.Marker({ element: el }).setLngLat(s.point).addTo(m))
    }
    for (const [id, marker] of dots.current)
      if (!seen.has(id)) {
        marker.remove()
        dots.current.delete(id)
      }
  }, [shares])

  return (
    <div className="map">
      <div ref={box} className="map-canvas" />
      {failed && <p className="map-failed">Карта не запустилась: браузеру нужен WebGL. Точку можно задать координатами.</p>}
      <Coordinates draft={draft} />
    </div>
  )
}

export function parsePoint(s: string): Point | undefined {
  // "50.45, 30.52", "50,45 30,52" and coordinates inside a pasted map link
  const m = s.match(/(-?\d{1,2}\.\d+)\s*[,;/ ]\s*(-?\d{1,3}\.\d+)/) ?? s.match(/^\s*(-?\d{1,2}(?:[.,]\d+)?)[;\s]+(-?\d{1,3}(?:[.,]\d+)?)\s*$/)
  if (!m) return
  const [lat, lng] = [m[1]!, m[2]!].map((x) => Number(x.replace(',', '.'))) as [number, number]
  if (Math.abs(lat) <= 90 && Math.abs(lng) <= 180) return { lat, lng }
}

function Coordinates({ draft }: { draft?: Point }) {
  const text = draft ? `${draft.lat.toFixed(5)}, ${draft.lng.toFixed(5)}` : ''
  const [value, setValue] = useState(text)
  const [error, setError] = useState('')
  const [locating, setLocating] = useState(false)
  useEffect(() => {
    setValue(text)
    setError('')
  }, [text])

  const apply = () => {
    if (!value.trim() || value === text) return setValue(text)
    const p = parsePoint(value)
    if (!p) return setError('Нужны широта и долгота, например 50.4501, 30.5234')
    setError('')
    if (!same(p, draft)) setDraft(p, true)
  }
  const locate = () => {
    if (!navigator.geolocation) return setError('Браузер не умеет определять место.')
    setLocating(true)
    navigator.geolocation.getCurrentPosition(
      (g) => {
        setLocating(false)
        setDraft({ lat: g.coords.latitude, lng: g.coords.longitude }, true)
      },
      (e) => {
        setLocating(false)
        setError(e.code === e.PERMISSION_DENIED ? 'Разрешите доступ к геопозиции в настройках браузера.' : 'Не удалось определить место.')
      },
      { enableHighAccuracy: true, timeout: 10_000 },
    )
  }
  return (
    <form
      className="coords"
      onSubmit={(e: FormEvent) => {
        e.preventDefault()
        apply()
      }}
    >
      <div className="coords-bar">
        <input
          value={value}
          aria-label="Координаты точки"
          aria-invalid={!!error}
          placeholder="Вставьте координаты"
          onChange={(e) => setValue(e.target.value)}
          onBlur={apply}
        />
        <button type="button" className="icon-btn" aria-label="Моё место" title="Моё место" disabled={locating} onClick={locate}>
          <LocateFixed size={18} className={locating ? 'blink' : ''} />
        </button>
      </div>
      {error && (
        <p className="coords-error" role="alert">
          {error}
        </p>
      )}
    </form>
  )
}
