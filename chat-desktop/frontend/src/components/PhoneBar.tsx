import { useEffect, useState } from 'react'

interface PhoneAccess {
  notify?: 'ok' | 'ask'
  battery?: 'ok' | 'ask'
  health: 'ok' | 'ask' | 'unavailable' | 'failed'
  usage: 'ok' | 'ask' | 'failed'
  error: string
}

function read(): PhoneAccess | null {
  const raw = window.ChatHost?.phoneState?.()
  if (!raw) return null
  try {
    return JSON.parse(raw) as PhoneAccess
  } catch {
    return null
  }
}

function request({ notify, battery, health, usage }: PhoneAccess): string {
  if (notify === 'ask') return 'Разреши боту присылать уведомления о сообщениях'
  if (battery === 'ask') return 'Разреши работу в фоне, чтобы сообщения приходили вовремя'
  if (health === 'ask' && usage === 'ask') return 'Разреши боту видеть сон, тренировки и экран'
  if (health === 'ask') return 'Разреши боту видеть сон и тренировки'
  if (usage === 'ask') return 'Разреши боту видеть время в приложениях'
  return ''
}

function trouble({ health, usage, error }: PhoneAccess): string {
  if (health === 'unavailable') return 'Нет Health Connect: сон и тренировки не передаются'
  if (health === 'failed' || usage === 'failed' || error) return 'Данные телефона не отправились, открой чат ещё раз'
  return ''
}

export default function PhoneBar() {
  const [access, setAccess] = useState(read)
  useEffect(() => {
    const refresh = () => setAccess(read())
    window.addEventListener('phone-state', refresh)
    document.addEventListener('visibilitychange', refresh)
    return () => {
      window.removeEventListener('phone-state', refresh)
      document.removeEventListener('visibilitychange', refresh)
    }
  }, [])
  if (!access) return null
  const ask = request(access)
  const text = ask || trouble(access)
  if (!text) return null
  return (
    <div data-testid="phone-bar" role="status" className="flex shrink-0 items-start gap-1 border-b border-line bg-tint pl-3 pr-1 text-cap text-ink">
      <p className="min-w-0 flex-1 py-2 tracking-tight">{text}</p>
      {ask && (
        <button type="button" onClick={() => window.ChatHost?.phoneAllow?.()} className="focus-ring relative z-10 -mb-3 flex min-h-11 min-w-11 shrink-0 items-start rounded-ctl px-1.5 py-2 font-semibold text-accent">
          Разрешить
        </button>
      )}
    </div>
  )
}
