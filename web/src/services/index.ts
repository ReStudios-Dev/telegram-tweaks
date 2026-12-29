import { AudioLines, Cake, MapPin, Mic, VenetianMask, type LucideIcon } from 'lucide-react'
import { lazy, type ComponentType } from 'react'

export type Service = { id: string; title: string; /** for the narrow tabs on phones */ short?: string; icon: LucideIcon; view: ComponentType }

/** The left menu. A new service is one more line here plus its own folder. */
export const services: Service[] = [
  { id: 'live', title: 'Лайв-метка', short: 'Метка', icon: MapPin, view: lazy(() => import('./live/LiveView')) },
  { id: 'media', title: 'Голос и кружки', short: 'Кружки', icon: Mic, view: lazy(() => import('./media/MediaView')) },
  { id: 'tts', title: 'Озвучка', icon: AudioLines, view: lazy(() => import('./tts/TtsView')) },
  { id: 'voice', title: 'Смена голоса', short: 'Голос', icon: VenetianMask, view: lazy(() => import('./voice/VoiceView')) },
  { id: 'birthdays', title: 'Дни рождения', short: 'Даты', icon: Cake, view: lazy(() => import('./birthdays/BirthdaysView')) },
]
