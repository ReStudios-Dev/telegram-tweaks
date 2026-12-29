import { plain, type Knobs } from './shift.ts'

export type Preset = { id: string; title: string; /** none: the one-way engine from dsp.ts */ knobs?: Knobs }

const make = (id: string, title: string, k: Partial<Knobs>): Preset => ({ id, title, knobs: { ...plain, ...k } })

export const CUSTOM = 'custom'

export const presets: Preset[] = [
  make('low', 'Ниже', { pitch: -4, size: 30 }),
  make('high', 'Выше', { pitch: 5, size: -30 }),
  make('giant', 'Великан', { pitch: -8, size: 60, speed: 95 }),
  make('toon', 'Мультяшка', { pitch: 9, size: -60, speed: 105, tone: 130 }),
  make('robot', 'Робот', { pitch: -2, tone: 0, metal: 55 }),
  make('alien', 'Пришелец', { pitch: 4, size: 45, tone: 170, metal: 30, echo: 25 }),
  make('whisper', 'Шёпот', { whisper: 100 }),
  make('radio', 'Рация', { radio: 100 }),
  { id: 'anon', title: 'Аноним' },
]
