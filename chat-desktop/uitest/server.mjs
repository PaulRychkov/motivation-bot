import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { createServer } from 'node:http'
import { extname, join, normalize } from 'node:path'

const port = Number(process.argv[2])
const root = process.argv[3]
const key = 'test-key'
const mimes = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml' }
const tokens = (prompt, completion, cost) => ({ prompt_tokens: prompt, completion_tokens: completion, cached_tokens: 0, cost_usd: cost })
const ago = (minutes) => new Date(Date.now() - minutes * 60_000).toISOString()

let state
const viewers = new Set()

const step = (seq, kind, name, more = {}) => ({
  id: randomUUID(), run_id: '', seq, kind, name, input: '', output: '', thinking: '', error: '',
  started_at: ago(5), duration_ms: 1200, ...tokens(0, 0, 0), ...more,
})

const run = (thread, title, minutes, more = {}) => {
  const steps = more.steps ?? []
  const id = randomUUID()
  return {
    id, thread, kind: thread, title, status: 'done', result: '', model: 'test/model', model_calls: 2, tool_calls: 1,
    started_at: ago(minutes), finished_at: ago(minutes - 0.1), ...tokens(12400, 560, 0.0006), ...more,
    steps: steps.map((s) => ({ ...s, run_id: id })),
  }
}

const message = (role, content, minutes, more = {}) => ({
  id: randomUUID(), role, content, origin: 'dialog', run_id: null, form_id: null, attachments: null, created_at: ago(minutes), ...more,
})

const formOf = (chosen) => ({
  id: 'form-1', kind: 'workout', status: chosen.saved ? 'done' : 'open', text: 'Тренировка',
  view: {
    kind: 'workout', title: 'Тренировка сегодня', text: chosen.saved ? 'Записано' : 'Что делал первым?',
    table: { head: ['Группа', 'Подходы', 'Вес'], rows: [['Грудь', '6', '60 кг'], ['Бёдра', '4', '—']], total: ['Итого', '10', ''] },
    note: 'Можно отметить несколько',
    rows: chosen.saved ? [] : [
      [{ text: 'Грудь', act: 'g0', on: chosen.has('g0') }, { text: 'Бёдра', act: 'g1', on: chosen.has('g1') }],
      [{ text: 'Записать', act: 'save', main: true }],
    ],
  },
})

function reset() {
  const chosen = new Set()
  const question = message('user', 'Сколько я сегодня работал?', 12)
  const answer = message('assistant', 'Помидоров 3 из 5. Подробнее: https://example.com/day. **Осталось два.**', 11)
  const edited = message('assistant', 'Тренировка записана: 36 минут.', 8, { origin: 'background', original_content: 'Тренировки не было.', edited_at: ago(7) })
  const deleted = message('assistant', 'Ты отвлёкся на 20 минут.', 9, { origin: 'background', deleted_at: ago(8) })
  state = {
    chosen,
    messages: [question, answer, deleted, edited],
    runs: [
      run('dialog', 'Сколько я сегодня работал?', 11.9, {
        steps: [
          step(1, 'skill', 'pomodoro', { output: 'открыт по словам сообщения' }),
          step(2, 'tool', 'pomodoro_history', { input: '{"from":"2026-01-01","to":"2026-01-01"}', output: '{"sessions":[{"from":"10:00","to":"10:25"}]}' }),
          step(3, 'model', 'test/model', { input: '[{"role":"user"}]', output: 'Помидоров 3 из 5.', thinking: 'Надо посчитать помидоры', ...tokens(12400, 560, 0.0006) }),
          step(4, 'tool', 'journal_read', { input: '{}', error: 'сервис не ответил' }),
        ],
      }),
      run('watch', 'Отвлечение на ноутбуке', 30, { status: 'skipped', result: 'Писать не о чем: отвлечение 20 минут', steps: [step(1, 'log', 'Решение', { output: 'тихо' })] }),
      ...Array.from({ length: 60 }, (_, i) => run('data', `Обмен ${i + 1}`, 600 - i * 5, { model_calls: 0, tool_calls: 0, ...tokens(0, 0, 0) })),
    ],
    uploads: new Map(),
    sent: [],
  }
}

const threads = () =>
  [['dialog', 'Чат', 'Диалог с ботом', true], ['plan', 'План дня', 'Утренний план', false], ['watch', 'Наблюдение', 'Что бот видит', false], ['body', 'Спорт и питание', 'Тренировки и еда', false], ['data', 'Данные', 'Обмен', false]].map(
    ([id, title, about, writable]) => {
      const runs = state.runs.filter((r) => r.thread === id)
      return { id, title, about, writable, runs: runs.length, last_at: runs.at(-1)?.started_at ?? null, ...tokens(12400, 560, 0.0006) }
    },
  )

const emit = (event) => viewers.forEach((res) => res.write(`data: ${JSON.stringify(event)}\n\n`))
const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms))

