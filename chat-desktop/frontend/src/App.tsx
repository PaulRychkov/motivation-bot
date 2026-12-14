import { KeyRound, ListTree, LoaderCircle, MessageCircle } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { Api, Denied, findKey, keepKey } from './api'
import { useBack } from './back'
import Composer from './components/Composer'
import { ThreadList, ThreadTabs, UsageCard } from './components/Threads'
import Timeline from './components/Timeline'
import { cost } from './format'
import { addPage, applyEvent, emptyFeed, type Feed } from './timeline'
import type { ChatEvent, Message, Thread, Usage } from './types'

const dialog = 'dialog'
const detailsKey = 'chat_details'
const seenKey = 'chat_seen'
const summaryDelay = 1_500

const textOf = (e: unknown) => (e instanceof TypeError ? 'Нет связи с ботом' : e instanceof Error ? e.message : String(e))

function KeyScreen({ refused, onKey }: { refused: boolean; onKey: (key: string) => void }) {
  const [key, setKey] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (key.trim()) onKey(key.trim())
  }
  return (
    <div className="flex h-full items-center justify-center p-4">
      <form onSubmit={submit} className="card w-full max-w-sm space-y-3 p-5">
        <div className="flex items-center gap-2 font-semibold">
          <KeyRound size={18} className="text-primary" /> Ключ доступа
        </div>
        <input className="input" type="password" autoFocus value={key} onChange={(e) => setKey(e.target.value)} aria-label="Ключ доступа" />
        {refused && <p className="text-sm text-danger">Ключ не подошёл</p>}
        <button type="submit" className="btn-primary w-full">
          Войти
        </button>
      </form>
    </div>
  )
}

function readSeen(): Record<string, string> {
  try {
    return JSON.parse(window.localStorage.getItem(seenKey) ?? '{}') as Record<string, string>
  } catch {
    return {}
  }
}

