import { expect, test } from '@playwright/test'
import { plural, ruDates, stepsWord, took } from '../../frontend/src/format'
import { journalDays } from '../../frontend/src/model/journal'
import { again, outgoing, revive, settle } from '../../frontend/src/model/outbox'
import { copyableText, previewOf } from '../../frontend/src/model/reply'
import { labelled } from '../../frontend/src/model/readable'
import { reportView } from '../../frontend/src/model/report'
import { stepRow, stepTitle } from '../../frontend/src/model/steps'
import { clampBlocks, glueUnits, parseBlocks, plainText } from '../../frontend/src/model/text'
import { threadRow } from '../../frontend/src/model/threads'
import { fittingTabs } from '../../frontend/src/model/tabs'
import { runTitle, turnView, visibleRows } from '../../frontend/src/model/turns'
import type { Message, Run, Step, Thread } from '../../frontend/src/types'

const at = (minutes: number) => new Date(Date.parse('2026-12-15T12:00:00Z') - minutes * 60_000).toISOString()

const step = (more: Partial<Step>): Step => ({
  id: String(Math.random()),
  run_id: 'r',
  seq: 1,
  kind: 'tool',
  name: '',
  started_at: at(5),
  duration_ms: 500,
  prompt_tokens: 0,
  completion_tokens: 0,
  cached_tokens: 0,
  cost_usd: 0,
  ...more,
})

const run = (more: Partial<Run>): Run => ({
  id: String(Math.random()),
  thread: 'watch',
  kind: 'self_review',
  title: 'Проверка своих сообщений',
  status: 'done',
  result: '',
  model: '',
  model_calls: 0,
  tool_calls: 0,
  started_at: at(60),
  finished_at: at(59),
  prompt_tokens: 0,
  completion_tokens: 0,
  cached_tokens: 0,
  cost_usd: 0,
  ...more,
})

test('plural forms follow Russian rules', () => {
  expect(stepsWord(1)).toBe('1 шаг')
  expect(stepsWord(2)).toBe('2 шага')
  expect(stepsWord(5)).toBe('5 шагов')
  expect(stepsWord(11)).toBe('11 шагов')
  expect(stepsWord(21)).toBe('21 шаг')
  expect(plural(24, ['раз', 'раза', 'раз'])).toBe('раза')
})

test('durations are short and Russian', () => {
  expect(took(320)).toBe('320 мс')
  expect(took(3100)).toBe('3,1 с')
  expect(took(9000)).toBe('9 с')
  expect(took(80_000)).toBe('1 мин 20 с')
  expect(took(4_800_000)).toBe('1 ч 20 мин')
})

test('iso dates become Russian words', () => {
  expect(ruDates('Граница дня 2026-12-12', new Date('2026-12-15T10:00:00Z'))).toBe('Граница дня 12 декабря')
})

test('a tool step without a title gets a Russian name and never its id', () => {
  const found = step({ name: 'tasks_list_day', input: '{"date":"2026-12-15"}', output: '[{"id":"a"},{"id":"b"}]' })
  expect(stepTitle(found)).toMatch(/^Смотрю задачи на 15 декабря/)
  expect(stepRow(found).summary).toBe('найдено: 2')
  expect(stepTitle(step({ name: 'some_new_tool' }))).toBe('Выполняю действие')
  expect(stepTitle(step({ kind: 'skill', name: 'nutrition' }))).toBe('Открыт навык «Питание»')
  expect(stepTitle(step({ kind: 'model', name: 'thinkingmachines/inkling-2-small', output: 'Привет\n→ tasks_find' }))).toBe('Решаю, что сделать')
  expect(stepTitle(step({ kind: 'check', name: '' }))).toBe('Проверка перед отправкой')
})

test('English reasoning and instructions never become a summary', () => {
  const model = step({ kind: 'model', name: 'x/y', thinking: 'Let me analyze the messages', output: '' })
  expect(stepRow(model).summary).toBe('')
  const failed = step({ error: 'openrouter 429 Too Many Requests' })
  expect(stepRow(failed).failed).toBe(true)
  expect(stepRow(failed).summary).toBe('Модель отвечает слишком часто')
})

test('a retried step says so', () => {
  const retried = step({ kind: 'model', title: 'Пишу ответ', summary: 'ответ готов', attempts: 3 })
  expect(stepRow(retried).summary).toBe('ответ готов · запрос повторён 2 раза')
})

