import type { ButtonHTMLAttributes } from 'react'

type Props = ButtonHTMLAttributes<HTMLButtonElement> & { kind?: 'primary' | 'plain' | 'danger'; busy?: boolean }

export function Button({ kind = 'plain', busy, disabled, className = '', children, ...rest }: Props) {
  return (
    <button type="button" {...rest} className={`btn btn-${kind} ${className}`} disabled={disabled || busy} aria-busy={busy}>
      {children}
      {busy && <span className="btn-busy" aria-hidden />}
    </button>
  )
}
