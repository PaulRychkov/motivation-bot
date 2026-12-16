import { useState } from 'react'
import type { ThreadRow } from '../model/threads'
import type { Usage } from '../types'
import Sheet from '../ui/Sheet'
import ThreadList from './ThreadList'
import UsagePanel, { UsageLine } from './UsagePanel'

interface ThreadsSheetProps {
  rows: ThreadRow[]
  current: string
  usage: Usage | null
  onOpen: (id: string) => void
  onClose: () => void
}

export default function ThreadsSheet({ rows, current, usage, onOpen, onClose }: ThreadsSheetProps) {
  const [view, setView] = useState<'threads' | 'usage'>('threads')
  if (view === 'usage' && usage) {
    return (
      <Sheet title="Расходы" onClose={onClose} onBack={() => setView('threads')}>
        <UsagePanel usage={usage} />
      </Sheet>
    )
  }
  return (
    <Sheet title="Потоки" onClose={onClose} footer={usage ? <UsageLine usage={usage} onOpen={() => setView('usage')} /> : undefined}>
      <ThreadList
        rows={rows}
        current={current}
        onOpen={(id) => {
          onOpen(id)
          onClose()
        }}
      />
    </Sheet>
  )
}
