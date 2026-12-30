import { randomUUID } from 'node:crypto'
import { deflateSync } from 'node:zlib'

export const ago = (minutes) => new Date(Date.now() - minutes * 60_000).toISOString()

export const tokens = (prompt, completion, cost, cached = 0, reasoning = 0) => ({
  prompt_tokens: prompt,
  completion_tokens: completion,
  cached_tokens: cached,
  reasoning_tokens: reasoning,
  cost_usd: cost,
})

const checksums = Array.from({ length: 256 }, (_, n) => {
  let c = n
  for (let k = 0; k < 8; k += 1) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
  return c >>> 0
})

const crc = (bytes) => {
  let c = 0xffffffff
  for (const b of bytes) c = checksums[(c ^ b) & 0xff] ^ (c >>> 8)
  return (c ^ 0xffffffff) >>> 0
}

const chunk = (type, data) => {
  const body = Buffer.concat([Buffer.from(type), data])
  const head = Buffer.alloc(4)
  head.writeUInt32BE(data.length)
  const tail = Buffer.alloc(4)
  tail.writeUInt32BE(crc(body))
  return Buffer.concat([head, body, tail])
}

export function picture(red, green, blue, size = 96) {
  const header = Buffer.alloc(13)
  header.writeUInt32BE(size, 0)
  header.writeUInt32BE(size, 4)
  header[8] = 8
  header[9] = 2
  const row = Buffer.alloc(1 + size * 3)
  for (let x = 0; x < size; x += 1) {
    row[1 + x * 3] = Math.min(255, red + x)
    row[2 + x * 3] = green
    row[3 + x * 3] = blue
  }
  const raw = Buffer.concat(Array.from({ length: size }, () => row))
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', header), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))])
}

export function step(kind, name, more = {}) {
  return {
    id: randomUUID(),
    run_id: '',
    seq: 0,
    kind,
    name,
    title: '',
    summary: '',
    model: '',
    attempts: 1,
    side_effect: false,
    error: '',
    details: true,
    input: '',
    output: '',
    thinking: '',
    request: [],
    response: [],
    raw_error: '',
    truncated: false,
    started_at: ago(5),
    duration_ms: 800,
    ...tokens(0, 0, 0),
    ...more,
  }
}

const sum = (steps, field) => steps.reduce((total, s) => total + (s[field] ?? 0), 0)

export function run(thread, kind, title, minutes, more = {}) {
  const id = randomUUID()
  const steps = (more.steps ?? []).map((s, i) => ({ ...s, run_id: id, seq: i + 1, started_at: ago(minutes - i * 0.03) }))
  return {
    id,
    chat_id: 1,
    thread,
    kind,
    title,
    status: 'done',
    result: '',
    model: 'thinkingmachines/inkling-2-small',
    model_calls: steps.filter((s) => s.kind === 'model').length,
    tool_calls: steps.filter((s) => s.kind === 'tool' || s.kind === 'skill').length,
    started_at: ago(minutes),
    finished_at: ago(minutes - 0.2),
    repeats: 1,
    last_at: ago(minutes - 0.2),
    data: null,
    prompt_tokens: sum(steps, 'prompt_tokens'),
    completion_tokens: sum(steps, 'completion_tokens'),
    cached_tokens: sum(steps, 'cached_tokens'),
    reasoning_tokens: sum(steps, 'reasoning_tokens'),
    cost_usd: sum(steps, 'cost_usd'),
    ...more,
    steps,
  }
}

export const message = (role, content, minutes, more = {}) => ({
  id: randomUUID(),
  role,
  content,
  origin: 'dialog',
  run_id: null,
  form_id: null,
  attachments: null,
  created_at: ago(minutes),
  ...more,
})

const thinkingAboutDay =
  'The user asks how much they worked today and what is left for the evening. I should look at the pomodoro sessions for 2026-12-15 first: three sessions of 25 minutes, so 75 minutes of focused work. Then compare with the plan: seven tasks, two are done. The user also mentioned the evening workout, so the sport overview is needed. If the sport service does not answer I must say the workout plan is unknown instead of inventing numbers. Keep the answer short, address the user informally.'