test('labelled lines hide ids and unknown keys', () => {
  const lines = labelled('{"date":"2026-12-15","task_id":"6f1c2e0a-1b1d-4f1e-9a52-0d2c6f5a9b10","secret_field":"x","done":true,"tasks":[1,2,3,4]}')
  expect(lines).toEqual([
    { label: 'Дата', value: expect.stringContaining('15 декабря') },
    { label: 'Выполнено', value: 'да' },
    { label: 'Задачи', value: '4 шт.' },
  ])
  expect(labelled('not json')).toEqual([])
})

test('a finished turn is one line, errors and side effects stay in sight', () => {
  const steps = [
    step({ id: 'a', title: 'Смотрю задачи', summary: '7 задач' }),
    step({ id: 'b', title: 'Записываю еду: обед', summary: '540 ккал', side_effect: true }),
    step({ id: 'c', title: 'Смотрю спорт', error: 'Сервис не ответил' }),
    step({ id: 'd', title: 'Пишу ответ', kind: 'model' }),
  ]
  const turn = turnView(run({ kind: 'dialog', thread: 'dialog', steps, started_at: at(1), finished_at: at(0.85) }), Date.parse(at(0)))
  expect(turn.headline).toBe('3 из 4 шагов · 9 с')
  expect(visibleRows(turn, 'normal', false, true)).toEqual([])
  expect(visibleRows(turn, 'normal', false, false).map((r) => r.id)).toEqual(['b'])
  expect(visibleRows(turn, 'short', false, false)).toEqual([])
  expect(visibleRows(turn, 'normal', true, true)).toHaveLength(4)
  expect(visibleRows(turn, 'full', false, true)).toHaveLength(4)
})

test('a clean turn counts its steps and a running one says what is done now', () => {
  const clean = turnView(run({ steps: [step({}), step({}), step({})], started_at: at(2), finished_at: at(1) }), Date.now())
  expect(clean.headline).toBe('3 шага · 1 мин')
  const live = turnView(run({ status: 'running', finished_at: null, started_at: at(0.1), steps: [step({ title: 'Смотрю задачи на 15 декабря' })] }), Date.parse(at(0)))
  expect(live.headline).toBe('Смотрю задачи на 15 декабря')
  expect(live.time).toMatch(/^\d+ с$/)
  expect(turnView(run({ steps: [] }), Date.now()).headline).toBe('')
})

test('a failed turn names the reason', () => {
  const failed = turnView(
    run({ status: 'failed', started_at: at(1), finished_at: at(0.8), steps: [step({ title: 'Ищу задачу' }), step({ title: 'Решаю', error: 'Модель не ответила: превышено время ожидания' })] }),
    Date.now(),
  )
  expect(failed.headline).toBe('Модель не ответила')
  expect(failed.detail).toBe('Превышено время ожидания')
  expect(failed.time).toMatch(/^\d\d:\d\d$/)
  const held = 'Ответ не отправлен: Не сделано: заметка сохранена. Следующая попытка в 11:01.'
  const told = turnView(run({ status: 'failed', result: held, steps: [step({ title: 'Решаю' })] }), Date.now())
  expect([told.headline, told.detail]).toEqual(['Ответ не отправлен', 'Не сделано: заметка сохранена. Следующая попытка в 11:01.'])
  expect(turnView(run({ status: 'skipped', result: 'Пришло новое сообщение, отвечаю на всё вместе' }), Date.now()).headline).toBe('Пришло новое сообщение, отвечаю на всё вместе')
})

test('run titles are Russian even for raw kinds and iso dates', () => {
  expect(runTitle(run({ kind: 'day_start:2026-12-12', title: 'day_start:2026-12-12' }))).toMatch(/^Граница дня 12 декабря/)
  expect(runTitle(run({ kind: 'weird_kind', title: 'weird_kind' }))).toBe('Работа бота')
  expect(runTitle(run({ title: 'Отчёт за 2026-12-14 дополнен' }))).toMatch(/^Отчёт за 14 декабря.* дополнен$/)
})

