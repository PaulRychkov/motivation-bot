import { CloudOff, LoaderCircle, TriangleAlert, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import type { Api } from '../api'
import AppBar from '../components/AppBar'
import BackgroundBar from '../components/BackgroundBar'
import Composer from '../components/Composer'
import ConnectionLine from '../components/ConnectionLine'
import Inspector, { type InspectorTarget } from '../components/Inspector'
import InspectorPane, { inspectorTitle, stepBack } from '../components/InspectorPane'
import Journal from '../components/Journal'
import PhoneBar from '../components/PhoneBar'
import ThreadPane from '../components/ThreadPane'
import ThreadTabs from '../components/ThreadTabs'
import Timeline from '../components/Timeline'
import UsagePanel from '../components/UsagePanel'
import { cost } from '../format'
import { dialog, useChat } from '../hooks/useChat'
import { useWide, useWider } from '../hooks/useMedia'
import type { JournalFilter } from '../model/journal'
import { threadRow } from '../model/threads'
import type { Run } from '../types'
import Button, { IconButton } from '../ui/Button'
import Page from '../ui/Page'

function Loading() {
  return (
    <div className="flex flex-1 items-center justify-center bg-canvas">
      <LoaderCircle className="animate-[fade-in_150ms_ease_1s_both,spin_1s_linear_infinite] text-accent" aria-label="загрузка" />
    </div>
  )
}

function LoadError({ problem, onRetry }: { problem: string; onRetry: () => void }) {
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

export default function ChatScreen({ api, onDenied }: { api: Api; onDenied: () => void }) {
  const chat = useChat(api, onDenied)
  const wide = useWide()
  const wider = useWider()
  const [filter, setFilter] = useState<JournalFilter>('all')
  const [target, setTarget] = useState<InspectorTarget | null>(null)
  const [usageOpen, setUsageOpen] = useState(false)
  const { threads, current, feeds, fresh, draft } = chat

  const thread = threads.find((t) => t.id === current)
  const feed = feeds[current]
  const background = thread ? !thread.writable : false
  const rows = useMemo(() => threads.map((t) => threadRow(t, fresh(t))), [threads, fresh])
  const known = useMemo(() => {
    const all: Record<string, Run> = {}
    for (const f of Object.values(feeds)) Object.assign(all, f.runs)
    return all
  }, [feeds])

  const openThread = (id: string) => {
    setTarget(null)
    chat.open(id)
  }
  const discuss = () => {
    if (draft.text.trim() === '') draft.setText(`«${thread?.title ?? 'Поток'}»: `)
    openThread(dialog)
  }
  const openStep = (runId: string, stepId: string) => setTarget({ runId, stepId })
  const older = () => chat.loadThread(current, feed?.since ?? undefined).catch(chat.failed)

  return (
    <div className="flex h-dvh bg-canvas">
      {wide && <ThreadPane rows={rows} current={current} usage={chat.usage} onOpen={openThread} />}
      <main className="flex min-w-0 flex-1 flex-col">
        <AppBar
          title={thread?.title ?? 'Чат'}
          about={thread?.about ?? ''}
          density={background ? null : chat.density}
          spent={!wide && chat.usage ? cost(chat.usage.today.cost_usd) : null}
          onDensity={chat.chooseDensity}
          onSpent={() => setUsageOpen(true)}
        >
          {!wide && <ThreadTabs rows={rows} current={current} onOpen={openThread} />}
        </AppBar>
        <ConnectionLine live={chat.live} />
        <PhoneBar />
        {!feed && (chat.problem ? <LoadError problem={chat.problem} onRetry={chat.refresh} /> : <Loading />)}
        {feed && background && <Journal key={current} feed={feed} filter={filter} onFilter={setFilter} onOlder={older} onOpenStep={openStep} />}
        {feed && !background && (
          <Timeline
            key={current}
            api={api}
            feed={feed}
            waiting={chat.waiting}
            density={chat.density}
            anchor={chat.anchor}
            onOlder={older}
            onPress={chat.press}
            onOpenStep={openStep}
            onWhy={(runId) => setTarget({ runId })}
          />
        )}
        {feed && chat.problem && (
          <div role="alert" className="flex shrink-0 items-center gap-3 border-t border-danger/30 bg-danger/10 py-2 pl-4 pr-1 text-sub text-ink">
            <TriangleAlert size={20} className="shrink-0 text-danger" aria-hidden />
            <p className="min-w-0 flex-1">{chat.problem}</p>
            <IconButton icon={X} label="Скрыть ошибку" onClick={() => chat.setProblem('')} />
          </div>
        )}
        {background ? <BackgroundBar onDiscuss={discuss} /> : <Composer draft={draft} onSend={chat.send} onForm={chat.openForm} />}
      </main>
      {target && wider && <InspectorPane api={api} target={target} known={known[target.runId]} onTarget={setTarget} />}
      {target && !wider && (
        <Page title={inspectorTitle(target)} onClose={() => setTarget(stepBack(target))}>
          <Inspector api={api} target={target} known={known[target.runId]} onTarget={setTarget} />
        </Page>
      )}
      {usageOpen && chat.usage && !wide && (
        <Page title="Расходы" onClose={() => setUsageOpen(false)}>
          <UsagePanel usage={chat.usage} />
        </Page>
      )}
    </div>
  )
}