export function dialogRuns() {
  const day = run('dialog', 'dialog', 'Сколько я сегодня проработал и что осталось по плану на вечер, если ещё тренировка?', 26, {
    steps: [
      step('skill', 'pomodoro', { title: 'Открыт навык «Помидоры»', summary: 'подобран по словам сообщения', duration_ms: 40, input: '', output: 'открыт по словам сообщения', details: false }),
      step('tool', 'pomodoro_sessions', {
        title: 'Смотрю сессии помидоров за 15 декабря',
        summary: '3 сессии, 1 ч 15 мин',
        duration_ms: 310,
        request: [{ label: 'Дата', value: '15 декабря' }],
        response: [
          { label: 'Сессий', value: '3' },
          { label: 'Всего', value: '1 ч 15 мин' },
          { label: 'Последняя', value: '14:00–14:25, «Код бота»' },
        ],
        input: '{"date":"2026-12-15"}',
        output: '{"sessions":[{"from":"10:00","to":"10:25","task":"Английский"},{"from":"11:30","to":"11:55","task":"Отчёт"},{"from":"14:00","to":"14:25","task":"Код бота"}],"total_minutes":75}',
      }),
      step('tool', 'tasks_list_day', {
        title: 'Смотрю задачи на 15 декабря',
        summary: '7 задач, 2 выполнено',
        duration_ms: 220,
        request: [{ label: 'Дата', value: '15 декабря' }],
        response: [
          { label: 'Задач', value: '7' },
          { label: 'Выполнено', value: '2' },
        ],
        input: '{"date":"2026-12-15"}',
        output: '[{"id":"6f1c2e0a-1b1d-4f1e-9a52-0d2c6f5a9b10","title":"Отчёт"}]',
      }),
      step('model', 'thinkingmachines/inkling-2-small', {
        title: 'Решаю, что сделать',
        summary: 'нужно посмотреть план тренировок',
        model: 'thinkingmachines/inkling-2-small',
        thinking: thinkingAboutDay,
        output: '→ sport_overview',
        duration_ms: 4100,
        ...tokens(6420, 210, 0.0021, 5200, 120),
      }),
      step('tool', 'sport_overview', {
        title: 'Смотрю спорт',
        summary: 'Сервис спорта не ответил за 30 секунд',
        error: 'Сервис спорта не ответил за 30 секунд',
        raw_error: 'sport-service: context deadline exceeded after 30s (GET /internal/v1/sport/overview)',
        duration_ms: 30000,
        input: '{}',
      }),
      step('model', 'thinkingmachines/inkling-2-small', {
        title: 'Пишу ответ',
        summary: 'ответ написан, тренировка вечером не проверена',
        model: 'openai/gpt-oss-20b',
        attempts: 3,
        thinking: 'The sport service failed twice. I will mention that the workout plan is unavailable and give the numbers I have.',
        output: 'Сегодня 3 помидора из 5. Тренировку не проверил: сервис спорта молчит.',
        duration_ms: 12600,
        ...tokens(7100, 380, 0.0032, 6300, 90),
      }),
      step('check', '', { title: 'Проверка перед отправкой', summary: 'ответ принят', duration_ms: 90, output: 'ГОТОВО' }),
    ],
  })

  const lunch = run('dialog', 'dialog', 'Обед: гречка с курицей и салат', 17, {
    steps: [
      step('skill', 'nutrition', { title: 'Открыт навык «Питание»', summary: 'подобран по словам сообщения', duration_ms: 35, details: false }),
      step('model', 'thinkingmachines/inkling-2-small', {
        title: 'Разбираю фото',
        summary: '2 снимка: гречка, курица, салат',
        model: 'meta/muse-ember',
        output: 'На фото тарелка гречки (около 180 г), куриная грудка (120 г) и салат из огурцов и помидоров (150 г).',
        duration_ms: 5300,
        ...tokens(3900, 260, 0.0011),
      }),
      step('tool', 'food_search', {
        title: 'Ищу продукт',
        summary: 'нашёл 3 из 3',
        duration_ms: 480,
        request: [{ label: 'Запрос', value: 'гречка варёная, куриная грудка, салат' }],
        response: [{ label: 'Найдено', value: '3' }],
        input: '{"query":"гречка варёная, куриная грудка, салат"}',
        output: '[{"name":"Гречка варёная"},{"name":"Куриная грудка"},{"name":"Салат овощной"}]',
      }),
      step('tool', 'log_meal', {
        title: 'Записываю еду: обед',
        summary: '540 ккал, Б 42, Ж 14, У 58',
        side_effect: true,
        duration_ms: 260,
        request: [
          { label: 'Приём пищи', value: 'обед' },
          { label: 'Блюда', value: 'гречка 180 г, куриная грудка 120 г, салат 150 г' },
        ],
        response: [
          { label: 'Калории', value: '540' },
          { label: 'Белки', value: '42 г' },
        ],
        input: '{"meal":"lunch","items":3}',
        output: '{"saved":true,"calories":540}',
      }),
      step('check', '', { title: 'Проверка перед отправкой', summary: 'ответ принят', duration_ms: 70, output: 'ГОТОВО' }),
    ],
  })

  const failed = run('dialog', 'dialog', 'Перенеси встречу с Андреем на завтра на 15:00', 9, {
    status: 'failed',
    result: 'Ответ не отправлен: Модель не ответила вовремя. Следующая попытка в 11:40.',
    steps: [
      step('skill', 'day', { title: 'Открыт навык «День»', summary: 'подобран по словам сообщения', duration_ms: 30, details: false }),
      step('tool', 'tasks_find', { title: 'Ищу задачу', summary: 'нашёл 1', duration_ms: 350, request: [{ label: 'Запрос', value: 'встреча с Андреем' }], response: [{ label: 'Найдено', value: '1' }], input: '{"query":"встреча с Андреем"}', output: '[{"title":"Встреча с Андреем"}]' }),
      step('model', 'thinkingmachines/inkling-2-small', {
        title: 'Решаю, что сделать',
        error: 'Модель не ответила: превышено время ожидания',
        raw_error: 'openrouter 504 Gateway Timeout: upstream request timeout after 60000ms',
        attempts: 3,
        duration_ms: 60000,
        thinking: 'Need to move the meeting to tomorrow 15:00.',
      }),
    ],
  })
  return [day, lunch, failed]
}