test('repeated decisions collapse into one row with a span and a count', () => {
  const decisions = [at(240), at(200), at(160)].map((started) => run({ status: 'skipped', result: 'Ошибок не нашёл', started_at: started, last_at: started }))
  const other = run({ status: 'failed', title: 'Отдых за ноутбуком', kind: 'laptop_rest', result: 'Модель не ответила', started_at: at(100), last_at: at(100) })
  const days = journalDays([...decisions, other], 'all', new Date('2026-12-15T13:00:00Z'))
  const entries = days.flatMap((d) => d.entries)
  expect(entries).toHaveLength(2)
  expect(entries[0].repeatsText).toBe('3 проверки')
  expect(entries[0].time).toMatch(/^\d\d:\d\d–\d\d:\d\d$/)
  expect(entries[0].word).toBe('Замечаний нет')
  expect(entries[1].word).toBe('Ошибка')
})

test('the server may already merge repeats', () => {
  const merged = run({ status: 'skipped', result: 'Не писал: идёт помидор', repeats: 16, started_at: at(120), last_at: at(40), kind: 'stall_nudge', title: 'Работа стоит' })
  const [entry] = journalDays([merged], 'all').flatMap((d) => d.entries)
  expect(entry.repeatsText).toBe('16 раз')
  expect(entry.word).toBe('Решил не писать')
})

test('filters keep only the chosen status', () => {
  const runs = [run({ status: 'done', result: 'a', started_at: at(30) }), run({ status: 'skipped', result: 'b', started_at: at(20) }), run({ status: 'failed', result: 'c', started_at: at(10) })]
  const count = (filter: 'all' | 'done' | 'skipped' | 'failed') => journalDays(runs, filter).flatMap((d) => d.entries).length
  expect([count('all'), count('done'), count('skipped'), count('failed')]).toEqual([3, 1, 1, 1])
})

test('markdown becomes blocks', () => {
  const blocks = parseBlocks('Заголовок **жирный** и `код`\n\n- первый\n- второй\n\n1. раз\n2. два\n\n| а | б |\n|---|---|\n| 1 | 2 |\n\nСсылка https://example.com/a.')
  expect(blocks.map((b) => b.kind)).toEqual(['paragraph', 'list', 'list', 'table', 'paragraph'])
  const first = blocks[0]
  expect(first.kind === 'paragraph' && first.spans.map((s) => s.kind)).toEqual(['text', 'bold', 'text', 'code'])
  const table = blocks[3]
  expect(table.kind === 'table' && table.head).toEqual(['а', 'б'])
  const last = blocks[4]
  expect(last.kind === 'paragraph' && last.spans.find((s) => s.kind === 'link')?.href).toBe('https://example.com/a')
})

test('long text is clamped at a block edge', () => {
  const text = Array.from({ length: 30 }, (_, i) => `- пункт номер ${i + 1}`).join('\n')
  const cut = clampBlocks(parseBlocks(text), 10)
  expect(cut.clipped).toBe(true)
  const list = cut.blocks[0]
  expect(list.kind === 'list' && list.items.length).toBe(10)
  expect(clampBlocks(parseBlocks('коротко'), 10).clipped).toBe(false)
})

test('plain text drops markdown marks', () => {
  expect(plainText('**Итог**\n- пункт\n[ссылка](https://example.com)')).toBe('Итог\nпункт\nссылка')
})

test('a number stays on one line with its unit', () => {
  expect(glueUnits('белки 42 г, жиры 14 г, 36 минут, 540 ккал')).toBe('белки 42\u00a0г, жиры 14\u00a0г, 36\u00a0минут, 540\u00a0ккал')
  expect(glueUnits('10:00 Английский, 5 задач')).toBe('10:00 Английский, 5\u00a0задач')
  expect(glueUnits('Всего 3 из 5')).toBe('Всего 3 из 5')
})