async function answer(text, attachments) {
  const mine = message('user', text, 0, { attachments })
  state.messages.push(mine)
  emit({ type: 'message', message: mine })
  const live = { ...run('dialog', text || 'Фото', 0), status: 'running', finished_at: null, model_calls: 0, tool_calls: 0, ...tokens(0, 0, 0) }
  state.runs.push(live)
  emit({ type: 'run', run: { ...live, steps: undefined } })
  await wait(400)
  const called = { ...step(1, 'tool', 'tasks_list', { input: '{"date":"today"}', output: '[]' }), run_id: live.id }
  live.steps.push(called)
  live.tool_calls = 1
  emit({ type: 'step', run: { ...live, steps: undefined }, step: called })
  await wait(700)
  const reply = message('assistant', `Принял: ${text || 'фото'}`, 0)
  state.messages.push(reply)
  emit({ type: 'message', message: reply })
  Object.assign(live, { status: 'done', finished_at: ago(0) })
  emit({ type: 'run', run: { ...live, steps: undefined } })
}

const slice = (rows, at, before, limit) => rows.filter((r) => !before || Date.parse(r[at]) < Date.parse(before)).slice(-limit)

async function body(req) {
  const parts = []
  for await (const part of req) parts.push(part)
  return Buffer.concat(parts)
}

async function api(req, res, url) {
  const send = (status, value) => {
    res.writeHead(status, { 'Content-Type': 'application/json' })
    res.end(JSON.stringify(value))
  }
  if (req.headers.authorization !== `Bearer ${key}`) return send(401, { error: { message: 'нужен ключ доступа' } })
  const path = url.pathname.replace('/api/', '')
  const raw = await body(req)
  if (path === 'threads') return send(200, { threads: threads() })
  if (path === 'usage') {
    return send(200, {
      today: { since: ago(600), model_calls: 14, ...tokens(123400, 4100, 0.0213) },
      month: { since: ago(20000), model_calls: 410, ...tokens(3456000, 99000, 0.61) },
      models: [{ model: 'test/model', model_calls: 410, ...tokens(3456000, 99000, 0.61) }],
    })
  }
  if (path.startsWith('threads/')) {
    const thread = path.slice(8)
    const before = url.searchParams.get('before')
    const limit = Number(url.searchParams.get('limit'))
    const runs = slice(state.runs.filter((r) => r.thread === thread), 'started_at', before, limit)
    return send(200, { runs, messages: thread === 'dialog' ? slice(state.messages, 'created_at', before, limit) : [] })
  }
  if (path === 'messages') {
    const { text, attachments } = JSON.parse(raw)
    if (text === 'сломайся') return send(502, { error: { message: 'сообщение не передано, попробуй ещё раз' } })
    state.sent.push({ text, attachments })
    void answer(text, attachments)
    return send(202, { sent_at: ago(0) })
  }
  if (path === 'attachments') {
    const id = randomUUID()
    state.uploads.set(id, raw)
    await wait(200)
    return send(201, { id })
  }
  if (path.startsWith('attachments/')) {
    res.writeHead(200, { 'Content-Type': 'image/jpeg' })
    return res.end(state.uploads.get(path.slice(12)))
  }
  if (path === 'forms') {
    state.chosen = new Set()
    const form = formOf(state.chosen)
    const holder = message('assistant', form.text, 0, { form_id: form.id })
    state.messages.push({ ...holder, form })
    emit({ type: 'message', message: holder })
    emit({ type: 'form', form })
    return send(201, form)
  }
  if (path === 'forms/form-1/press') {
    const { act } = JSON.parse(raw)
    if (act === 'save') state.chosen.saved = true
    else if (!state.chosen.delete(act)) state.chosen.add(act)
    const form = formOf(state.chosen)
    const holder = state.messages.find((m) => m.form_id === form.id)
    if (holder) holder.form = form
    emit({ type: 'form', form })
    return send(200, form)
  }
  if (path === 'events') {
    res.writeHead(200, { 'Content-Type': 'text/event-stream' })
    res.write('event: ready\ndata: {}\n\n')
    viewers.add(res)
    req.on('close', () => viewers.delete(res))
    return undefined
  }
  return send(404, { error: { message: 'нет' } })
}

async function control(req, res, url) {
  if (url.pathname === '/test/reset') reset()
  if (url.pathname === '/test/cut') viewers.forEach((v) => v.destroy())
  if (url.pathname === '/test/background') {
    const fresh = run('watch', 'Проверка своих сообщений', 0, { result: 'Исправил одно сообщение' })
    state.runs.push(fresh)
    emit({ type: 'run', run: { ...fresh, steps: undefined } })
  }
  res.end(JSON.stringify({ sent: state.sent, sizes: [...state.uploads.values()].map((b) => b.length) }))
}

reset()
createServer(async (req, res) => {
  const url = new URL(req.url, 'http://localhost')
  if (url.pathname === '/healthz') return res.end('ok')
  if (url.pathname.startsWith('/test/')) return control(req, res, url)
  if (url.pathname.startsWith('/api/')) return api(req, res, url)
  const name = url.pathname === '/' ? 'index.html' : normalize(url.pathname).replace(/^[\\/]+/, '')
  try {
    const raw = await readFile(join(root, name))
    res.writeHead(200, { 'Content-Type': mimes[extname(name)] ?? 'application/octet-stream' })
    return res.end(raw)
  } catch {
    res.writeHead(404)
    return res.end()
  }
}).listen(port, '127.0.0.1')
