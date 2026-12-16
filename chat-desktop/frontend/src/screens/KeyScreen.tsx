import { useState, type FormEvent } from 'react'
import Button from '../ui/Button'

export default function KeyScreen({ refused, onKey }: { refused: boolean; onKey: (key: string) => void }) {
  const [key, setKey] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (key.trim()) onKey(key.trim())
  }
  return (
    <div className="flex h-dvh items-center justify-center bg-canvas p-4">
      <form onSubmit={submit} className="w-full max-w-sm space-y-4 rounded-pop border border-line bg-surface p-6">
        <h1 className="text-title font-semibold">Ключ доступа</h1>
        <input
          type="password"
          autoFocus
          value={key}
          onChange={(e) => setKey(e.target.value)}
          aria-label="Ключ доступа"
          className="block min-h-12 w-full rounded-ctl border border-muted bg-surface px-3 text-body outline-none focus:border-accent focus:ring-2 focus:ring-accent"
        />
        {refused && <p className="text-sub text-ink">Ключ не подошёл</p>}
        <Button type="submit" variant="primary" wide>
          Войти
        </Button>
      </form>
    </div>
  )
}
