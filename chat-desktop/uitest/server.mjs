import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { createServer } from 'node:http'
import { extname, join, normalize } from 'node:path'
import { ago, backgroundRuns, dialogMessages, dialogRuns, message, picture, run, step, tokens } from './fixtures.mjs'

const port = Number(process.argv[2])
const root = process.argv[3]
const key = 'test-key'
const mimes = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' }

let state
let holdUntil = 0
const viewers = new Set()

const heavy = ['input', 'output', 'thinking', 'request', 'response', 'raw_error']
const modern = ['title', 'summary', 'model', 'attempts', 'side_effect', 'details', 'request', 'response', 'raw_error', 'truncated', 'reasoning_tokens']

const lightStep = (s) => Object.fromEntries(Object.entries(s).filter(([name]) => !heavy.includes(name)))
const oldStep = (s) => Object.fromEntries(Object.entries(s).filter(([name]) => !modern.includes(name)))
const oldRun = (r) => {
  const { repeats, last_at, data, reasoning_tokens, steps, ...rest } = r
  return { ...rest, steps: (steps ?? []).map(oldStep) }
}
const pageRun = (r) => (state.legacy ? oldRun(r) : { ...r, steps: r.steps.map(lightStep) })
const eventRun = (r) => ({ ...(state.legacy ? oldRun(r) : r), steps: undefined })

const formOf = (kind, chosen) =>
  kind === 'meal'
    ? {
        id: 'form-2',
        kind: 'meal',
        status: chosen.saved ? 'done' : 'open',
        text: 'Частые блюда',
        view: {
          kind: 'meal',
          title: 'Обед: что из этого ты съел?',
          text: chosen.saved ? 'Записано' : '',
          table: {
            head: ['', 'г', 'ккал', 'Б', 'Ж', 'У', 'Кл'],
            rows: [
              ['Гречка варёная с маслом', '180', '248', '9,5', '3,4', '46,8', '5,4'],
              ['Куриная грудка на гриле', '120', '198', '37,2', '4,3', '0', '0'],
              ['Салат из огурцов и помидоров со сметаной', '150', '94', '2,1', '7,5', '4,9', '1,8'],
            ],
            total: ['Итого', '450', '540', '48,8', '15,2', '51,7', '7,2'],
          },
          note: 'Вес можно поправить после записи',
          rows: chosen.saved
            ? []
            : [
                [{ text: 'Гречка', act: 'd0', on: chosen.has('d0') }, { text: 'Курица', act: 'd1', on: chosen.has('d1') }, { text: 'Салат', act: 'd2', on: chosen.has('d2') }],
                [{ text: 'Записать', act: 'save', main: true }],
              ],
        },
      }
    : {
        id: 'form-1',
        kind: 'workout',
        status: chosen.saved ? 'done' : 'open',
        text: 'Тренировка',
        view: {
          kind: 'workout',
          title: 'Тренировка сегодня',
          text: chosen.saved ? 'Записано' : 'Какие группы делал?',
          table: { head: ['Группа', 'Подходы', 'Вес'], rows: [['Грудь', '6', '60 кг'], ['Бёдра', '4', '—']], total: ['Итого', '10', ''] },
          note: 'Можно отметить несколько',
          rows: chosen.saved
            ? []
            : [
                [{ text: 'Грудь', act: 'g0', on: chosen.has('g0') }, { text: 'Бёдра', act: 'g1', on: chosen.has('g1') }],
                [{ text: 'Записать', act: 'save', main: true }],
              ],
        },
      }

function reset() {
  const dialog = dialogRuns()
  const { messages, nudgeRun } = dialogMessages(dialog)
  const background = backgroundRuns(nudgeRun)
  const uploads = new Map()
  uploads.set('fixture-photo-1', { type: 'image/png', body: picture(40, 160, 90) })
  uploads.set('fixture-photo-2', { type: 'image/png', body: picture(200, 120, 60) })
  state = {
    legacy: false,
    chosen: { workout: new Set(), meal: new Set() },
    messages,
    runs: [...dialog, ...background.watch, ...background.plan, ...background.body, ...background.data],
    uploads,
    uploaded: [],
    runFetches: 0,
    sent: [],
    pressed: [],
    muted: false,
    down: false,
    holding: false,
    queued: [],
    release: false,
    breaks: null,
    fetched: [],
  }
  holdUntil = 0
}

