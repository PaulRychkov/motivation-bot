import { LoaderCircle, TriangleAlert } from 'lucide-react'
import { useMemo, useState } from 'react'
import type { Api } from '../api'
import AppBar from '../components/AppBar'
import BackgroundBar from '../components/BackgroundBar'
import Composer from '../components/Composer'
import ConnectionLine from '../components/ConnectionLine'
import Inspector, { type InspectorTarget } from '../components/Inspector'
import InspectorPane, { inspectorTitle, stepBack } from '../components/InspectorPane'
import Journal from '../components/Journal'
import ThreadPane from '../components/ThreadPane'
import ThreadsSheet from '../components/ThreadsSheet'
import Timeline from '../components/Timeline'
import { dialog, useChat } from '../hooks/useChat'
import { useWide, useWider } from '../hooks/useMedia'
import type { JournalFilter } from '../model/journal'
import { threadRow } from '../model/threads'
import type { Run } from '../types'
import Page from '../ui/Page'

function Loading() {
  return (
    <div className="flex flex-1 items-center justify-center bg-surface">
      <LoaderCircle className="animate-[fade-in_150ms_ease_1s_both,spin_1s_linear_infinite] text-accent" aria-label="загрузка" />
    </div>
  )
}

export default function ChatScreen({ api, onDenied }: { api: Api; onDenied: () => void }) {
  const chat = useChat(api, onDenied)
  const wide = useWide()
  const wider = useWider()
  const [sheet, setSheet] = useState(false)
  const [filter, setFilter] = useState<JournalFilter>('all')
  const [target, setTarget] = useState<InspectorTarget | null>(null)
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
    <div className="flex h-dvh bg-surface">
      {wide && <ThreadPane rows={rows} current={current} usage={chat.usage} onOpen={openThread} />}
      <main className="flex min-w-0 flex-1 flex-col">
        <AppBar
          title={thread?.title ?? 'Чат'}
          about={thread?.about ?? ''}
          otherUnread={rows.some((r) => r.unread)}
          background={background}
          density={chat.density}
          filter={filter}
          onDensity={chat.chooseDensity}
          onFilter={setFilter}
          onThreads={() => setSheet(true)}
        />
        <ConnectionLine live={chat.live} />
        {!feed && <Loading />}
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
        {chat.problem && (
          <p role="alert" className="flex shrink-0 items-start gap-2 border-t border-line bg-fill px-4 py-2 text-sub text-ink">
            <TriangleAlert size={18} className="mt-0.5 shrink-0 text-danger" aria-hidden />
            {chat.problem}
          </p>
        )}
        {background ? <BackgroundBar onDiscuss={discuss} /> : <Composer draft={draft} onSend={chat.send} onForm={chat.openForm} />}
      </main>
      {target && wider && <InspectorPane api={api} target={target} known={known[target.runId]} onTarget={setTarget} />}
      {target && !wider && (
        <Page title={inspectorTitle(target)} onClose={() => setTarget(stepBack(target))}>
          <Inspector api={api} target={target} known={known[target.runId]} onTarget={setTarget} />
        </Page>
      )}
      {sheet && !wide && <ThreadsSheet rows={rows} current={current} usage={chat.usage} onOpen={openThread} onClose={() => setSheet(false)} />}
    </div>
  )
}