function Chat({ api, onDenied }: { api: Api; onDenied: () => void }) {
  const [threads, setThreads] = useState<Thread[]>([])
  const [usage, setUsage] = useState<Usage | null>(null)
  const [feeds, setFeeds] = useState<Record<string, Feed>>({})
  const [current, setCurrent] = useState(dialog)
  const [waiting, setWaiting] = useState<Message[]>([])
  const [live, setLive] = useState(false)
  const [detailed, setDetailed] = useState(() => window.localStorage.getItem(detailsKey) !== 'short')
  const [seen, setSeen] = useState(readSeen)
  const [problem, setProblem] = useState('')
  const currentRef = useRef(current)
  currentRef.current = current

  const failed = useCallback(
    (e: unknown) => {
      if (e instanceof Denied) onDenied()
      else setProblem(textOf(e))
    },
    [onDenied],
  )
  const loadSummary = useCallback(async () => {
    const [list, spent] = await Promise.all([api.threads(), api.usage()])
    setThreads(list)
    setUsage(spent)
  }, [api])
  const loadThread = useCallback(
    async (thread: string, before?: string) => {
      const page = await api.page(thread, before)
      setFeeds((old) => ({ ...old, [thread]: addPage(old[thread] ?? emptyFeed, page, before !== undefined) }))
    },
    [api],
  )
  const refresh = useCallback(() => {
    Promise.all([loadSummary(), loadThread(currentRef.current)]).then(() => setProblem(''), failed)
  }, [loadSummary, loadThread, failed])

  useEffect(() => {
    let timer = 0
    const onEvent = (event: ChatEvent) => {
      setFeeds((old) => applyEvent(old, event))
      const { message } = event
      if (message?.role === 'user') {
        setWaiting((old) => {
          const index = old.findIndex((w) => w.content === (message.content ?? ''))
          return index < 0 ? old : old.filter((_, i) => i !== index)
        })
      }
      window.clearTimeout(timer)
      timer = window.setTimeout(() => void loadSummary().catch(() => undefined), summaryDelay)
    }
    const leave = api.listen(onEvent, (on) => {
      setLive(on)
      if (on) refresh()
    })
    refresh()
    return () => {
      leave()
      window.clearTimeout(timer)
    }
  }, [api, loadSummary, refresh])

  const lastOfCurrent = threads.find((t) => t.id === current)?.last_at ?? null
  useEffect(() => {
    if (!lastOfCurrent) return
    setSeen((old) => {
      if (old[current] === lastOfCurrent) return old
      const next = { ...old, [current]: lastOfCurrent }
      window.localStorage.setItem(seenKey, JSON.stringify(next))
      return next
    })
  }, [current, lastOfCurrent])

  const open = (id: string) => {
    setCurrent(id)
    loadThread(id).then(() => setProblem(''), failed)
  }
  const toggleDetails = () => {
    window.localStorage.setItem(detailsKey, detailed ? 'short' : 'full')
    setDetailed(!detailed)
  }
  const send = async (text: string, attachments: string[]) => {
    const now = new Date().toISOString()
    const own: Message = { id: `waiting-${now}`, role: 'user', content: text, origin: 'dialog', run_id: null, attachments, created_at: now }
    setWaiting((old) => [...old, own])
    try {
      await api.send(text, attachments)
      setProblem('')
      return true
    } catch (e) {
      setWaiting((old) => old.filter((w) => w.id !== own.id))
      failed(e)
      return false
    }
  }
  const openForm = async (kind: 'meal' | 'workout') => {
    await api.openForm(kind).then(() => setProblem(''), failed)
    await loadThread(dialog).catch(failed)
  }
  const press = async (form: string, act: string) => {
    await api.press(form, act).then((card) => {
      setProblem('')
      setFeeds((old) => applyEvent(old, { type: 'form', form: card }))
    }, failed)
  }

  const fresh = useCallback((t: Thread) => t.last_at !== null && Date.parse(t.last_at) > Date.parse(seen[t.id] ?? '1970-01-01'), [seen])
  useBack(current !== dialog, () => open(dialog))
  const thread = threads.find((t) => t.id === current)
  const feed = feeds[current]
  const list = { threads, current, fresh, onOpen: open }
  return (
    <div className="flex h-full">
      <aside className="hidden w-72 shrink-0 flex-col gap-3 border-r border-slate-200 bg-surface p-3 md:flex">
        <div className="flex items-center gap-2 px-2 pt-1 text-base font-semibold">
          <MessageCircle size={20} className="text-primary" /> Мотиватор
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto">
          <ThreadList {...list} />
        </div>
        {usage && <UsageCard usage={usage} />}
      </aside>
      <main className="flex min-w-0 flex-1 flex-col">
        <header className="border-b border-slate-200 bg-surface pt-[env(safe-area-inset-top)]">
          <div className="flex items-center gap-2.5 px-4 py-2.5">
            <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${live ? 'bg-success' : 'bg-danger'}`} aria-label={live ? 'на связи' : 'нет связи'} title={live ? 'На связи' : 'Нет связи'} />
            <div className="min-w-0 flex-1">
              <h1 className="truncate text-sm font-semibold">{thread?.title ?? 'Чат'}</h1>
              <p className="truncate text-xs text-muted">{thread?.about}</p>
            </div>
            {usage && <span className="shrink-0 text-xs text-muted md:hidden">{cost(usage.today.cost_usd)} сегодня</span>}
            <button type="button" aria-pressed={detailed} onClick={toggleDetails} className={`btn shrink-0 px-3 py-1.5 text-xs ${detailed ? 'bg-primary/10 text-primary-dark' : 'text-muted hover:bg-slate-100'}`}>
              <ListTree size={15} /> Подробно
            </button>
          </div>
          <div className="md:hidden">
            <ThreadTabs {...list} />
          </div>
        </header>
        {feed ? (
          <Timeline
            key={current}
            api={api}
            feed={feed}
            waiting={current === dialog ? waiting : []}
            dialog={current === dialog}
            detailed={detailed}
            onOlder={() => loadThread(current, feed.since ?? undefined).catch(failed)}
            onPress={press}
          />
        ) : (
          <div className="flex flex-1 items-center justify-center">
            <LoaderCircle className="animate-spin text-primary" aria-label="загрузка" />
          </div>
        )}
        {problem && (
          <p role="alert" className="border-t border-danger/20 bg-danger/10 px-4 py-2 text-center text-sm text-danger">
            {problem}
          </p>
        )}
        <div className={current === dialog ? '' : 'hidden'}>
          <Composer api={api} onSend={send} onForm={openForm} onProblem={setProblem} />
        </div>
        {current !== dialog && (
          <p className="border-t border-slate-200 bg-surface px-4 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-3 text-center text-xs text-muted">
            Фоновая работа бота: сюда нельзя писать, только смотреть
          </p>
        )}
      </main>
    </div>
  )
}

export default function App() {
  const [key, setKey] = useState<{ base: string; token: string } | null>(null)
  const [refused, setRefused] = useState(false)
  useEffect(() => {
    void findKey().then(setKey)
  }, [])
  const api = useMemo(() => (key?.token ? new Api(key.base, key.token) : null), [key])
  const denied = useCallback(() => setRefused(true), [])
  if (!key) return null
  if (!api || refused) {
    return (
      <KeyScreen
        refused={refused}
        onKey={(token) => {
          keepKey(token)
          setRefused(false)
          setKey({ ...key, token })
        }}
      />
    )
  }
  return <Chat api={api} onDenied={denied} />
}
