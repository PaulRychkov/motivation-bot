import { CloudOff, LoaderCircle } from 'lucide-react'
import Button from '../ui/Button'

export function Loading() {
  return (
    <div className="flex flex-1 items-center justify-center bg-canvas">
      <LoaderCircle className="animate-[fade-in_150ms_ease_1s_both,spin_1s_linear_infinite] text-accent" aria-label="загрузка" />
    </div>
  )
}

export function LoadError({ problem, onRetry }: { problem: string; onRetry: () => void }) {
  return (
    <div role="alert" className="flex flex-1 flex-col items-center justify-center gap-3 bg-canvas px-8 text-center">
      <CloudOff size={40} className="text-muted" aria-hidden />
      <h2 className="text-body font-semibold">Чат не открылся</h2>
      <p className="max-w-xs text-sub text-soft">{problem}</p>
      <Button variant="primary" onClick={onRetry}>
        Повторить
      </Button>
    </div>
  )
}
