import type { ChatEvent, FormCard, Page, Run, Thread, Usage } from './types'

interface Desktop {
  main?: { App?: { Address?: () => Promise<string>; Token?: () => Promise<string>; OpenLink?: (url: string) => Promise<void> } }
}

declare global {
  interface Window {
    go?: Desktop
    ChatHost?: {
      token: () => string
      openLink?: (url: string) => void
      phoneState?: () => string
      phoneAllow?: () => void
    }
  }
}

export const pageSize = 40

const storedKey = 'chat_token'
const silence = 45_000
const pause = 2_000

export class Denied extends Error {}
export class Refused extends Error {}

const refusals = [400, 413]
const sendPatience = 30_000

export const unreachable = (e: unknown) => e instanceof TypeError || (e instanceof DOMException && e.name === 'TimeoutError')

export async function findKey(): Promise<{ base: string; token: string }> {
  const desktop = window.go?.main?.App
  if (desktop?.Address && desktop.Token) {
    return { base: `${(await desktop.Address()).replace(/\/$/, '')}/`, token: await desktop.Token() }
  }
  if (window.ChatHost) return { base: './', token: window.ChatHost.token() }
  return { base: './', token: window.localStorage.getItem(storedKey) ?? '' }
}

export function keepKey(token: string): void {
  window.localStorage.setItem(storedKey, token)
}

export function openLink(url: string): void {
  if (window.go?.main?.App?.OpenLink) void window.go.main.App.OpenLink(url)
  else if (window.ChatHost?.openLink) window.ChatHost.openLink(url)
  else window.open(url, '_blank', 'noopener')
}

export class Api {
  private pictures = new Map<string, Promise<string>>()

  constructor(
    private base: string,
    private token: string,
  ) {}

  private async ask(path: string, init: RequestInit = {}): Promise<Response> {
    const res = await fetch(`${this.base}api/${path}`, { ...init, headers: { ...init.headers, Authorization: `Bearer ${this.token}` } })
    if (res.status === 401) throw new Denied('ключ не подошёл')
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as { error?: { message?: string } } | null
      const Failure = refusals.includes(res.status) ? Refused : Error
      throw new Failure(body?.error?.message ?? `ошибка ${res.status}`)
    }
    return res
  }

  private async read<T>(path: string): Promise<T> {
    return (await this.ask(path)).json() as Promise<T>
  }

  private async write<T>(path: string, body: unknown, signal?: AbortSignal): Promise<T> {
    const res = await this.ask(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal })
    return res.json() as Promise<T>
  }

  async threads(): Promise<Thread[]> {
    return (await this.read<{ threads: Thread[] }>('threads')).threads
  }

  async page(thread: string, before?: string): Promise<Page> {
    const query = new URLSearchParams({ limit: String(pageSize) })
    if (before) query.set('before', before)
    const page = await this.read<Partial<Page>>(`threads/${thread}?${query}`)
    return { messages: page.messages ?? [], runs: page.runs ?? [] }
  }

  usage(): Promise<Usage> {
    return this.read('usage')
  }

  send(text: string, attachments: string[], replyTo: string | null): Promise<{ sent_at: string }> {
    return this.write('messages', { text, attachments, reply_to: replyTo ?? undefined }, AbortSignal.timeout(sendPatience))
  }

  openForm(kind: 'meal' | 'workout'): Promise<FormCard> {
    return this.write('forms', { kind })
  }

  answer(data: string): Promise<unknown> {
    return this.write('buttons', { data })
  }

  press(form: string, act: string): Promise<FormCard> {
    return this.write(`forms/${form}/press`, { act })
  }

  async run(id: string): Promise<Run> {
    const body = await this.read<Run & { run?: Run }>(`runs/${id}`)
    return body.run ?? body
  }

  async upload(photo: Blob, signal?: AbortSignal): Promise<string> {
    const res = await this.ask('attachments', { method: 'POST', headers: { 'Content-Type': photo.type || 'image/jpeg' }, body: photo, signal })
    return ((await res.json()) as { id: string }).id
  }

  private fetchPicture(id: string, thumb: boolean): Promise<string> {
    const query = thumb ? '?size=thumb' : ''
    return this.ask(`attachments/${id}${query}`)
      .then((res) => res.blob())
      .then((blob) => URL.createObjectURL(blob))
  }

  picture(id: string, thumb = false): Promise<string> {
    const key = thumb ? `${id}:thumb` : id
    let found = this.pictures.get(key)
    if (!found) {
      found = thumb ? this.fetchPicture(id, true).catch(() => this.picture(id)) : this.fetchPicture(id, false)
      found.catch(() => this.pictures.delete(key))
      this.pictures.set(key, found)
    }
    return found
  }

  listen(onEvent: (e: ChatEvent) => void, onState: (live: boolean) => void): () => void {
    let stopped = false
    let current: AbortController | null = null
    let heard = 0
    const watch = window.setInterval(() => {
      if (current && Date.now() - heard > silence) current.abort()
    }, 5_000)
    const wake = () => {
      if (document.visibilityState === 'visible' && Date.now() - heard > silence / 2) current?.abort()
    }
    document.addEventListener('visibilitychange', wake)
    const drop = () => current?.abort()
    window.addEventListener('offline', drop)

    const follow = async () => {
      current = new AbortController()
      heard = Date.now()
      const res = await this.ask('events', { signal: current.signal })
      if (!res.body) throw new Error('нет потока событий')
      const reader = res.body.getReader()
      const decoder = new TextDecoder()
      let rest = ''
      for (;;) {
        const { value, done } = await reader.read()
        if (done) return
        heard = Date.now()
        rest += decoder.decode(value, { stream: true })
        const blocks = rest.split('\n\n')
        rest = blocks.pop() ?? ''
        for (const block of blocks) {
          if (block.startsWith('event: ready')) onState(true)
          else if (block.startsWith('data: ')) onEvent(JSON.parse(block.slice(6)) as ChatEvent)
        }
      }
    }
    void (async () => {
      while (!stopped) {
        await follow().catch(() => undefined)
        onState(false)
        if (!stopped) await new Promise((resolve) => window.setTimeout(resolve, pause))
      }
    })()
    return () => {
      stopped = true
      window.clearInterval(watch)
      document.removeEventListener('visibilitychange', wake)
      window.removeEventListener('offline', drop)
      current?.abort()
    }
  }
}
