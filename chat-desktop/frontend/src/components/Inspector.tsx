import { LoaderCircle } from 'lucide-react'
import type { Api } from '../api'
import { useRun } from '../hooks/useRun'
import type { Run } from '../types'
import Button from '../ui/Button'
import RunDetails from './RunDetails'
import StepDetails from './StepDetails'

export interface InspectorTarget {
  runId: string
  stepId?: string
  back?: boolean
}

interface InspectorProps {
  api: Api
  target: InspectorTarget
  known: Run | undefined
  onTarget: (target: InspectorTarget) => void
}

export const versionOf = (run: Run | undefined) => (run ? `${run.status}:${run.steps?.length ?? 0}:${run.finished_at ?? ''}:${run.last_at ?? ''}` : '')

export default function Inspector({ api, target, known, onTarget }: InspectorProps) {
  const { run, ready, loading, failed, retry } = useRun(api, target.runId, known, versionOf(known))
  if (loading) {
    return (
      <div className="flex items-center justify-center gap-2 p-8 text-sub text-muted" role="status">
        <LoaderCircle size={20} className="animate-spin text-accent" aria-hidden /> Загружаю подробности
      </div>
    )
  }
  if (failed || !run) {
    return (
      <div className="space-y-3 p-6 text-center">
        <p className="text-sub">Не удалось загрузить подробности.</p>
        <Button variant="tonal" onClick={retry}>
          Повторить
        </Button>
      </div>
    )
  }
  const step = target.stepId ? run.steps?.find((s) => s.id === target.stepId) : undefined
  return (
    <div data-ready={ready}>
      {step ? <StepDetails step={step} run={run} /> : <RunDetails run={run} onOpenStep={(stepId) => onTarget({ runId: run.id, stepId, back: true })} />}
    </div>
  )
}