const longAnswer = [
  'Сегодня ты отработал **3 помидора из 5**, это 1 ч 15 мин чистого времени. Вот как прошёл день:',
  '',
  '| Время | Задача | Длительность |',
  '|---|---|---|',
  '| 10:00 | Английский | 25 мин |',
  '| 11:30 | Отчёт для заказчика | 25 мин |',
  '| 14:00 | Код бота | 25 мин |',
  '',
  'Что осталось по плану на вечер:',
  '',
  '- Подготовить отчёт для заказчика по проекту «Северный»: ещё 2 помидора',
  '- Разобрать почту и ответить на срочное',
  '- Тренировка в 18:30, силовая на спину и бицепс',
  '- Купить продукты на неделю',
  '',
  'Если успеешь только часть, оставь отчёт и тренировку, остальное можно перенести на завтра. Подробности по дню: https://example.com/day/2026-12-15. Для быстрой сводки используй `/day`.',
  '',
  'Тренировку я не проверил: сервис спорта не ответил, поэтому время и программу назвать не могу. Загляни в раздел «Спорт» или спроси меня ещё раз через пару минут. Если вечером не получится, напиши, и я перенесу её на завтра утром, до первого помидора.',
].join('\n')

export function dialogMessages(runs) {
  const [day, lunch, failed] = runs
  const nudgeRun = run('watch', 'work_nudge', 'Дела стоят, телефон в руках: Подготовить отчёт для заказчика по проекту «Северный»', 75, {
    result: 'Написал в чат: «Ты уже 40 минут в YouTube. Отчёт для заказчика ждёт, давай один помидор?»',
    steps: [
      step('model', 'thinkingmachines/inkling-2-small', {
        title: 'Пишу сообщение',
        summary: 'текст напоминания готов',
        model: 'thinkingmachines/inkling-2-small',
        thinking: 'The user has been watching videos for 40 minutes while the report is still open. A short, friendly nudge is appropriate.',
        output: 'Ты уже 40 минут в YouTube. Отчёт для заказчика ждёт, давай один помидор?',
        duration_ms: 3800,
        ...tokens(5200, 90, 0.0014),
      }),
      step('tool', 'send_ping', { title: 'Отправляю сообщение', summary: 'доставлено в приложение и Telegram', side_effect: true, duration_ms: 420, input: '{"text":"…"}', output: '{"ok":true}' }),
    ],
  })
  const question = message('user', 'Привет, что у меня на сегодня?', 1500)
  const plan = message('assistant', 'Доброе утро! На сегодня 7 задач и 5 помидоров:\n\n- 10:00 Английский\n- 11:30 Отчёт для заказчика\n- 14:00 Код бота\n- 18:30 Тренировка', 1490)
  const ask = message('user', day.title, 27)
  const answer = message('assistant', longAnswer, 25, { run_id: day.id })
  const photos = message('user', 'Обед: гречка с курицей и салат', 18, { attachments: ['fixture-photo-1', 'fixture-photo-2'] })
  const form = message('assistant', 'Какие группы делал?', 14, { form_id: 'form-1' })
  const nudge = message('assistant', 'Ты уже 40 минут в YouTube. Отчёт для заказчика ждёт, давай один помидор?', 75, { origin: 'background', run_id: nudgeRun.id })
  const edited = message('assistant', 'Тренировка записана: 36 минут.', 8, { origin: 'background', original_content: 'Тренировки не было.', edited_at: ago(7), run_id: failed.id })
  const deleted = message('assistant', 'Ты отвлёкся на 20 минут.', 9, { origin: 'background', deleted_at: ago(8) })
  const lunchAnswer = message('assistant', 'Записал обед: **540 ккал**, белки 42 г, жиры 14 г, углеводы 58 г.', 16, { run_id: lunch.id })
  return { messages: [question, plan, nudge, ask, answer, photos, lunchAnswer, deleted, edited], nudgeRun, form }
}

