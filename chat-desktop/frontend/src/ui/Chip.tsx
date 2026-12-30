import type { LucideIcon } from 'lucide-react'
import type { ButtonHTMLAttributes, ReactNode } from 'react'

type Tone = 'quiet' | 'outline'

interface ChipProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  selected?: boolean
  tone?: Tone
  icon?: LucideIcon
  trailing?: ReactNode
  dense?: boolean
}

const looks = {
  quiet: { on: 'bg-tint font-semibold text-accent ring-1 ring-inset ring-bright', off: 'bg-fill text-soft active:bg-pressed' },
  outline: { on: 'bg-tint text-accent ring-1 ring-inset ring-bright', off: 'bg-surface text-ink ring-1 ring-inset ring-mist active:bg-pressed' },
}

export default function Chip({ selected = false, tone = 'quiet', icon: Icon, trailing, dense = false, className = '', type = 'button', children, ...rest }: ChipProps) {
  const look = looks[tone][selected ? 'on' : 'off']
  return (
    <button type={type} className={`focus-ring group inline-flex h-12 shrink-0 items-center ${className}`} {...rest}>
      <span className={`inline-flex h-9 items-center whitespace-nowrap rounded-full text-sub font-medium transition-colors duration-100 ${dense ? 'gap-1 px-2.5' : 'gap-2 px-4'} ${look}`}>
        {Icon && <Icon size={18} aria-hidden className="shrink-0" />}
        {children}
        {trailing}
      </span>
    </button>
  )
}