const threadDefs = [
  ['dialog', 'Чат', 'Диалог с ботом', true],
  ['plan', 'План дня', 'Утренний план, итог и напоминания', false],
  ['watch', 'Наблюдение', 'Что бот видит и когда пишет сам', false],
  ['body', 'Спорт и питание', 'Тренировки, еда и показатели тела', false],
  ['data', 'Данные', 'Обмен с телефоном и ноутбуком', false],
]

const firstLine = (text) => text.split('\n').find((l) => l.trim() !== '') ?? ''

function threads() {
  return threadDefs.map(([id, title, about, writable]) => {
    const runs = state.runs.filter((r) => r.thread === id).sort((a, b) => Date.parse(a.started_at) - Date.parse(b.started_at))
    const last = runs.at(-1)
    const lastMessage = id === 'dialog' ? state.messages.at(-1) : null
    const base = { id, title, about, writable, runs: runs.length, last_at: last?.last_at ?? last?.started_at ?? null, ...tokens(12400, 560, 0.0006) }
    if (id === 'dialog' && lastMessage) base.last_at = [base.last_at, lastMessage.created_at].filter(Boolean).sort().at(-1)
    if (state.legacy) return base
    return { ...base, last_title: id === 'dialog' ? firstLine(lastMessage?.content ?? '') : (last?.title ?? ''), last_status: id === 'dialog' ? '' : (last?.status ?? ''), running: runs.some((r) => r.status === 'running') }
  })
}

const emit = (event) => {
  if (!state.muted) viewers.forEach((res) => res.write(`data: ${JSON.stringify(event)}\n\n`))
}
const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms))

function store(text, attachments, replyTo) {
  const mine = message('user', text, 0, { attachments, ...(replyTo ? { reply_to_id: replyTo } : {}) })
  state.messages.push(mine)
  emit({ type: 'message', message: mine })
}