test('a day report becomes rows in words', () => {
  const view = reportView(
    run({
      data: {
        headline: 'Рабочий день',
        good: 'Хорошо',
        bad: '',
        tomorrow: 'Начни с отчёта',
        day_report: {
          score: 6.8,
          classes: [
            { class: 'distraction', title: 'отвлечения', minutes: 126 },
            { class: 'productive', title: 'продуктивно', minutes: 312 },
            { class: 'unknown', minutes: 0 },
          ],
          hours: [{ from: '06:00', to: '07:00', parts: [{ class: 'neutral', minutes: 40 }] }],
          score_parts: [{ title: 'Объём работы', points: 3.1, max: 4.5, detail: 'мало' }],
          activities: [{ name: 'Работа', minutes: 80, class: 'productive' }],
        },
      },
    }),
  )
  expect(view?.lead).toEqual({ label: 'Оценка дня', value: '6,8', unit: 'из 10' })
  expect(view?.hasScore).toBe(true)
  expect(view?.classes.map((c) => [c.title, c.duration])).toEqual([['Продуктивно', '5 ч 12 мин'], ['Отвлечения', '2 ч 6 мин']])
  expect(view?.scoreParts[0].value).toBe('3,1 из 4,5')
  expect(view?.activities[0].duration).toBe('1 ч 20 мин')
  expect(view?.verdicts.map((v) => v.title)).toEqual(['Хорошо', 'Завтра'])
  expect(reportView(run({ data: null }))).toBeNull()
})

test('a day report without a score shows the useful time, efforts, food and what is not seen', () => {
  const view = reportView(
    run({
      data: {
        headline: 'Подъём в 10:13, на 4 ч 13 мин позже плана',
        good: '- Работа с ИИ: 36 мин\n• Зал был\n\n',
        bad: 'Поиск работы не тронут',
        tomorrow: '',
        day_report: {
          score: null,
          score_parts: null,
          productive_minutes: 276,
          target_minutes: 360,
          wake: '10:13',
          wake_source: 'sleep',
          work_from: '12:00',
          work_to: '18:36',
          classes: [{ class: 'away', title: 'не за экраном', minutes: 324 }, { class: 'productive', title: 'продуктивно', minutes: 276 }],
          efforts: [{ title: 'Работа с ИИ', done_minutes: 36, goal_minutes: 75 }, { title: 'Поиск работы', done_minutes: 0, goal_minutes: 30, closed: true }],
          food: { meals: 2, kcal: 1540, kcal_goal: 2200, protein: 82, protein_goal: 120 },
          blind: [{ what: 'телефон с 11:00 и сон за ночь', reason: 'сбор выключен в Focus', remedy: 'открой приложение, пропущенное догрузится' }],
        },
      },
    }),
  )
  expect(view?.hasScore).toBe(false)
  expect(view?.lead).toEqual({ label: 'Полезное время, без оценки', value: '4 ч 36 мин', unit: 'из 6 ч' })
  expect(view?.facts).toEqual(['Подъём в 10:13 по данным сна', 'Работа с 12:00 до 18:36'])
  expect(view?.classes.map((c) => c.title)).toEqual(['Продуктивно', 'Не за экраном'])
  expect(view?.scoreParts).toEqual([])
  expect(view?.verdicts.find((v) => v.key === 'good')?.lines).toEqual(['Работа с ИИ: 36 мин', 'Зал был'])
  expect(view?.efforts.map((e) => [e.value, Math.round(e.ratio * 100), e.detail])).toEqual([['36 мин из 1 ч 15 мин', 48, ''], ['0 мин из 30 мин', 100, 'Закрыто']])
  expect(view?.food.map((f) => [f.title, f.value])).toEqual([['Калории', '1\u00a0540 из 2\u00a0200 ккал'], ['Белок', '82 из 120 г']])
  expect(view?.food[0].detail).toBe('2 приёма пищи')
  expect(view?.blind).toEqual([{ what: 'Телефон с 11:00 и сон за ночь', reason: 'сбор выключен в Focus', remedy: 'открой приложение, пропущенное догрузится' }])
})

test('a thread row says what happened last without ids or json', () => {
  const thread: Thread = {
    id: 'watch',
    title: 'Наблюдение',
    about: 'Что бот видит',
    writable: false,
    last_at: at(5),
    last_title: 'Работа стоит',
    last_status: 'skipped',
    running: true,
    runs: 4,
    prompt_tokens: 0,
    completion_tokens: 0,
    cached_tokens: 0,
    cost_usd: 0,
  }
  const row = threadRow(thread, true, new Date(at(0)))
  expect(row.line).toBe('Работа стоит · решил не писать')
  expect(row.running).toBe(true)
  expect(row.unread).toBe(true)
  expect(threadRow({ ...thread, last_title: undefined, last_status: undefined }, false).line).toBe('Что бот видит')
})

