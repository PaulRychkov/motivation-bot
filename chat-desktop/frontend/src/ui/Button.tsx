import type { LucideIcon } from 'lucide-react'
import type { ButtonHTMLAttributes } from 'react'

type Variant = 'primary' | 'tonal' | 'text'

const looks: Record<Variant, string> = {
  primary: 'bg-accent text-white active:opacity-90 disabled:bg-fill disabled:text-muted',
  tonal: 'bg-tint text-ink active:bg-pressed disabled:bg-fill disabled:text-muted',
  text: 'text-accent active:bg-pressed disabled:text-muted',
}

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant
  icon?: LucideIcon
  wide?: boolean
}

export default function Button({ variant = 'text', icon: Icon, wide, className = '', children, type = 'button', ...rest }: ButtonProps) {
  return (
    <button
      type={type}
      className={`focus-ring inline-flex min-h-12 items-center justify-center gap-2 rounded-ctl px-4 text-sub font-medium transition-colors duration-100 disabled:pointer-events-none md:min-h-9 ${looks[variant]} ${wide ? 'w-full' : ''} ${className}`}
      {...rest}
    >
      {Icon && <Icon size={18} aria-hidden />}
      {children}
    </button>
  )
}

interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  icon: LucideIcon
  label: string
  tone?: 'plain' | 'filled' | 'tonal' | 'dark'
}

const iconTones = {
  plain: 'text-ink active:bg-pressed disabled:text-muted',
  filled: 'bg-accent text-white active:opacity-90 disabled:bg-fill disabled:text-muted',
  tonal: 'bg-tint text-ink active:bg-pressed',
  dark: 'text-white active:bg-white/20 disabled:text-white/40',
}

export function IconButton({ icon: Icon, label, tone = 'plain', className = '', type = 'button', ...rest }: IconButtonProps) {
  return (
    <button
      type={type}
      aria-label={label}
      className={`focus-ring inline-flex h-12 w-12 shrink-0 items-center justify-center rounded-ctl transition-colors duration-100 disabled:pointer-events-none md:h-9 md:w-9 ${iconTones[tone]} ${className}`}
      {...rest}
    >
      <Icon size={24} aria-hidden className="md:h-5 md:w-5" />
    </button>
  )
}