async function answer(text, attachments, replyTo) {
  store(text, attachments, replyTo)
  const live = { ...run('dialog', 'dialog', text || 'Фото', 0), status: 'running', finished_at: null }
  state.runs.push(live)
  emit({ type: 'run', run: eventRun(live) })
  await wait(500)
  const called = {
    ...step('tool', 'tasks_list_day', { title: 'Смотрю задачи на 15 декабря', summary: '7 задач', request: [{ label: 'Дата', value: '15 декабря' }], input: '{"date":"2026-12-15"}', output: '[]' }),
    run_id: live.id,
    seq: 1,
    started_at: ago(0),
  }
  live.steps.push(called)
  live.tool_calls = 1
  emit({ type: 'step', run: eventRun(live), step: state.legacy ? oldStep(called) : lightStep(called) })
  await wait(2500)
  const reply = message('assistant', `Принял: ${text || 'фото'}`, 0, { run_id: live.id })
  state.messages.push(reply)
  emit({ type: 'message', message: reply })
  Object.assign(live, { status: 'done', finished_at: ago(0), last_at: ago(0) })
  emit({ type: 'run', run: eventRun(live) })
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
      models: [
        { model: 'thinkingmachines/inkling-2-small', model_calls: 360, ...tokens(3100000, 90000, 0.55) },
        { model: 'meta/muse-ember', model_calls: 50, ...tokens(356000, 9000, 0.06) },
      ],
    })
  }
  if (path.startsWith('threads/')) {
    const thread = path.slice(8)
    const before = url.searchParams.get('before')
    const limit = Number(url.searchParams.get('limit'))
    const from = url.searchParams.get('from')
    if (from && thread === 'dialog') {
      return send(200, { runs: [], messages: state.messages.filter((m) => Date.parse(m.created_at) >= Date.parse(from)).slice(-limit) })
    }
    const runs = slice(state.runs.filter((r) => r.thread === thread), 'started_at', before, limit)
    return send(200, { runs: runs.map(pageRun), messages: thread === 'dialog' ? slice(state.messages, 'created_at', before, limit) : [] })
  }
  if (path.startsWith('runs/')) {
    state.runFetches += 1
    const found = state.runs.find((r) => r.id === path.slice(5))
    if (state.legacy || !found) return send(404, { error: { message: 'нет такого запуска' } })
    return send(200, found)
  }
  if (path === 'messages') {
    const { text, attachments, reply_to } = JSON.parse(raw)
    if (text === 'сломайся') return send(502, { error: { message: 'сообщение не передано, попробуй ещё раз' } })
    if (text === 'откажись') return send(413, { error: { message: 'слишком большое сообщение' } })
    state.sent.push({ text, attachments, reply_to })
    if (state.holding) state.queued.push([text, attachments, reply_to])
    else void answer(text, attachments, reply_to)
    return send(202, { sent_at: ago(0) })
  }
  if (path === 'buttons') {
    const { data } = JSON.parse(raw)
    const asked = state.messages.find((m) => (m.buttons ?? []).some((b) => b.data === data))
    if (!asked) return send(400, { error: { message: 'такой кнопки нет' } })
    state.pressed.push(data)
    const label = asked.buttons.find((b) => b.data === data).text
    asked.buttons = null
    emit({ type: 'message', message: asked })
    const pressed = message('user', label, 0, { origin: 'button' })
    state.messages.push(pressed)
    emit({ type: 'message', message: pressed })
    const reply = message('assistant', data.endsWith(':yes') ? '«Сборы в зал» начат в 06:43.' : 'Понял, спрошу ещё раз через 10 мин.', 0)
    state.messages.push(reply)
    emit({ type: 'message', message: reply })
    return send(202, { pressed_at: ago(0) })
  }
  if (path === 'attachments') {
    const id = randomUUID()
    await wait(Number(req.headers['x-test-delay'] ?? 150))
    state.uploads.set(id, { type: req.headers['content-type'] ?? 'image/jpeg', body: raw })
    state.uploaded.push(raw.length)
    return send(201, { id })
  }
  if (path.startsWith('attachments/')) {
    const file = state.uploads.get(path.slice(12))
    if (!file) return send(404, { error: { message: 'нет файла' } })
    res.writeHead(200, { 'Content-Type': file.type })
    return res.end(file.body)
  }
  if (path === 'forms') {
    const kind = JSON.parse(raw).kind === 'meal' ? 'meal' : 'workout'
    state.chosen[kind] = new Set()
    const form = formOf(kind, state.chosen[kind])
    const holder = message('assistant', form.text, 0, { form_id: form.id })
    state.messages.push({ ...holder, form })
    emit({ type: 'message', message: holder })
    emit({ type: 'form', form })
    return send(201, form)
  }
  const press = /^forms\/(form-\d)\/press$/.exec(path)
  if (press) {
    const kind = press[1] === 'form-2' ? 'meal' : 'workout'
    const { act } = JSON.parse(raw)
    const chosen = state.chosen[kind]
    if (act === 'save') chosen.saved = true
    else if (!chosen.delete(act)) chosen.add(act)
    const form = formOf(kind, chosen)
    const holder = state.messages.find((m) => m.form_id === form.id)
    if (holder) holder.form = form
    emit({ type: 'form', form })
    return send(200, form)
  }
  if (path === 'events') {
    if (Date.now() < holdUntil) return send(503, { error: { message: 'связь прервана' } })
    res.writeHead(200, { 'Content-Type': 'text/event-stream' })
    res.write('event: ready\ndata: {}\n\n')
    viewers.add(res)
    req.on('close', () => viewers.delete(res))
    return undefined
  }
  return send(404, { error: { message: 'нет' } })
}

