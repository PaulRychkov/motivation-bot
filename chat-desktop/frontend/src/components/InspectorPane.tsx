import { ArrowLeft, X } from 'lucide-react'
import type { Api } from '../api'
import { useBack } from '../back'
import type { Run } from '../types'
import { IconButton } from '../ui/Button'
import type { InspectorTarget } from './Inspector'
import { Inspector } from './views'

interface InspectorPaneProps {
  api: Api
  target: InspectorTarget
  known: Run | undefined
  onTarget: (target: InspectorTarget | null) => void
}

export const inspectorTitle = (target: InspectorTarget) => (target.stepId ? 'Шаг' : 'Что делал бот')

export const stepBack = (target: InspectorTarget): InspectorTarget | null => (target.back ? { runId: target.runId } : null)

export default function InspectorPane({ api, target, known, onTarget }: InspectorPaneProps) {
  useBack(true, () => onTarget(stepBack(target)))
  return (
    <aside data-testid="inspector" aria-label="Подробности" className="flex w-[360px] shrink-0 flex-col border-l border-line bg-canvas">
      <header className="flex h-14 shrink-0 items-center gap-1 border-b border-line px-2">
        {target.back && <IconButton icon={ArrowLeft} label="Назад" onClick={() => onTarget(stepBack(target))} />}
        <h2 className="min-w-0 flex-1 truncate px-2 text-body font-semibold">{inspectorTitle(target)}</h2>
        <IconButton icon={X} label="Закрыть подробности" onClick={() => onTarget(null)} />
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto">
        <Inspector api={api} target={target} known={known} onTarget={onTarget} />
      </div>
    </aside>
  )
}
