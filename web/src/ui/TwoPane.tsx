import { useState, type ReactNode } from 'react'
import { Button } from './Button'

type Props = {
  /** how many chats are picked, and what the button on phones offers next */
  count: number
  next: string
  list: (show: () => void) => ReactNode
  stage: (back: () => void) => ReactNode
}

/** Chats plus a workspace. Phones show one at a time, desktops show both. */
export function TwoPane({ count, next, list, stage }: Props) {
  const [screen, setScreen] = useState<'list' | 'stage'>(count ? 'stage' : 'list')
  return (
    <div className="panes" data-screen={screen}>
      {list(() => setScreen('stage'))}
      {count > 0 && screen === 'list' && (
        <div className="picked">
          <Button kind="primary" className="wide" onClick={() => setScreen('stage')}>
            {next}, выбрано: {count}
          </Button>
        </div>
      )}
      <section className="stage" aria-label="Рабочая область">
        {stage(() => setScreen('list'))}
      </section>
    </div>
  )
}