const said = (id: string, content: string, minutes: number, more: Partial<Message> = {}): Message => ({
  id,
  role: 'user',
  content,
  origin: 'dialog',
  run_id: null,
  attachments: null,
  created_at: at(minutes),
  ...more,
})

const sentAt = (minutes: number, content = 'да', held: Message[] = []) => ({ ...outgoing(content, [], null, held, new Date(at(minutes))), sentAt: at(minutes) })

test('each sent copy takes its own message, equal texts are not mixed up', () => {
  const first = sentAt(2)
  const second = sentAt(1.9)
  const one = settle([first, second], [said('m1', 'да', 1.95)])
  expect(one.map((c) => c.id)).toEqual([second.id])
  expect(settle(one, [said('m1', 'да', 1.95)])).toBe(one)
  expect(settle(one, [said('m1', 'да', 1.95), said('m2', 'да', 1.8)])).toEqual([])
})

test('an older message with the same text never swallows a new copy', () => {
  const old = said('m0', 'да', 1)
  const fresh = sentAt(0.9, 'да', [old])
  expect(settle([fresh], [old])).toEqual([fresh])
  const before = sentAt(1)
  expect(settle([before], [said('m1', 'да', 10)])).toEqual([before])
})

test('a copy matches by photos and by the message it answers', () => {
  const copy = { ...sentAt(1, ''), attachments: ['a', 'b'], replyTo: 'q1' }
  expect(settle([copy], [said('m1', '', 0.9, { attachments: ['a'] })])).toEqual([copy])
  expect(settle([copy], [said('m2', '', 0.9, { attachments: ['a', 'b'], reply_to_id: 'q2' })])).toEqual([copy])
  expect(settle([copy], [said('m3', '', 0.9, { attachments: ['a', 'b'], reply_to_id: 'q1' })])).toEqual([])
  expect(settle([copy], [said('m4', '', 0.9, { attachments: ['a', 'b'] })])).toEqual([])
})

test('the accepted copy is settled before the failed one', () => {
  const lost = { ...outgoing('да', [], null, [], new Date(at(2))), failed: true }
  const accepted = sentAt(1.9)
  expect(settle([lost, accepted], [said('m1', 'да', 1.8)]).map((c) => c.id)).toEqual([lost.id])
})

test('after a reload an unanswered copy is unsent and a long accepted one is gone', () => {
  const cut = outgoing('да', [], null, [], new Date(at(1)))
  const recent = sentAt(1)
  const stale = sentAt(30)
  const kept = revive([cut, recent, stale], Date.parse(at(0)))
  expect(kept.map((c) => [c.id, c.failed])).toEqual([
    [cut.id, true],
    [recent.id, false],
  ])
  const retried = again(kept[0], [said('m1', 'да', 0.5)], new Date(at(0)))
  expect(retried.failed).toBe(false)
  expect(settle([retried], [said('m1', 'да', 0.5)])).toEqual([retried])
})

test('a reply preview names a card by its title, photos by a word and drops markdown', () => {
  const card = { id: 'f', kind: 'meal', status: 'open' as const, text: 'Частые блюда', view: { kind: 'meal', title: 'Обед: что ты съел?', rows: null } }
  expect(previewOf(said('m', 'Что делал?', 1, { role: 'assistant', form: card }))).toBe('Обед: что ты съел?')
  expect(previewOf(said('m', '', 1, { attachments: ['a'] }))).toBe('Фото')
  expect(previewOf(said('m', '**Итог** дня\n\n- раз', 1))).toBe('Итог дня\nраз')
  expect(previewOf(said('m', '| Время | Задача |\n|---|---|', 1))).toBe('Время · Задача')
  expect(copyableText(said('m', '## Итог: **3 из 5**, `/day`', 1, { role: 'assistant' }))).toBe('Итог: 3 из 5, /day')
  expect(copyableText(said('m', '**как есть**', 1))).toBe('**как есть**')
})

test('tabs that do not fit give way whole, never the chosen one', () => {
  expect(fittingTabs([40, 40, 90], 200, 0)).toEqual([0, 1, 2])
  expect(fittingTabs([40, 40, 90, 50], 180, 0)).toEqual([0, 1, 2])
  expect(fittingTabs([40, 40, 90, 50], 180, 3)).toEqual([0, 1, 3])
  expect(fittingTabs([40, 90, 40], 100, 2)).toEqual([0, 2])
})
