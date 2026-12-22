import type { ReactNode } from 'react'

interface RowProps {
  leading?: ReactNode
  title: ReactNode
  text?: ReactNode
  caption?: ReactNode
  trailing?: ReactNode
  selected?: boolean
  centered?: boolean
  onClick?: () => void
  label?: string
  testId?: string
  below?: ReactNode
  expanded?: boolean
}

export default function Row({ leading, title, text, caption, trailing, selected, centered, onClick, label, testId, below, expanded }: RowProps) {
  const muted = selected ? 'text-soft' : 'text-muted'
  const align = centered ? 'items-center' : 'items-start'
  const body = (
    <>
      {leading && <span className={`flex shrink-0 pl-4 ${centered ? 'items-center' : 'items-start pt-3'}`}>{leading}</span>}
      <span className={`flex min-w-0 flex-1 ${align} gap-3 border-b border-line py-3 pr-4 group-last:border-b-0 ${leading ? 'pl-3' : 'pl-4'}`}>
        <span className="min-w-0 flex-1">
          <span className="block text-body">{title}</span>
          {text && <span className={`block text-sub ${muted}`}>{text}</span>}
          {caption && <span className={`block text-cap ${muted}`}>{caption}</span>}
        </span>
        {trailing}
      </span>
    </>
  )
  const base = `flex min-h-12 w-full items-stretch text-left ${selected ? 'bg-tint' : 'bg-surface'}`
  return (
    <li className="group" data-testid={testId}>
      {onClick ? (
        <button type="button" aria-label={label} aria-current={selected || undefined} aria-expanded={expanded} onClick={onClick} className={`${base} focus-ring press`}>
          {body}
        </button>
      ) : (
        <div className={base}>{body}</div>
      )}
      {below}
    </li>
  )
}
