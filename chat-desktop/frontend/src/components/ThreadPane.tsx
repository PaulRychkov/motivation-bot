import { useState } from 'react'
import type { ThreadRow } from '../model/threads'
import type { Usage } from '../types'
import ThreadList from './ThreadList'
import UsageLine from './UsageLine'
import { UsagePanel } from './views'

interface ThreadPaneProps {
  rows: ThreadRow[]
  current: string
  usage: Usage | null
  onOpen: (id: string) => void
}

export default function ThreadPane({ rows, current, usage, onOpen }: ThreadPaneProps) {
  const [open, setOpen] = useState(false)
  return (
    <aside className="flex w-[280px] shrink-0 flex-col border-r border-line bg-surface">
      <div className="flex h-14 shrink-0 items-center px-4">
        <h1 className="text-title font-semibold">Мотиватор</h1>
      </div>
      <nav className="min-h-0 flex-1 overflow-y-auto" aria-label="Потоки">
        <ThreadList rows={rows} current={current} onOpen={onOpen} />
      </nav>
      {usage && (
        <div className="shrink-0 border-t border-line">
          {open && (
            <div className="max-h-[50vh] overflow-y-auto">
              <UsagePanel usage={usage} />
            </div>
          )}
          <UsageLine usage={usage} onOpen={() => setOpen(!open)} />
        </div>
      )}
    </aside>
  )
}