const reportHours = () => {
  const main = ['neutral', 'neutral', 'productive', 'productive', 'productive', 'neutral', 'distraction', 'productive', 'productive', 'productive', 'sport', 'sport', 'neutral', 'neutral', 'distraction', 'unknown']
  return main.map((cls, i) => ({
    from: `${String(6 + i).padStart(2, '0')}:00`,
    to: `${String(7 + i).padStart(2, '0')}:00`,
    parts: [
      { class: cls, minutes: 36 + ((i * 7) % 22) },
      { class: i % 3 === 0 ? 'distraction' : 'neutral', minutes: 6 + ((i * 5) % 14) },
    ],
  }))
}

export const dayReport = () => ({
  date: '2026-12-14',
  weekday: 'понедельник',
  from: '06:00',
  to: '22:00',
  window_minutes: 960,
  target_minutes: 360,
  classes: [
    { class: 'productive', title: 'продуктивно', minutes: 312, percent: 33 },
    { class: 'sport', title: 'спорт', minutes: 70, percent: 7 },
    { class: 'distraction', title: 'отвлечения', minutes: 126, percent: 13 },
    { class: 'neutral', title: 'нейтрально', minutes: 352, percent: 37 },
    { class: 'unknown', title: 'без данных', minutes: 100, percent: 10 },
  ],
  coverage_percent: 90,
  preliminary: false,
  score: 6.8,
  score_parts: [
    { key: 'volume', title: 'Объём работы', points: 3.1, max: 4.5, detail: '5 ч 12 мин из 6 ч по плану' },
    { key: 'focus', title: 'Фокус', points: 1, max: 1.5, detail: 'самый длинный отрезок: 1 ч 05 мин, с 11:00 до 12:05' },
    { key: 'balance', title: 'Баланс', points: 1.2, max: 2, detail: 'отвлечения заняли 13% дня' },
    { key: 'sport', title: 'Спорт', points: 1, max: 1, detail: 'силовая тренировка 70 мин' },
    { key: 'plan', title: 'План', points: 0.5, max: 1, detail: 'выполнено 5 из 9 дел, главное «Отчёт для заказчика» не закрыто' },
  ],
  activities: [
    { name: 'Работа над ботом motivation-bot', source: 'ноутбук', class: 'productive', minutes: 176 },
    { name: 'Отчёт для заказчика по проекту «Северный»', source: 'помидоры', class: 'productive', minutes: 100 },
    { name: 'Английский, урок 14', source: 'помидоры', class: 'productive', minutes: 36 },
    { name: 'Силовая тренировка: спина и бицепс', source: 'браслет', class: 'sport', minutes: 70 },
    { name: 'YouTube: обзоры видеокарт', source: 'ноутбук', class: 'distraction', minutes: 64 },
    { name: 'Telegram: каналы', source: 'телефон', class: 'distraction', minutes: 38 },
    { name: 'Почта и переписка', source: 'ноутбук', class: 'neutral', minutes: 54 },
    { name: 'Обед и дорога', source: 'по расписанию', class: 'neutral', minutes: 95 },
    { name: 'Игры', source: 'ноутбук', class: 'distraction', minutes: 24 },
    { name: 'Прочее на телефоне', source: 'телефон', class: 'unknown', minutes: 40 },
  ],
  hours: reportHours(),
})

