import { useState } from 'react'

export type Column = { label: string; /** full wording for the tooltip and screen readers */ full: string; value: number }

type Props = { title: string; columns: Column[]; unit: (n: number) => string; /** a vertical line, in columns from the left */ marker?: { at: number; label: string } }

/** One series, one colour: the title says what is counted. */
export function Columns({ title, columns, unit, marker }: Props) {
  const [active, setActive] = useState<number>()
  const top = Math.max(1, ...columns.map((c) => c.value))
  const peak = columns.findIndex((c) => c.value === top)
  const shown = active ?? peak
  return (
    <figure className="chart">
      <figcaption>{title}</figcaption>
      <div className="chart-plot" onPointerLeave={() => setActive(undefined)}>
        {marker && (
          <div className="chart-marker" style={{ left: `${(marker.at / columns.length) * 100}%` }} data-flip={marker.at / columns.length > 0.6 || undefined}>
            <span>{marker.label}</span>
          </div>
        )}
        <ul>
          {columns.map((c, i) => (
            <li
              key={c.label}
              tabIndex={0}
              aria-label={`${c.full}: ${unit(c.value)}`}
              data-on={active === i || undefined}
              onPointerEnter={() => setActive(i)}
              onPointerDown={() => setActive(i)}
              onFocus={() => setActive(i)}
              onBlur={() => setActive(undefined)}
            >
              <span className="chart-bar" style={{ height: `calc((100% - 22px) * ${c.value / top})` }} />
              <span className="chart-label" aria-hidden>
                {c.label}
              </span>
            </li>
          ))}
        </ul>
      </div>
      <p className="chart-note" aria-hidden>
        {active === undefined && 'Больше всего: '}
        {columns[shown]?.full}, <b>{unit(columns[shown]?.value ?? 0)}</b>
      </p>
    </figure>
  )
}