function control(req, res, url) {
  const query = url.searchParams
  if (url.pathname === '/test/reset') reset()
  if (url.pathname === '/test/cut') {
    holdUntil = Date.now() + Number(query.get('hold') ?? 0)
    viewers.forEach((v) => v.destroy())
  }
  if (url.pathname === '/test/legacy') state.legacy = query.get('on') !== '0'
  if (url.pathname === '/test/mute') state.muted = query.get('on') !== '0'
  if (url.pathname === '/test/hold') state.holding = query.get('on') !== '0'
  if (url.pathname === '/test/release') state.queued.splice(0, Number(query.get('count') ?? 1)).forEach((kept) => store(...kept))
  if (url.pathname === '/test/down') {
    state.down = query.get('on') !== '0'
    if (state.down) viewers.forEach((v) => v.destroy())
  }
  if (url.pathname === '/test/deploy') state.release = query.get('on') !== '0'
  if (url.pathname === '/test/break') {
    const [at, every] = ['at', 'every'].map((key) => (query.has(key) ? Number(query.get(key)) : null))
    state.breaks = at === null && every === null ? null : { at, every }
  }
  if (url.pathname === '/test/quote') {
    const missing = query.get('missing') === '1'
    const asked = state.messages.find((m) => m.role === 'user')
    const said = message('assistant', missing ? 'Отвечаю на старое' : 'Отвечаю на твой вопрос', 0, { reply_to_id: missing ? randomUUID() : asked.id })
    state.messages.push(said)
    emit({ type: 'message', message: said })
  }
  if (url.pathname === '/test/background') {
    const fresh = run('watch', 'self_review', 'Проверка своих сообщений', 0, { status: 'skipped', result: 'Нашёл неточность в сообщении про тренировку и исправил', steps: [] })
    state.runs.push(fresh)
    emit({ type: 'run', run: eventRun(fresh) })
  }
  if (url.pathname === '/test/running') {
    const live = { ...run('watch', 'work_nudge', 'Работа стоит', 0), status: 'running', finished_at: null }
    state.runs.push(live)
    emit({ type: 'run', run: eventRun(live) })
  }
  if (url.pathname === '/test/silent') {
    const done = run('dialog', 'dialog', 'Перекус', 0, { steps: [step('tool', 'log_meal', { title: 'Записываю еду: перекус', summary: '180 ккал', side_effect: true })] })
    state.runs.push(done)
    emit({ type: 'run', run: eventRun(done) })
    emit({ type: 'step', run: eventRun(done), step: lightStep(done.steps[0]) })
  }
  if (url.pathname === '/test/ask') {
    const asked = message('assistant', 'Начал собираться? По плану с 06:40.', 0, {
      buttons: [
        { text: 'Да, начал', data: 'q:q-1:yes' },
        { text: 'Ещё нет', data: 'q:q-1:no' },
      ],
    })
    state.messages.push(asked)
    emit({ type: 'message', message: asked })
  }
  if (url.pathname === '/test/say') {
    const said = message('assistant', query.get('text') ?? 'Новое сообщение', 0)
    state.messages.push(said)
    emit({ type: 'message', message: said })
  }
  res.setHeader('Content-Type', 'application/json')
  res.end(JSON.stringify({ sent: state.sent, sizes: state.uploaded, uploaded: state.uploaded.length, runFetches: state.runFetches, pressed: state.pressed, fetched: state.fetched }))
}

const buildBlock = /<script id="build" type="application\/json">([\s\S]*?)<\/script>/

async function released(name) {
  const page = await readFile(join(root, 'index.html'), 'utf8')
  const build = JSON.parse(page.match(buildBlock)[1])
  const next = build.script.replace(/\.js$/, '-next.js')
  const code = Buffer.concat([await readFile(join(root, build.script)), Buffer.from('\ndocument.documentElement.dataset.release = "next"\n')])
  if (name === next) return code
  if (name !== 'index.html') return null
  const renamed = (file) => (file === build.script ? next : file)
  const files = build.files.map(([file, size]) => [renamed(file), file === build.script ? code.length : size])
  const changed = { ...build, script: next, preload: build.preload.map(renamed), files }
  return Buffer.from(page.replace(buildBlock, () => `<script id="build" type="application/json">${JSON.stringify(changed)}</script>`))
}

async function hosted(req, res, asked) {
  const name = asked.replaceAll('\\', '/')
  const raw = (state.release ? await released(name) : null) ?? (await readFile(join(root, name)))
  const range = /^bytes=(\d+)-$/.exec(req.headers.range ?? '')
  const from = range ? Number(range[1]) : 0
  const built = name.startsWith('assets/')
  if (built) state.fetched.push({ name, from })
  if (range && from >= raw.length) {
    res.writeHead(416)
    return res.end()
  }
  const body = raw.subarray(from)
  res.writeHead(range ? 206 : 200, {
    'Content-Type': mimes[extname(name)] ?? 'application/octet-stream',
    'Content-Length': body.length,
    'Cache-Control': built ? 'public, max-age=31536000, immutable' : 'no-cache',
    ...(range ? { 'Content-Range': `bytes ${from}-${raw.length - 1}/${raw.length}` } : {}),
  })
  const arrives = state.breaks && built && name.endsWith('.js') ? (state.breaks.every ?? Math.max(0, state.breaks.at - from)) : body.length
  if (arrives >= body.length) return res.end(body)
  res.flushHeaders()
  res.write(body.subarray(0, arrives))
  return setTimeout(() => res.socket.destroy(), 50)
}

reset()
createServer(async (req, res) => {
  const url = new URL(req.url, 'http://localhost')
  if (url.pathname === '/healthz') return res.end('ok')
  if (url.pathname.startsWith('/test/')) return control(req, res, url)
  if (state.down) return req.socket.destroy()
  if (url.pathname.startsWith('/api/')) return api(req, res, url)
  const name = url.pathname === '/' ? 'index.html' : normalize(url.pathname).replace(/^[\\/]+/, '')
  try {
    return await hosted(req, res, name)
  } catch {
    res.writeHead(404)
    return res.end()
  }
}).listen(port, '127.0.0.1')