const hourOf = (from, parts) => ({ from: `${String(from).padStart(2, '0')}:00`, to: `${String(from + 1).padStart(2, '0')}:00`, parts })

export const blindDayReport = () => ({
  date: '2026-12-15',
  weekday: 'вторник',
  from: '10:13',
  to: '22:00',
  window_minutes: 707,
  target_minutes: 360,
  classes: [
    { class: 'productive', title: 'продуктивно', minutes: 276, percent: 39 },
    { class: 'away', title: 'не за экраном', minutes: 62, percent: 9 },
    { class: 'unknown', title: 'без данных', minutes: 369, percent: 52 },
  ],
  productive_minutes: 276,
  away_minutes: 62,
  unknown_minutes: 369,
  coverage_percent: 48,
  preliminary: false,
  score_parts: [],
  wake: '10:13',
  wake_source: 'sleep',
  work_from: '12:00',
  work_to: '18:36',
  efforts: [
    { title: 'Работа с ИИ', done_minutes: 36, goal_minutes: 75, closed: false },
    { title: 'Поиск работы', done_minutes: 0, goal_minutes: 30, closed: false },
    { title: 'Отчёт для заказчика по проекту «Северный»', done_minutes: 90, goal_minutes: 90, closed: true },
  ],
  food: { meals: 2, kcal: 1540, kcal_goal: 2200, protein: 82, protein_goal: 120 },
  activities: [
    { name: 'Работа над ботом motivation-bot', source: 'ноутбук', class: 'productive', minutes: 240 },
    { name: 'Работа с ИИ', source: 'ноутбук', class: 'productive', minutes: 36 },
    { name: 'Экран выключен или без движения', source: 'ноутбук', class: 'away', minutes: 62 },
    { name: 'Телефон: нет данных после 11:00', source: 'телефон', class: 'unknown', minutes: 369 },
  ],
  hours: [
    hourOf(10, [{ class: 'unknown', minutes: 47 }]),
    hourOf(11, [{ class: 'unknown', minutes: 60 }]),
    hourOf(12, [{ class: 'productive', minutes: 60 }]),
    hourOf(13, [{ class: 'productive', minutes: 60 }]),
    hourOf(14, [{ class: 'unknown', minutes: 60 }]),
    hourOf(15, [{ class: 'unknown', minutes: 60 }]),
    hourOf(16, [{ class: 'productive', minutes: 60 }]),
    hourOf(17, [{ class: 'productive', minutes: 60 }]),
    hourOf(18, [{ class: 'productive', minutes: 36 }, { class: 'away', minutes: 24 }]),
    hourOf(19, [{ class: 'away', minutes: 38 }, { class: 'unknown', minutes: 22 }]),
    hourOf(20, [{ class: 'unknown', minutes: 60 }]),
    hourOf(21, [{ class: 'unknown', minutes: 60 }]),
  ],
  blind: [{ what: 'телефон с 11:00 и сон за ночь', reason: 'сбор выключен в Focus', remedy: 'открой приложение, пропущенное догрузится' }],
})

