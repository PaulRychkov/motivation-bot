import { useEffect, useState } from 'react'
import Button from '../ui/Button'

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
    <div data-testid="phone-bar" role="status" className="flex min-h-12 shrink-0 items-center gap-2 border-b border-line bg-tint py-1 pl-4 pr-1 text-sub text-ink">
      <p className="min-w-0 flex-1">{text}</p>
      {ask && <Button onClick={() => window.ChatHost?.phoneAllow?.()}>Разрешить</Button>}
    </div>
  )
}
