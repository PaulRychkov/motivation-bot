import { CircleCheck, CircleMinus, CircleX, LoaderCircle } from 'lucide-react'
import type { Mark as MarkKind } from '../model/steps'

const labels: Record<MarkKind, string> = { running: 'идёт', done: 'готово', failed: 'ошибка', skipped: 'пропущено' }

export default function Mark({ mark }: { mark: MarkKind }) {
  const common = { size: 18, role: 'img', 'aria-label': labels[mark] }
  return (
    <span className="flex h-6 w-6 shrink-0 items-center justify-center">
      {mark === 'running' && <LoaderCircle {...common} className="animate-spin text-accent" />}
      {mark === 'done' && <CircleCheck {...common} className="text-success" />}
      {mark === 'failed' && <CircleX {...common} className="text-danger" />}
      {mark === 'skipped' && <CircleMinus {...common} className="text-muted" />}
    </span>
  )
}