export function backgroundRuns(nudgeRun) {
  const decision = (minutes, more) => run('watch', 'self_review', 'Проверка своих сообщений', minutes, { status: 'skipped', ...more })
  const selfSteps = () => [step('model', 'thinkingmachines/inkling-2-small', { title: 'Проверяю свои сообщения', summary: 'ошибок не нашёл', model: 'thinkingmachines/inkling-2-small', thinking: 'Let me analyze the messages from the last hour: no wrong numbers, no contradictions with the day snapshot.', output: 'Ошибок не нашёл', duration_ms: 13100, ...tokens(6400, 410, 0.006) })]
  const watch = [
    decision(900, { result: 'Новых сообщений нет', steps: [] }),
    decision(240, { result: 'Ошибок не нашёл', repeats: 16, last_at: ago(160), steps: selfSteps() }),
    decision(120, { result: 'Ошибок не нашёл', steps: selfSteps() }),
    decision(100, { result: 'Ошибок не нашёл', steps: selfSteps() }),
    run('watch', 'stall_nudge', 'Работа стоит', 95, {
      status: 'skipped',
      result: 'Не писал: идёт помидор «Английский»',
      repeats: 6,
      last_at: ago(60),
      steps: [step('log', 'Решение', { title: 'Решил не писать', summary: 'идёт помидор «Английский»', details: false })],
    }),
    nudgeRun,
    run('watch', 'laptop_rest', 'Отдых за ноутбуком', 40, {
      status: 'failed',
      result: 'Не получилось написать: модель не ответила',
      steps: [
        step('model', 'thinkingmachines/inkling-2-small', {
          title: 'Пишу сообщение',
          error: 'Модель не ответила: превышено время ожидания',
          raw_error: 'openrouter 429 Too Many Requests: rate limit exceeded for free tier',
          attempts: 4,
          duration_ms: 48000,
        }),
        step('log', 'Запасной текст', { title: 'Текст собран кодом, не моделью', summary: 'отправлен запасной текст про перерыв', duration_ms: 5, details: false }),
      ],
    }),
    decision(12, { result: 'Ошибок не нашёл', steps: selfSteps() }),
  ]

  const reportData = { day_report: dayReport(), headline: 'Рабочий день на 5 ч 12 мин, спорт был, вечер ушёл в отвлечения', good: 'Закрыл три помидора до обеда и сходил на тренировку, как планировал.', bad: 'Отчёт для заказчика не закрыт, 2 часа ушли на YouTube и Telegram.', tomorrow: 'Начни с отчёта в первом же помидоре, телефон оставь в другой комнате.' }
  const lateData = {
    day_report: blindDayReport(),
    headline: 'Подъём в 10:13, на 4 ч 13 мин позже плана, тренировка в 07:10 пришлась на сон',
    good: 'Продуктивных 4 ч 36 мин при цели 6 ч\nРабота с ИИ сдвинулась: 36 минут из 75',
    bad: '«Поиск работы» 4-й день подряд без движения\nПодъём на 4 ч 13 мин позже плана',
    tomorrow: 'Лечь до 23:10, на час раньше прошлой ночи; для подъёма в 06:00 отбой нужен в 22:00',
  }
  const plan = [
    run('plan', 'day_report', 'Отчёт о дне: 15 декабря', 90, {
      result: 'Подъём в 10:13, на 4 ч 13 мин позже плана\nБез оценки: не видно телефон',
      data: lateData,
      steps: [step('tool', 'get_day_report', { title: 'Читаю отчёт за 15 декабря', summary: 'данные по 48% дня', duration_ms: 610, request: [{ label: 'Дата', value: '15 декабря' }], response: [{ label: 'Оценка', value: 'без оценки' }], input: '{"date":"2026-12-15"}', output: '{"score":null}' })],
    }),
    run('plan', 'day_report', 'Отчёт о дне: 14 декабря', 600, {
      result: '06:00 нейтрально 60 (Сон)\n10:00 продуктивно 25 (Английский)\n…',
      data: reportData,
      steps: [step('tool', 'get_day_report', { title: 'Читаю отчёт за 14 декабря', summary: 'данные по 90% дня', duration_ms: 540, request: [{ label: 'Дата', value: '14 декабря' }], response: [{ label: 'Оценка', value: '6,8 из 10' }], input: '{"date":"2026-12-14"}', output: '{"score":6.8}' }), step('model', 'thinkingmachines/inkling-2-small', { title: 'Пишу итог дня', summary: 'итог готов', model: 'thinkingmachines/inkling-2-small', duration_ms: 6200, thinking: 'Summarize the day in three lines.', output: 'Рабочий день…', ...tokens(8800, 520, 0.0048) })],
    }),
    run('plan', 'morning_plan', 'Утренний план', 300, {
      result: 'План на 15 декабря: 7 задач и 5 помидоров.\n\n- 10:00 Английский, урок 14\n- 11:30 Отчёт для заказчика\n- 14:00 Код бота\n- 18:30 Тренировка: спина и бицепс\n\nГлавное на сегодня: **закрыть отчёт**. Остальное можно двигать.',
      steps: [step('tool', 'tasks_list_day', { title: 'Смотрю задачи на 15 декабря', summary: '7 задач', duration_ms: 240, request: [{ label: 'Дата', value: '15 декабря' }], response: [{ label: 'Задач', value: '7' }], input: '{"date":"2026-12-15"}', output: '[]' }), step('model', 'thinkingmachines/inkling-2-small', { title: 'Пишу сообщение', summary: 'план готов', model: 'thinkingmachines/inkling-2-small', duration_ms: 5100, ...tokens(6100, 340, 0.0031) })],
    }),
  ]

  const body = [
    run('body', 'workout:4d1b', 'Тренировка с браслета', 160, { result: 'Силовая, 52 мин, средний пульс 128, около 410 ккал', steps: [step('log', 'Тренировка', { title: 'Принял данные тренировки', summary: '52 мин, пульс 128', details: false })] }),
    run('body', 'meal', 'Записал обед', 17, { result: 'Обед: 540 ккал, Б 42, Ж 14, У 58', steps: [step('tool', 'log_meal', { title: 'Записываю еду: обед', summary: '540 ккал', side_effect: true, duration_ms: 260, input: '{"meal":"lunch"}', output: '{"saved":true}' })] }),
    run('body', 'survey', 'Опрос о тренировке', 130, { status: 'skipped', result: 'Ответа пока нет, спрошу позже', steps: [] }),
  ]

  const data = Array.from({ length: 60 }, (_, i) =>
    run('data', 'phone_events', 'Приём событий телефона', 1200 - i * 18, {
      status: i % 17 === 16 ? 'failed' : 'done',
      result: i % 17 === 16 ? `Пачка №${i + 1}: Telegram не принял отчёт, повторю позже` : `Пачка №${i + 1}: принято ${12 + (i % 9)} событий, дублей ${i % 4}`,
      steps: [],
      ...tokens(0, 0, 0),
    }),
  )
  return { watch, plan, body, data }
}
