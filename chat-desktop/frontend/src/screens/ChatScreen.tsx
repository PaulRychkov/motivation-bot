import { useEffect, useMemo, useRef, useState } from 'react'
import type { Api } from '../api'
import AppBar from '../components/AppBar'
import BackgroundBar from '../components/BackgroundBar'
import Composer from '../components/Composer'
import ConnectionLine from '../components/ConnectionLine'
import type { InspectorTarget } from '../components/Inspector'
import InspectorPane, { inspectorTitle, stepBack } from '../components/InspectorPane'
import { LoadError, Loading } from '../components/LoadStates'
import PhoneBar from '../components/PhoneBar'
import ProblemBar from '../components/ProblemBar'
import ThreadPane from '../components/ThreadPane'
import ThreadTabs from '../components/ThreadTabs'
import Timeline from '../components/Timeline'
import { Inspector, Journal, UsagePanel } from '../components/views'
import { cost } from '../format'
import { dialog, useChat } from '../hooks/useChat'
import { useWide, useWider } from '../hooks/useMedia'
import type { JournalFilter } from '../model/journal'
import { replyOf } from '../model/reply'
import { threadRow } from '../model/threads'
import type { Message, Run } from '../types'
import Page from '../ui/Page'

export default function ChatScreen({ api, onDenied }: { api: Api; onDenied: () => void }) {
  const chat = useChat(api, onDenied)
  const wide = useWide()
  const wider = useWider()
  const [filter, setFilter] = useState<JournalFilter>('all')
  const [target, setTarget] = useState<InspectorTarget | null>(null)
  const [usageOpen, setUsageOpen] = useState(false)
  const { threads, current, feeds, fresh, draft } = chat
  const input = useRef<HTMLTextAreaElement>(null)

  const thread = threads.find((t) => t.id === current)
  const feed = feeds[current]
  const background = thread ? !thread.writable : false
  const rows = useMemo(() => threads.map((t) => threadRow(t, fresh(t))), [threads, fresh])
  const known = useMemo(() => {
    const all: Record<string, Run> = {}
    for (const f of Object.values(feeds)) Object.assign(all, f.runs)
    return all
  }, [feeds])

  useEffect(() => {
    setTarget(null)
    setUsageOpen(false)
  }, [chat.jumps])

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
  const replyTo = (message: Message) => {
    draft.setReply(replyOf(message))
    input.current?.focus()
  }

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
            unsent={chat.unsent}
            sends={chat.sends + chat.jumps}
            density={chat.density}
            anchor={chat.anchor}
            onOlder={older}
            onReply={replyTo}
            onRetry={chat.retry}
            onDiscard={chat.discard}
            onPress={chat.press}
            onOpenStep={openStep}
            onWhy={(runId) => setTarget({ runId })}
          />
        )}
        {feed && chat.problem && <ProblemBar problem={chat.problem} onHide={() => chat.setProblem('')} />}
        {background ? <BackgroundBar onDiscuss={discuss} /> : <Composer draft={draft} input={input} onSend={chat.send} onForm={chat.openForm} />}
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
