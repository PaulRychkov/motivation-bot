import { TriangleAlert, X } from 'lucide-react'
import { IconButton } from '../ui/Button'

export default function ProblemBar({ problem, onHide }: { problem: string; onHide: () => void }) {
  return (
    <div role="alert" className="flex shrink-0 items-center gap-3 border-t border-danger/30 bg-danger/10 py-2 pl-4 pr-1 text-sub text-ink">
      <TriangleAlert size={20} className="shrink-0 text-danger" aria-hidden />
      <p className="min-w-0 flex-1">{problem}</p>
      <IconButton icon={X} label="Скрыть ошибку" onClick={onHide} />
    </div>
  )
}
