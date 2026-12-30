import { expect, test, type Locator, type Page } from '@playwright/test'
import { join } from 'node:path'
import { picture } from '../fixtures.mjs'

const isPhone = () => test.info().project.name.startsWith('mobile')

async function shot(page: Page, name: string) {
  if (!process.env.UITEST_SHOTS) return
  await page.waitForTimeout(350)
  await page.screenshot({ path: join(process.env.UITEST_SHOTS, `${test.info().project.name}-${name}.png`) })
}

async function enter(page: Page, seen?: Record<string, string>) {
  await page.request.get('/test/reset')
  await page.addInitScript((stored) => {
    window.localStorage.setItem('chat_token', 'test-key')
    if (stored) window.localStorage.setItem('chat_seen', JSON.stringify(stored))
  }, seen)
  await page.goto('/')
  await expect(page.getByTestId('mine').first()).toBeVisible()
}

interface ServerState {
  sent: { text: string; attachments: string[]; reply_to?: string }[]
  sizes: number[]
  uploaded: number
  runFetches: number
  pressed: string[]
}

const state = async (page: Page, path = '/test/state') => (await (await page.request.get(path)).json()) as ServerState
const back = (page: Page) => page.evaluate(() => window.dispatchEvent(new Event('app-back', { cancelable: true })))
const message = (page: Page) => page.getByLabel('Сообщение', { exact: true })
const turnLines = (page: Page) => page.getByTestId('turn-line')
const steps = (page: Page) => page.getByTestId('step')

const tabsOf = (page: Page) => page.getByRole('tablist', { name: 'Потоки' })
const tabOf = (page: Page, title: string) => tabsOf(page).getByRole('tab', { name: title })
const filtersOf = (page: Page) => page.getByRole('tablist', { name: 'Показывать записи' })

async function openThread(page: Page, title: string) {
  if (isPhone()) {
    await tabOf(page, title).click()
  } else {
    await page.getByRole('navigation', { name: 'Потоки' }).getByRole('button', { name: title, exact: true }).click()
  }
  await expect(page.getByRole('heading', { name: title, level: 1 })).toBeVisible()
}

async function openMenu(page: Page, item: string) {
  await page.getByRole('button', { name: 'Ещё', exact: true }).click()
  await page.getByRole('menuitemradio', { name: item }).click()
}

async function closeDetails(page: Page) {
  const back = page.getByRole('button', { name: 'Назад' })
  if ((await back.count()) > 0) await back.click()
  else await page.getByRole('button', { name: 'Закрыть подробности' }).click()
}

async function pickFilter(page: Page, title: string) {
  await filtersOf(page).getByRole('tab', { name: title }).click()
}

async function addAction(page: Page, action: string) {
  await page.getByRole('button', { name: 'Добавить' }).click()
  await page.getByRole('dialog', { name: 'Добавить' }).getByRole('button', { name: action }).click()
}

const shutterOf = (page: Page) => page.getByRole('button', { name: 'Снять', exact: true })
const cameraOf = (page: Page) => page.getByTestId('camera')

async function openCamera(page: Page) {
  await page.getByRole('button', { name: 'Сфотографировать' }).click()
  await expect(shutterOf(page)).toBeEnabled()
}

async function shoot(page: Page, count: number) {
  for (let i = 1; i <= count; i += 1) {
    await shutterOf(page).click()
    await expect(cameraOf(page).getByTestId('buffer-photo')).toHaveCount(i)
  }
}

const png = (name: string, shade: number) => ({ name, mimeType: 'image/png', buffer: picture(shade, 90, 160) })

async function assertFits(page: Page, name: string) {
  const found = await page.evaluate(() => {
    const edge = window.innerWidth + 1
    const clipped = (el: HTMLElement) => {
      for (let parent = el.parentElement; parent && parent !== document.body; parent = parent.parentElement) {
        const overflow = getComputedStyle(parent).overflowX
        if (overflow !== 'visible' && parent.getBoundingClientRect().right <= edge) return true
      }
      return false
    }
    const wide = [...document.querySelectorAll<HTMLElement>('body *')]
      .filter((el) => el.getBoundingClientRect().width > 0 && el.getBoundingClientRect().right > edge && !clipped(el))
      .map((el) => `${el.tagName.toLowerCase()}.${String(el.className).slice(0, 40)}`)
    return { page: document.documentElement.scrollWidth - window.innerWidth, wide: wide.slice(0, 5) }
  })
  expect(found.page, `${name}: страница шире экрана`).toBeLessThanOrEqual(0)
  expect(found.wide, `${name}: элементы вылезли за правый край`).toEqual([])
}

const turnButtons = (page: Page) => page.getByTestId('run').locator('button[aria-expanded]')
const removedOf = (page: Page) => page.getByRole('button', { name: /Сообщение удалено/ })

async function assertTappable(target: Locator) {
  const box = (await target.boundingBox())!
  expect(box.height).toBeGreaterThanOrEqual(44)
  expect(box.width).toBeGreaterThanOrEqual(44)
}

async function assertWhole(frame: Locator, items: Locator) {
  await expect(async () => {
    const box = (await frame.boundingBox())!
    for (const item of await items.all()) {
      const at = (await item.boundingBox())!
      expect(at.x).toBeGreaterThanOrEqual(box.x - 0.5)
      expect(at.x + at.width).toBeLessThanOrEqual(box.x + box.width + 0.5)
    }
  }).toPass({ timeout: 3000 })
}

const filledButtons = (page: Page) =>
  page.evaluate(() =>
    [...document.querySelectorAll('button')].filter((b) => {
      const box = b.getBoundingClientRect()
      return box.width > 0 && getComputedStyle(b).backgroundColor === 'rgb(0, 125, 156)'
    }).length,
  )

test('the key is asked once and a wrong one is refused', async ({ page }) => {
  await page.request.get('/test/reset')
  await page.goto('/')
  await page.getByLabel('Ключ доступа').fill('wrong')
  await page.getByRole('button', { name: 'Войти' }).click()
  await expect(page.getByText('Ключ не подошёл')).toBeVisible()
  await shot(page, 'key')
  await page.getByLabel('Ключ доступа').fill('test-key')
  await page.getByRole('button', { name: 'Войти' }).click()
  await expect(page.getByText('Сколько я сегодня проработал').first()).toBeVisible()
  await page.reload()
  await expect(page.getByTestId('timeline')).toBeVisible()
})

test('a finished turn is one quiet line that opens into the whole journal', async ({ page }) => {
  await enter(page)
  await shot(page, 'dialog')
  await expect(turnLines(page).nth(0)).toHaveText(/^6 из 7 шагов · \d+ с$/)
  await expect(turnLines(page).nth(1)).toHaveText(/^5 шагов · \d+ с$/)
  await expect(turnLines(page).nth(2)).toHaveText(/^Ответ не отправлен · \d\d:\d\d$/)
  await expect(steps(page)).toHaveCount(0)
  await expect(page.getByText('Записываю еду: обед')).toHaveCount(0)
  const quiet = turnButtons(page).nth(1)
  expect(await quiet.evaluate((el) => [getComputedStyle(el).backgroundColor, getComputedStyle(el).borderTopWidth, getComputedStyle(el).boxShadow])).toEqual(['rgba(0, 0, 0, 0)', '0px', 'none'])
  await assertTappable(quiet)

  await turnLines(page).nth(0).click()
  await expect(steps(page)).toHaveCount(7)
  await expect(steps(page).filter({ hasText: 'Смотрю спорт' })).toContainText('Сервис спорта не ответил за 30 секунд')
  await expect(steps(page).filter({ hasText: 'Пишу ответ' })).toContainText('запрос повторён 2 раза')
  await expect(page.getByTestId('run').first()).toContainText(/7 шагов · .*токен.* · \$/)
  await shot(page, 'turn-open')
  await turnLines(page).nth(0).click()
  await expect(steps(page)).toHaveCount(0)

  await turnLines(page).nth(1).click()
  await expect(steps(page)).toHaveCount(5)
  await expect(steps(page).filter({ hasText: 'Записываю еду: обед' })).toContainText('540 ккал, Б 42, Ж 14, У 58')
  await turnLines(page).nth(1).click()
})

test('a failed answer is told once in one line and explains itself on a tap', async ({ page }) => {
  await enter(page)
  await expect(page.getByText('Ответ не отправлен')).toHaveCount(1)
  await expect(page.getByText('Модель не ответила')).toHaveCount(0)
  await expect(page.getByText('Решаю, что сделать')).toHaveCount(0)
  const line = turnButtons(page).nth(2)
  await assertTappable(line)
  expect((await turnLines(page).nth(2).boundingBox())!.height).toBeLessThanOrEqual(22)
  await line.click()
  await expect(page.getByTestId('turn-detail')).toHaveText(/^Модель не ответила вовремя\. Следующая попытка в \d\d:\d\d\.$/)
  await expect(page.getByText('Ответ не отправлен')).toHaveCount(1)
  await expect(steps(page)).toHaveCount(3)
  await expect(steps(page).filter({ hasText: 'Решаю, что сделать' })).toContainText('превышено время ожидания')
  await shot(page, 'error-open')
})

test('a change the bot did not speak of stays in sight', async ({ page }) => {
  await enter(page)
  await page.request.get('/test/silent')
  await expect(steps(page)).toHaveCount(1)
  await expect(steps(page).first()).toContainText('Записываю еду: перекус')
  await openMenu(page, 'Компактно')
  await expect(steps(page)).toHaveCount(0)
})

test('the density of the log is chosen in the menu', async ({ page }) => {
  await enter(page)
  await openMenu(page, 'Подробно')
  await expect(steps(page)).toHaveCount(15)
  await openMenu(page, 'Компактно')
  await expect(steps(page)).toHaveCount(0)
  await openMenu(page, 'Обычно')
  await expect(steps(page)).toHaveCount(0)
})

test('nothing technical reaches the screen of the dialog', async ({ page }) => {
  await enter(page)
  await openMenu(page, 'Подробно')
  const text = (await page.locator('body').innerText()).replace(/\s+/g, ' ')
  expect(text).not.toMatch(/pomodoro_sessions|tasks_list_day|sport_overview|log_meal|food_search|thinkingmachines|The user asks|"date"|\{"/)
})

test('step details come on demand and read as labelled lines', async ({ page }) => {
  await enter(page)
  expect((await state(page)).runFetches).toBe(0)
  await turnLines(page).nth(0).click()
  await steps(page).filter({ hasText: 'Смотрю сессии помидоров' }).click()
  const details = page.getByTestId('step-details')
  await expect(details).toContainText('Смотрю сессии помидоров за 15 декабря')
  await expect(details.getByText('Запрос', { exact: true })).toBeVisible()
  await expect(details).toContainText('Сессий')
  await expect(details).toContainText('1 ч 15 мин')
  await expect(details).not.toContainText('pomodoro_sessions')
  await expect(details).not.toContainText('"date"')
  expect((await state(page)).runFetches).toBe(1)
  await details.getByRole('button', { name: 'Как есть' }).click()
  await expect(details).toContainText('"date": "2026-12-15"')
  await shot(page, 'step-tool')
  await closeDetails(page)
  await expect(details).toHaveCount(0)

  await steps(page).filter({ hasText: 'Пишу ответ' }).click()
  await expect(details).toContainText('gpt-oss-20b')
  await expect(details).toContainText('Запросов')
  await expect(details).toContainText(/вход 7\s100/)
  await expect(details).toContainText(/размышления 90/)
  await expect(details).not.toContainText('The sport service failed')
  await details.getByRole('button', { name: 'Размышления' }).click()
  await expect(details).toContainText('The sport service failed twice')
  await shot(page, 'step-model')
  await closeDetails(page)

  await steps(page).filter({ hasText: 'Смотрю спорт' }).click()
  await expect(details.getByText('Сервис спорта не ответил за 30 секунд').first()).toBeVisible()
  await expect(details).not.toContainText('context deadline')
  await details.getByRole('button', { name: 'Как есть' }).click()
  await expect(details).toContainText('context deadline exceeded')
})

test('a message the bot wrote by itself opens the run behind it', async ({ page }) => {
  await enter(page)
  await page.getByRole('button', { name: 'Почему написал' }).first().click()
  const details = page.getByTestId('run-details')
  await expect(details).toContainText('Дела стоят, телефон в руках')
  await expect(details).toContainText('Написал в чат')
  await expect(details.getByTestId('step')).toHaveCount(2)
  await expect(details).toContainText('Отправляю сообщение')
  await shot(page, 'why')
  await details.getByTestId('step').filter({ hasText: 'Пишу сообщение' }).click()
  await expect(page.getByTestId('step-details')).toContainText('Пишу сообщение')
  await closeDetails(page)
  await expect(details).toBeVisible()
  await closeDetails(page)
  await expect(details).toHaveCount(0)
})

test('corrections and removals of the bot stay visible', async ({ page }) => {
  await enter(page)
  const gone = removedOf(page)
  await expect(gone).toBeVisible()
  await assertTappable(gone)
  await expect(page.getByText('Ты отвлёкся на 20 минут.')).toHaveCount(0)
  await gone.click()
  await expect(page.getByText('Ты отвлёкся на 20 минут.')).toBeVisible()
  await shot(page, 'removed-open')
  const edited = page.getByRole('button', { name: 'исправлено' })
  await assertTappable(edited)
  await assertTappable(page.getByRole('button', { name: 'Почему написал' }).first())
  await edited.click()
  await expect(page.getByText('Было: Тренировки не было.')).toBeVisible()
})

test('the time shares the line of a short answer and stays inside the bubble', async ({ page }) => {
  await enter(page)
  const text = await say(page, 'Готово')
  const bubble = (await text.boundingBox())!
  expect(bubble.height).toBeLessThanOrEqual(26)
  const stamp = (await botOf(page, 'Готово').getByTestId('stamp').boundingBox())!
  expect(stamp.y).toBeLessThan(bubble.y + bubble.height)
  expect(stamp.y + stamp.height).toBeLessThanOrEqual(bubble.y + bubble.height + 2)
})

test('a turn stands close to its answer and apart from the other author', async ({ page }) => {
  await enter(page)
  const gap = async (above: Locator, below: Locator) => {
    const a = (await above.boundingBox())!
    const b = (await below.boundingBox())!
    return b.y - (a.y + a.height)
  }
  const line = turnLines(page).nth(1)
  const asked = page.locator('[data-message]').filter({ has: page.getByTestId('mine').filter({ hasText: 'Обед: гречка' }) })
  const answer = botOf(page, 'Записал обед').getByText('Записал обед')
  expect(await gap(line, answer)).toBeLessThan(await gap(asked, line))
})

test('two quiet lines in a row keep a finger apart', async ({ page }) => {
  await enter(page)
  const centre = async (target: Locator) => {
    const box = (await target.boundingBox())!
    return box.y + box.height / 2
  }
  const failed = turnButtons(page).nth(2)
  expect(Math.abs((await centre(failed)) - (await centre(removedOf(page))))).toBeGreaterThanOrEqual(44)
})

async function assertApart(tabs: Locator) {
  await expect(async () => {
    const labels = await tabs.getByRole('tab').evaluateAll((all) => all.map((tab) => tab.firstElementChild!.getBoundingClientRect()).map(({ left, right }) => ({ left, right })))
    for (const [i, label] of labels.entries()) if (i > 0) expect(label.left - labels[i - 1].right).toBeGreaterThanOrEqual(11.5)
  }).toPass({ timeout: 3000 })
}

test('no tab and no quick action is cut in half', async ({ page }) => {
  test.skip(!isPhone(), 'вкладки и быстрые действия только на телефоне')
  await enter(page)
  for (const width of [360, 393]) {
    await page.setViewportSize({ width, height: 800 })
    await expect(tabsOf(page).getByRole('tab')).toHaveCount(5)
    await assertWhole(tabsOf(page), tabsOf(page).getByRole('tab'))
    await assertWhole(tabsOf(page), tabsOf(page).getByTestId('fresh'))
    await assertApart(tabsOf(page))
    const group = page.getByRole('group', { name: 'Быстрые действия' })
    await assertWhole(group, group.getByRole('button'))
    const row = (await group.boundingBox())!
    for (const chip of await group.getByRole('button').all()) expect((await chip.boundingBox())!.y).toBeLessThan(row.y + row.height - 8)
  }

  await page.addStyleTag({ content: '.text-sub { font-size: 21px !important; line-height: 28px !important }' })
  await page.setViewportSize({ width: 360, height: 740 })
  await expect.poll(() => tabsOf(page).getByRole('tab').count()).toBeLessThan(5)
  await assertWhole(tabsOf(page), tabsOf(page).getByRole('tab'))
  await assertApart(tabsOf(page))
  const group = page.getByRole('group', { name: 'Быстрые действия' })
  const box = (await group.boundingBox())!
  for (const chip of await group.getByRole('button').all()) {
    const at = (await chip.boundingBox())!
    const inside = at.y < box.y + box.height - 8
    if (inside) expect(at.x + at.width).toBeLessThanOrEqual(box.x + box.width + 0.5)
    else expect(at.y).toBeGreaterThanOrEqual(box.y + box.height - 0.5)
  }
  await shot(page, 'big-font')
  await page.getByRole('button', { name: 'Ещё', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Данные' }).click()
  await expect(tabOf(page, 'Данные')).toHaveAttribute('aria-selected', 'true')
  await assertWhole(tabsOf(page), tabsOf(page).getByRole('tab'))
})

async function tornWords(table: Locator): Promise<string[]> {
  return table.evaluate((node) => {
    const torn: string[] = []
    const walker = document.createTreeWalker(node, NodeFilter.SHOW_TEXT)
    for (let text = walker.nextNode(); text; text = walker.nextNode()) {
      for (const word of (text.textContent ?? '').matchAll(/[^\s-]+/g)) {
        const range = document.createRange()
        range.setStart(text, word.index!)
        range.setEnd(text, word.index! + word[0].length)
        if (new Set([...range.getClientRects()].map((rect) => Math.round(rect.top))).size > 1) torn.push(word[0])
      }
    }
    return torn
  })
}

test('a table in a message is sized by its words and tears none', async ({ page }) => {
  await enter(page)
  const table = page.getByTestId('bot').filter({ hasText: 'Сегодня ты отработал' }).getByRole('table')
  await expect(table).toBeVisible()
  for (const large of [false, true]) {
    if (large) await page.addStyleTag({ content: '.text-sub { font-size: 18.2px !important; line-height: 26px !important } .text-cap { font-size: 15.6px !important; line-height: 21px !important }' })
    for (const width of [360, 393]) {
      await page.setViewportSize({ width, height: 852 })
      await expect.poll(() => tornWords(table)).toEqual([])
      expect(await table.evaluate((node) => node.parentElement!.scrollWidth - node.parentElement!.clientWidth), `overflow at ${width}px, large text ${large}`).toBeLessThanOrEqual(1)
    }
  }
})

test('a failed answer says when it was and stands apart from the next message', async ({ page }) => {
  await enter(page)
  const line = turnLines(page).nth(2)
  await expect(line).toHaveText(/^Ответ не отправлен · \d\d:\d\d$/)
  const said = (await line.boundingBox())!
  const next = (await page.getByTestId('bot').filter({ hasText: 'Тренировка записана' }).boundingBox())!
  expect(next.y - (said.y + said.height)).toBeGreaterThanOrEqual(12)
})

test('the small words under a message are wide enough to tap and never share a finger', async ({ page }) => {
  await enter(page)
  const small = page.getByTestId('stamp').getByRole('button')
  await expect(small.first()).toBeAttached()
  for (const large of [false, true]) {
    if (large) await page.addStyleTag({ content: '.text-cap { font-size: 15.6px !important; line-height: 21px !important }' })
    for (const width of [360, 393]) {
      await page.setViewportSize({ width, height: 852 })
      for (const button of await small.all()) {
        await button.scrollIntoViewIfNeeded()
        await button.evaluate((node) => node.scrollIntoView({ block: 'center' }))
        const wrong = await button.evaluate((node) => {
          const box = node.getBoundingClientRect()
          const x = box.left + box.width / 2
          const y = box.top + box.height / 2
          const missed = [[0, 0], [-21, 0], [21, 0], [0, -21], [0, 21]].filter(([dx, dy]) => !node.contains(document.elementFromPoint(x + dx, y + dy)))
          const shared = [...document.querySelectorAll('[data-testid="timeline"] button')].filter((other) => {
            const at = other.getBoundingClientRect()
            return other !== node && Math.min(at.right, box.right) - Math.max(at.left, box.left) > 0.5 && Math.min(at.bottom, box.bottom) - Math.max(at.top, box.top) > 0.5
          })
          return { small: box.width < 43.5 || box.height < 43.5, missed, shared: shared.map((other) => other.textContent) }
        })
        expect(wrong, `${await button.textContent()} at ${width}px, large text ${large}`).toEqual({ small: false, missed: [], shared: [] })
      }
    }
  }
})

test('a photo opens on a solid screen as wide as the phone', async ({ page }) => {
  await enter(page)
  await page.getByRole('button', { name: 'Открыть фото' }).first().click()
  const viewer = page.getByRole('dialog', { name: 'Фото' })
  const picture = viewer.locator('img')
  await expect(picture).toBeVisible()
  expect(await viewer.evaluate((node) => getComputedStyle(node).backgroundColor)).toMatch(/^rgb\(/)
  await expect.poll(async () => Math.round((await picture.boundingBox())!.width)).toBe(page.viewportSize()!.width)
  expect(await picture.evaluate((node) => getComputedStyle(node).objectFit)).toBe('contain')
})

test('long answers are clamped, formatted and can be opened', async ({ page }) => {
  await enter(page)
  const answer = page.getByTestId('bot').filter({ hasText: 'Сегодня ты отработал' })
  await expect(answer.getByRole('table')).toBeVisible()
  await expect(answer.locator('strong')).toContainText('3 помидора из 5')
  await expect(answer.getByText('Загляни в раздел')).toHaveCount(0)
  await answer.getByRole('button', { name: 'Показать полностью' }).click()
  await expect(answer.getByText('Загляни в раздел «Спорт»')).toBeVisible()
  await expect(answer.getByRole('link').or(answer.getByRole('button', { name: /example\.com/ }))).toBeVisible()
  await expect(answer.locator('code')).toHaveText('/day')
  await shot(page, 'answer-full')
  await answer.getByRole('button', { name: 'Свернуть' }).click()
  await expect(answer.getByText('Загляни в раздел')).toHaveCount(0)
})

test('every message shows its time without a tap', async ({ page }) => {
  await enter(page)
  const mine = page.getByTestId('mine').filter({ hasText: 'Привет, что у меня на сегодня?' })
  await expect(mine.getByText(/^\d\d:\d\d$/)).toBeVisible()
  const bot = page.getByTestId('bot').filter({ hasText: 'Тренировка записана: 36 минут.' })
  await expect(bot.getByText(/\d\d:\d\d$/)).toBeVisible()
})

test('messages of one sender in a row are grouped and the time is shown once', async ({ page }) => {
  await enter(page)
  await page.request.get('/test/say?text=Первое подряд')
  await page.request.get('/test/say?text=Второе подряд')
  const first = page.getByTestId('bot').filter({ hasText: 'Первое подряд' })
  const second = page.getByTestId('bot').filter({ hasText: 'Второе подряд' })
  await expect(second).toBeVisible()
  await expect(first.getByText(/^\d\d:\d\d$/)).toHaveCount(0)
  await expect(second.getByText(/^\d\d:\d\d$/)).toBeVisible()
  const a = (await first.boundingBox())!
  const b = (await second.boundingBox())!
  expect(b.y - (a.y + a.height)).toBeLessThan(8)
})

test('a message shows the work live and then the answer', async ({ page }) => {
  await enter(page)
  await message(page).fill('что дальше')
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(page.getByLabel('идёт')).toBeVisible()
  await expect(turnLines(page).last()).toHaveText(/^.+ · \d+ с$/)
  await expect(steps(page)).toHaveCount(0)
  await expect(page.getByText('Смотрю задачи на 15 декабря').last()).toBeVisible()
  await shot(page, 'live')
  await expect(page.getByTestId('timeline').getByText('Принял: что дальше')).toBeVisible({ timeout: 20_000 })
  await expect(page.getByTestId('mine').filter({ hasText: 'что дальше' })).toHaveCount(1)
  await expect(page.getByLabel('идёт')).toHaveCount(0)
  await expect(message(page)).toHaveValue('')
})

test('a refused message stays in the field', async ({ page }) => {
  await enter(page)
  await message(page).fill('откажись')
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(page.getByRole('alert')).toContainText('слишком большое сообщение')
  await expect(message(page)).toHaveValue('откажись')
  await expect(page.getByTestId('mine').filter({ hasText: 'откажись' })).toHaveCount(0)
  await shot(page, 'send-refused')
  await page.getByRole('button', { name: 'Скрыть ошибку' }).click()
  await expect(page.getByRole('alert')).toHaveCount(0)
  await expect(message(page)).toHaveValue('откажись')
})

test('a message the server did not take stays in the feed with a retry', async ({ page }) => {
  await enter(page)
  await message(page).fill('сломайся')
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(unsentOf(page)).toContainText('сломайся')
  await expect(unsentOf(page)).toContainText('Не отправлено')
  await expect(message(page)).toHaveValue('')
  await expect(page.getByRole('alert')).toHaveCount(0)
  await unsentOf(page).getByRole('button', { name: 'Повторить' }).click()
  await expect(unsentOf(page)).toContainText('Не отправлено')
  await expect(unsentOf(page)).toHaveCount(1)
})

test('a chat that did not open says so and opens on retry', async ({ page }) => {
  await page.request.get('/test/reset')
  await page.addInitScript(() => window.localStorage.setItem('chat_token', 'test-key'))
  let down = true
  await page.route('**/api/threads**', async (route) => {
    if (down) await route.abort('connectionrefused')
    else await route.continue()
  })
  await page.goto('/')
  const failed = page.getByRole('alert')
  await expect(failed).toContainText('Чат не открылся')
  await expect(failed).toContainText('Нет связи с ботом')
  await shot(page, 'load-failed')
  down = false
  await failed.getByRole('button', { name: 'Повторить' }).click()
  await expect(page.getByTestId('mine').first()).toBeVisible()
  await expect(page.getByRole('alert')).toHaveCount(0)
})

test('quick actions wait above the field while it is empty and give way to typing', async ({ page }) => {
  await enter(page)
  const group = page.getByRole('group', { name: 'Быстрые действия' })
  await expect(group).toBeVisible()
  for (const title of ['Частые блюда', 'Тренировка', 'Снять еду']) {
    await expect(group.getByRole('button', { name: title })).toBeVisible()
    if (isPhone()) expect((await group.getByRole('button', { name: title }).boundingBox())!.height).toBeGreaterThanOrEqual(48)
  }
  await message(page).focus()
  await expect(group).toHaveCount(0)
  await message(page).fill('что-то')
  await message(page).blur()
  await expect(group).toHaveCount(0)
  await message(page).fill('')
  await message(page).blur()
  await expect(group).toBeVisible()
  await group.getByRole('button', { name: 'Частые блюда' }).click()
  await expect(page.getByTestId('form')).toContainText('Гречка варёная с маслом')
})

test('the jump to the end is a centered button that shows only when far from the end', async ({ page }) => {
  await enter(page)
  const jump = page.getByRole('button', { name: 'Вниз' })
  await expect(jump).toHaveCount(0)
  await page.getByTestId('timeline').evaluate((box) => (box.scrollTop = 0))
  await expect(jump).toBeVisible()
  const button = (await jump.boundingBox())!
  const feed = (await page.getByTestId('timeline').boundingBox())!
  expect(Math.abs(button.x + button.width / 2 - (feed.x + feed.width / 2))).toBeLessThan(2)
  expect(button.width).toBeGreaterThanOrEqual(48)
  await shot(page, 'jump')
  await jump.click()
  await expect(jump).toHaveCount(0)
})

test('the sheet closes when pulled down by its handle', async ({ page }) => {
  await enter(page)
  await page.getByRole('button', { name: 'Добавить' }).click()
  const sheet = page.getByRole('dialog', { name: 'Добавить' })
  await page.waitForTimeout(450)
  const handle = (await sheet.getByTestId('sheet-handle').boundingBox())!
  const x = handle.x + handle.width / 2
  const y = handle.y + 8
  await page.mouse.move(x, y)
  await page.mouse.down()
  await page.mouse.move(x, y + 50, { steps: 4 })
  await page.mouse.move(x, y + 170, { steps: 6 })
  await page.mouse.up()
  await expect(sheet).toHaveCount(0)
  await page.getByRole('button', { name: 'Добавить' }).click()
  await expect(sheet).toBeVisible()
  await sheet.getByRole('button', { name: 'Закрыть' }).click()
  await expect(sheet).toHaveCount(0)
})

test('the plus button opens the actions in a sheet with big rows', async ({ page }) => {
  await enter(page)
  await page.getByRole('button', { name: 'Добавить' }).click()
  const sheet = page.getByRole('dialog', { name: 'Добавить' })
  await page.waitForTimeout(450)
  for (const title of ['Снять фото', 'Выбрать из галереи', 'Частые блюда', 'Записать тренировку']) {
    const row = sheet.getByRole('button', { name: title })
    await expect(row).toBeVisible()
    if (isPhone()) expect((await row.boundingBox())!.height).toBeGreaterThanOrEqual(48)
  }
  await expect(sheet.getByRole('button', { name: 'Закрыть' })).toBeVisible()
  await shot(page, 'add-sheet')
  await sheet.getByRole('button', { name: 'Закрыть' }).click()
  await expect(sheet).toHaveCount(0)
})

test('the camera stays open and shows every shot in a buffer', async ({ page }) => {
  await enter(page)
  await openCamera(page)
  const camera = cameraOf(page)
  await expect(camera.getByText('Снимай сверху и сбоку; рядом положи вилку или ладонь для масштаба')).toBeVisible()
  await shoot(page, 3)
  await expect(camera.getByTestId('buffer-count')).toHaveText('3 из 8')
  await expect(camera.getByText('Снимай сверху')).toHaveCount(0)
  await expect(shutterOf(page)).toBeEnabled()
  await expect(camera).toBeVisible()
  await expect.poll(async () => (await state(page)).uploaded).toBe(3)
  await shot(page, 'camera-buffer')

  await camera.getByRole('button', { name: 'Убрать снимок' }).first().click()
  await expect(camera.getByTestId('buffer-photo')).toHaveCount(2)
  await expect(camera.getByTestId('buffer-count')).toHaveText('2 из 8')

  await camera.getByRole('button', { name: 'Открыть снимок' }).first().click()
  await expect(page.getByTestId('camera-preview')).toBeVisible()
  await shot(page, 'camera-preview')
  expect(await back(page)).toBe(false)
  await expect(page.getByTestId('camera-preview')).toHaveCount(0)
  await expect(camera).toBeVisible()
  expect(await back(page)).toBe(false)
  await expect(camera).toHaveCount(0)
  await expect(page.getByTestId('photo')).toHaveCount(2)

  await openCamera(page)
  await expect(camera.getByTestId('buffer-photo')).toHaveCount(2)
  await camera.getByRole('button', { name: 'Готово (2)' }).click()
  await expect(camera).toHaveCount(0)
  await message(page).fill('ужин')
  await shot(page, 'photos-in-composer')
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(page.getByTestId('timeline').getByText('Принял: ужин')).toBeVisible()
  await expect(page.getByTestId('photo')).toHaveCount(0)
  const after = await state(page)
  expect(after.sent[0].attachments).toHaveLength(2)
  expect(after.uploaded).toBe(3)
  expect(Math.min(...after.sizes)).toBeGreaterThan(1000)
  await expect(page.getByTestId('mine').filter({ hasText: 'ужин' }).getByRole('button', { name: 'Открыть фото' })).toHaveCount(2)
})

test('the ninth photo is refused out loud and never uploaded', async ({ page }) => {
  await enter(page)
  await openCamera(page)
  await shoot(page, 8)
  await expect(shutterOf(page)).toBeDisabled()
  await expect(cameraOf(page).getByText('Максимум 8 фото')).toBeVisible()
  await expect(cameraOf(page).getByTestId('buffer-count')).toHaveText('8 из 8')
  await shot(page, 'camera-limit')
  await expect.poll(async () => (await state(page)).uploaded).toBe(8)
  await cameraOf(page).getByRole('button', { name: 'Готово (8)' }).click()
  await page.locator('input[type=file]').setInputFiles([png('a.png', 10), png('b.png', 60)])
  await expect(page.getByRole('status').filter({ hasText: 'Добавлено 0 из 2: максимум 8 фото' })).toBeVisible()
  await expect(page.getByTestId('photo')).toHaveCount(8)
  await page.waitForTimeout(600)
  expect((await state(page)).uploaded).toBe(8)
})

test('the gallery adds to the same buffer while the camera is open', async ({ page }) => {
  await enter(page)
  await openCamera(page)
  await shoot(page, 1)
  const chooser = page.waitForEvent('filechooser')
  await cameraOf(page).getByRole('button', { name: 'Выбрать из галереи' }).first().click()
  await (await chooser).setFiles([png('a.png', 30), png('b.png', 80)])
  await expect(cameraOf(page).getByTestId('buffer-photo')).toHaveCount(3)
  await expect(cameraOf(page).getByTestId('buffer-count')).toHaveText('3 из 8')
})

test('a photo that failed to upload can be tried again', async ({ page }) => {
  await enter(page)
  let fail = true
  await page.route('**/api/attachments', async (route) => {
    if (route.request().method() === 'POST' && fail) await route.fulfill({ status: 502, contentType: 'application/json', body: '{"error":{"message":"нет"}}' })
    else await route.continue()
  })
  await page.locator('input[type=file]').setInputFiles([png('a.png', 40)])
  const retry = page.getByRole('button', { name: 'Повторить загрузку фото' })
  await expect(retry).toBeVisible()
  await message(page).fill('с фото')
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Фото не загрузилось' })).toBeVisible()
  expect((await state(page)).sent).toHaveLength(0)
  fail = false
  await retry.click()
  await expect(retry).toHaveCount(0)
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(page.getByTestId('timeline').getByText('Принял: с фото')).toBeVisible()
})

test('without access to the camera the page says so and offers the gallery', async ({ page }) => {
  await page.addInitScript(() => {
    const devices = navigator.mediaDevices
    const real = devices.getUserMedia.bind(devices)
    Object.assign(window, { cameraDenied: true })
    devices.getUserMedia = (constraints) =>
      (window as unknown as { cameraDenied: boolean }).cameraDenied ? Promise.reject(new DOMException('denied', 'NotAllowedError')) : real(constraints)
  })
  await enter(page)
  await page.getByRole('button', { name: 'Сфотографировать' }).click()
  const problem = page.getByTestId('camera-problem')
  await expect(problem).toContainText('Нет доступа к камере')
  await expect(problem.getByRole('button', { name: 'Выбрать из галереи' })).toBeVisible()
  await expect(shutterOf(page)).toBeDisabled()
  await shot(page, 'camera-denied')
  await page.evaluate(() => Object.assign(window, { cameraDenied: false }))
  await problem.getByRole('button', { name: 'Повторить' }).click()
  await expect(shutterOf(page)).toBeEnabled()
  await expect(problem).toHaveCount(0)
})

test('back closes the layers one by one: details, camera, thread, then leaves', async ({ page }) => {
  await enter(page)
  await turnLines(page).nth(0).click()
  await steps(page).filter({ hasText: 'Смотрю спорт' }).click()
  await expect(page.getByTestId('step-details')).toBeVisible()
  expect(await back(page)).toBe(false)
  await expect(page.getByTestId('step-details')).toHaveCount(0)
  await openCamera(page)
  expect(await back(page)).toBe(false)
  await expect(cameraOf(page)).toHaveCount(0)
  await openThread(page, 'Данные')
  await expect(message(page)).toBeHidden()
  expect(await back(page)).toBe(false)
  await expect(message(page)).toBeVisible()
  expect(await back(page)).toBe(true)
})

test('the spending page of a phone opens from the menu and closes with back', async ({ page }) => {
  test.skip(!isPhone(), 'расходы отдельной страницей только на телефоне')
  await enter(page)
  await page.getByRole('button', { name: 'Ещё', exact: true }).click()
  await page.getByTestId('usage-line').click()
  await expect(page.getByRole('dialog', { name: 'Расходы' })).toBeVisible()
  await expect(page.getByTestId('usage')).toContainText('За месяц')
  expect(await back(page)).toBe(false)
  await expect(page.getByRole('dialog', { name: 'Расходы' })).toHaveCount(0)
})

test('on a phone the threads are tabs under the title and the open one is selected', async ({ page }) => {
  test.skip(!isPhone(), 'вкладки потоков только на телефоне')
  await enter(page)
  const tabs = tabsOf(page)
  await expect(tabs.getByRole('tab')).toHaveCount(5)
  await expect(tabOf(page, 'Чат')).toHaveAttribute('aria-selected', 'true')
  await expect(tabOf(page, 'Наблюдение')).toHaveAttribute('aria-selected', 'false')
  await expect(tabOf(page, 'Наблюдение').getByTestId('fresh')).toBeVisible()
  for (const title of ['Чат', 'План дня', 'Наблюдение', 'Спорт и питание', 'Данные']) expect((await tabOf(page, title).boundingBox())!.height).toBeGreaterThanOrEqual(48)
  await tabOf(page, 'Данные').click()
  await expect(tabOf(page, 'Данные')).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByRole('heading', { name: 'Данные', level: 1 })).toBeVisible()
  await shot(page, 'tabs-data')
})

test('threads show what happened last, unread marks and the spending', async ({ page }) => {
  test.skip(isPhone(), 'список с последними строками только на широком экране')
  await enter(page)
  const list = page.getByRole('navigation', { name: 'Потоки' })
  for (const title of ['Чат', 'План дня', 'Наблюдение', 'Спорт и питание', 'Данные']) await expect(list.getByRole('button', { name: title, exact: true })).toBeVisible()
  const watch = list.getByRole('button', { name: 'Наблюдение', exact: true })
  await expect(watch).toContainText('Проверка своих сообщений')
  await expect(watch.getByTestId('fresh')).toBeVisible()
  await expect(list.getByRole('button', { name: 'План дня', exact: true })).toContainText('Отчёт о дне: 15 декабря')
  await expect(list.getByRole('button', { name: 'Чат', exact: true })).toContainText('Тренировка записана: 36 минут.')
  await shot(page, 'threads')
  await page.getByRole('button', { name: /Потрачено сегодня/ }).click()
  const usage = page.getByTestId('usage')
  await expect(usage).toContainText('За месяц')
  await expect(usage).toContainText('inkling-2-small')
  await expect(usage).toContainText('muse-ember')
  await expect(usage).not.toContainText('thinkingmachines')
  await shot(page, 'usage')
})

test('the spending shows the models and hides the technical names', async ({ page }) => {
  test.skip(!isPhone(), 'на широком экране расходы в списке потоков')
  await enter(page)
  await page.getByRole('button', { name: 'Ещё', exact: true }).click()
  await expect(page.getByTestId('usage-line')).toContainText('$0,021')
  await page.getByTestId('usage-line').click()
  const usage = page.getByTestId('usage')
  await expect(usage).toContainText('За месяц')
  await expect(usage).toContainText('inkling-2-small')
  await expect(usage).toContainText('muse-ember')
  await expect(usage).not.toContainText('thinkingmachines')
  await shot(page, 'usage')
})

test('a background thread is a readable journal, not cards', async ({ page }) => {
  await enter(page)
  await openThread(page, 'Наблюдение')
  await expect(message(page)).toBeHidden()
  await expect(page.getByText('Только чтение')).toBeVisible()
  const entries = page.getByTestId('run')
  const series = entries.filter({ hasText: /\d+ проверок/ }).first()
  await expect(series).toContainText('Замечаний нет')
  await expect(series).toContainText(/\d\d:\d\d–\d\d:\d\d/)
  await expect(entries.filter({ hasText: 'Работа стоит' })).toContainText('Не писал: идёт помидор «Английский»')
  await expect(entries.filter({ hasText: 'Работа стоит' })).toContainText('6 раз')
  await expect(entries.filter({ hasText: 'Отдых за ноутбуком' })).toContainText('Ошибка')
  await expect(entries.filter({ hasText: 'Дела стоят, телефон в руках' })).toContainText('Сделано')
  await expect(page.getByText('Let me analyze')).toHaveCount(0)
  await shot(page, 'journal')

  await entries.filter({ hasText: 'Отдых за ноутбуком' }).click()
  await expect(steps(page)).toHaveCount(2)
  await expect(steps(page).first()).toContainText('Пишу сообщение')
  await expect(steps(page).first()).toContainText('Модель не ответила: превышено время ожидания')
  await expect(steps(page).first()).toContainText('запрос повторён 3 раза')
  await shot(page, 'journal-open')
  await steps(page).first().click()
  await expect(page.getByTestId('step-details')).toContainText('Модель не ответила')
  await closeDetails(page)
})

test('the journal is filtered by status', async ({ page }) => {
  await enter(page)
  await openThread(page, 'Наблюдение')
  const entries = page.getByTestId('run')
  await expect(entries.first()).toBeVisible()
  const all = await entries.count()
  await pickFilter(page, 'Ошибки')
  await expect(entries).toHaveCount(1)
  await expect(entries.first()).toContainText('Отдых за ноутбуком')
  await shot(page, 'journal-errors')
  await pickFilter(page, 'Сделано')
  await expect(entries).toHaveCount(1)
  await expect(entries.first()).toContainText('Дела стоят')
  await pickFilter(page, 'Решил не писать')
  await expect(entries).toHaveCount(all - 2)
  await expect(page.getByText('Ошибка', { exact: true })).toHaveCount(0)
  await pickFilter(page, 'Всё')
  await expect(entries).toHaveCount(all)
})

const reportEntry = (page: Page, day: string) => page.getByTestId('run').filter({ hasText: `Отчёт о дне: ${day}` })

const showFromStart = (page: Page, day: string) => reportEntry(page, day).evaluate((el) => el.scrollIntoView({ block: 'start' }))

const scrollBy = (page: Page, pixels: number) => page.getByTestId('timeline').evaluate((box, by) => (box.scrollTop += by), pixels)

test('a day report without a score shows the useful time, efforts, food and what is not seen', async ({ page }) => {
  await enter(page)
  await openThread(page, 'План дня')
  const report = reportEntry(page, '15 декабря').getByTestId('day-report')
  await expect(report).toBeVisible()
  await expect(report.locator('p').first()).toHaveText('Подъём в 10:13, на 4 ч 13 мин позже плана, тренировка в 07:10 пришлась на сон')
  await expect(report).toContainText('Полезное время, без оценки')
  await expect(report).toContainText('4 ч 36 мин')
  await expect(report).toContainText('из 6 ч')
  await expect(report).not.toContainText('из 10')
  await expect(report.getByText('Из чего оценка')).toHaveCount(0)
  await expect(report).toContainText('Подъём в 10:13 по данным сна')
  await expect(report).toContainText('Работа с 12:00 до 18:36')
  for (const word of ['Продуктивно', 'Не за экраном', 'Без данных']) await expect(report.getByText(word, { exact: true }).first()).toBeVisible()
  await expect(report.getByText('Спорт', { exact: true })).toHaveCount(0)
  await expect(report.getByText('Задачи на объём')).toBeVisible()
  await expect(report.getByRole('progressbar', { name: 'Работа с ИИ' })).toHaveAttribute('aria-valuenow', '48')
  await expect(report.getByRole('progressbar', { name: /Отчёт для заказчика/ })).toHaveAttribute('aria-valuenow', '100')
  await expect(report).toContainText('36 мин из 1 ч 15 мин')
  await expect(report).toContainText('Закрыто')
  await expect(report.getByText('Еда', { exact: true })).toBeVisible()
  await expect(report).toContainText(/1\s540 из 2\s200 ккал/)
  await expect(report).toContainText('2 приёма пищи')
  await expect(report).toContainText('82 из 120 г')
  await expect(report.getByRole('listitem').filter({ hasText: 'Продуктивных 4 ч 36 мин при цели 6 ч' })).toHaveCount(1)
  await expect(report.getByRole('listitem').filter({ hasText: 'Подъём на 4 ч 13 мин позже плана' })).toHaveCount(1)
  await expect(report.getByRole('heading', { name: 'Чего не видно' })).toBeVisible()
  await expect(report).toContainText('Телефон с 11:00 и сон за ночь')
  await expect(report).toContainText('сбор выключен в Focus')
  await expect(report).toContainText('Что сделать: открой приложение, пропущенное догрузится')
  await showFromStart(page, '15 декабря')
  await shot(page, 'report-blind')
  await scrollBy(page, 620)
  await shot(page, 'report-blind-lower')
  await page.getByTestId('timeline').evaluate((box) => (box.scrollTop = box.scrollHeight))
  await shot(page, 'report-blind-end')
})

test('the plan thread shows the day report with a score as a report', async ({ page }) => {
  await enter(page)
  await openThread(page, 'План дня')
  await reportEntry(page, '14 декабря').click()
  const report = reportEntry(page, '14 декабря').getByTestId('day-report')
  await expect(report).toBeVisible()
  await expect(report).toContainText('Оценка дня')
  await expect(report).toContainText('6,8')
  await expect(report).toContainText('из 10')
  await expect(report.locator('p').first()).toHaveText('Рабочий день на 5 ч 12 мин, спорт был, вечер ушёл в отвлечения')
  for (const word of ['Продуктивно', 'Спорт', 'Нейтрально', 'Отвлечения', 'Без данных']) await expect(report.getByText(word, { exact: true }).first()).toBeVisible()
  await expect(report).toContainText('5 ч 12 мин')
  await expect(report.getByRole('img', { name: 'Часы дня' })).toBeVisible()
  await expect(report).toContainText('Работа над ботом motivation-bot')
  await expect(report).toContainText('2 ч 56 мин')
  await expect(report).toContainText('Из чего оценка')
  await expect(report).toContainText('3,1 из 4,5')
  await expect(report.getByText('Чего не видно')).toHaveCount(0)
  await expect(report.getByRole('heading', { name: 'Хорошо' })).toBeVisible()
  await expect(report.getByRole('heading', { name: 'Плохо' })).toBeVisible()
  await expect(report.getByRole('heading', { name: 'Завтра' })).toBeVisible()
  await showFromStart(page, '14 декабря')
  await shot(page, 'report')
  await scrollBy(page, 620)
  await shot(page, 'report-lower')
  await report.getByRole('button', { name: 'Показать ещё 2' }).click()
  await expect(report).toContainText('Прочее на телефоне')
  await expect(page.getByTestId('run').filter({ hasText: 'Утренний план' })).toContainText('Сделано')
  await page.getByTestId('run').filter({ hasText: 'Утренний план' }).click()
  await expect(page.getByTestId('run').filter({ hasText: 'Утренний план' }).getByTestId('step')).toHaveCount(2)
})

test('the data thread loads older entries above without a jump', async ({ page }) => {
  await enter(page)
  await openThread(page, 'Данные')
  await expect(page.getByText('Пачка №60:')).toBeInViewport()
  await expect(page.getByTestId('run')).toHaveCount(40)
  await page.getByTestId('timeline').evaluate((box) => (box.scrollTop = 0))
  const anchor = page.getByText('Пачка №21:')
  const before = await anchor.boundingBox()
  await page.getByRole('button', { name: 'Раньше' }).click()
  await expect(page.getByTestId('run')).toHaveCount(60)
  const after = await anchor.boundingBox()
  expect(Math.abs(after!.y - before!.y)).toBeLessThan(45)
  await expect(page.getByRole('button', { name: 'Раньше' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Вниз' }).click()
  await expect(page.getByText('Пачка №60:')).toBeInViewport()
})

test('what is new is marked, and the end is followed only when close', async ({ page }) => {
  await enter(page, { dialog: new Date(Date.now() - 30 * 60_000).toISOString() })
  await expect(page.getByRole('separator').filter({ hasText: 'Новое' })).toHaveCount(1)
  const left = () => page.getByTestId('timeline').evaluate((box) => Math.round(box.scrollHeight - box.scrollTop - box.clientHeight))
  await expect.poll(left).toBeLessThan(2)
  await page.getByTestId('timeline').evaluate((box) => (box.scrollTop -= 100))
  await page.request.get('/test/say?text=Первое')
  await expect(page.getByText('Первое')).toBeVisible()
  await expect.poll(left).toBeLessThan(2)
  await page.getByTestId('timeline').evaluate((box) => (box.scrollTop = 0))
  await expect(page.getByRole('button', { name: 'Вниз' })).toBeVisible()
  await page.request.get('/test/say?text=Второе')
  await page.request.get('/test/say?text=Третье')
  const jump = page.getByRole('button', { name: '2 новых' })
  await expect(jump).toBeVisible()
  await shot(page, 'new-below')
  await jump.click()
  await expect(page.getByText('Третье')).toBeInViewport()
  await expect(jump).toHaveCount(0)
})

test('the draft and the photos survive a trip to another thread', async ({ page }) => {
  await enter(page)
  await message(page).fill('черновик про обед')
  await page.locator('input[type=file]').setInputFiles([png('a.png', 50)])
  await expect(page.getByTestId('photo')).toHaveCount(1)
  await openThread(page, 'Данные')
  await page.getByRole('button', { name: 'Обсудить в диалоге' }).click()
  await expect(message(page)).toHaveValue('черновик про обед')
  await expect(page.getByTestId('photo')).toHaveCount(1)
})

test('discussing a background thread quotes it in an empty draft', async ({ page }) => {
  await enter(page)
  await openThread(page, 'Наблюдение')
  await page.getByRole('button', { name: 'Обсудить в диалоге' }).click()
  await expect(message(page)).toHaveValue('«Наблюдение»: ')
})

test('unread marks follow the changes of a thread', async ({ page }) => {
  const seen = new Date().toISOString()
  await enter(page, { dialog: seen, plan: seen, watch: seen, body: seen, data: seen })
  await openThread(page, 'Наблюдение')
  await openThread(page, 'Чат')
  await page.request.get('/test/background')
  if (isPhone()) await expect(tabOf(page, 'Наблюдение').getByTestId('fresh')).toBeVisible()
  else await expect(page.getByRole('navigation', { name: 'Потоки' }).getByRole('button', { name: 'Наблюдение', exact: true }).getByTestId('fresh')).toBeVisible()
  await openThread(page, 'Наблюдение')
  await expect(page.getByText('Нашёл неточность в сообщении про тренировку и исправил')).toBeVisible()
  if (isPhone()) await expect(tabsOf(page).getByTestId('fresh')).toHaveCount(0)
})

test('a running run is marked in the list of threads', async ({ page }) => {
  await enter(page)
  await page.request.get('/test/running')
  if (isPhone()) await expect(tabOf(page, 'Наблюдение').getByLabel('работает')).toBeVisible()
  else await expect(page.getByRole('navigation', { name: 'Потоки' }).getByRole('button', { name: 'Наблюдение', exact: true }).getByLabel('работает')).toBeVisible()
})

test('a word in a button of a form is never torn and a tight choice moves down', async ({ page }) => {
  await enter(page)
  await addAction(page, 'Частые блюда')
  await expect(page.getByTestId('form')).toHaveCount(1)
  await addAction(page, 'Записать тренировку')
  await expect(page.getByTestId('form')).toHaveCount(2)
  const words = page.getByTestId('form').locator('button[aria-pressed] span')
  await expect(words).toHaveCount(5)
  for (const large of [false, true]) {
    if (large) await page.addStyleTag({ content: '.text-sub { font-size: 18.2px !important; line-height: 26px !important }' })
    for (const width of [360, 393]) {
      await page.setViewportSize({ width, height: 852 })
      for (const word of await words.all()) {
        const at = await word.evaluate((node) => ({
          lines: Math.round(node.getBoundingClientRect().height / parseFloat(getComputedStyle(node).lineHeight)),
          inside: node.parentElement!.getBoundingClientRect().right <= node.closest('[data-testid="form"]')!.getBoundingClientRect().right,
        }))
        expect(at, `${await word.textContent()} at ${width}px, large text ${large}`).toEqual({ lines: 1, inside: true })
      }
    }
  }
})

test('a form is filled with buttons and its table fits', async ({ page }) => {
  await enter(page)
  await addAction(page, 'Записать тренировку')
  const form = page.getByTestId('form')
  await expect(form).toHaveCount(1)
  await form.getByRole('button', { name: 'Грудь' }).click()
  await expect(form.getByRole('button', { name: 'Грудь' })).toHaveAttribute('aria-pressed', 'true')
  await form.getByRole('button', { name: 'Бёдра' }).click()
  await expect(form.getByRole('button', { name: 'Бёдра' })).toHaveAttribute('aria-pressed', 'true')
  if (isPhone()) expect((await form.getByRole('button', { name: 'Грудь' }).boundingBox())!.height).toBeGreaterThanOrEqual(48)
  await shot(page, 'form')
  await form.getByRole('button', { name: 'Записать' }).click()
  await expect(form.getByText('Записано')).toBeVisible()
  await expect(form.getByRole('button')).toHaveCount(0)
})

test('the table of a meal fits the phone without scrolling', async ({ page }) => {
  await enter(page)
  if (isPhone()) await page.setViewportSize({ width: 360, height: 740 })
  await addAction(page, 'Частые блюда')
  const form = page.getByTestId('form')
  await expect(form).toContainText('Гречка варёная с маслом')
  await expect(form.getByRole('table')).toContainText('48,8')
  const fits = await form.evaluate((card) => [...card.querySelectorAll('*')].every((el) => el.scrollWidth <= el.clientWidth + 1 || getComputedStyle(el).display === 'inline'))
  expect(fits).toBe(true)
  await assertFits(page, 'форма блюд')
  await shot(page, 'meal-form')
})

test('a question of the bot is answered with the same buttons as in Telegram', async ({ page }) => {
  await enter(page)
  await page.request.get('/test/ask')
  const asked = page.getByTestId('bot').filter({ hasText: 'Начал собираться?' })
  await expect(asked.getByRole('button', { name: 'Да, начал' })).toBeVisible()
  await expect(asked.getByRole('button', { name: 'Ещё нет' })).toBeVisible()
  if (isPhone()) expect((await asked.getByRole('button', { name: 'Да, начал' }).boundingBox())!.height).toBeGreaterThanOrEqual(48)
  await shot(page, 'question')
  await asked.getByRole('button', { name: 'Да, начал' }).click()
  await expect.poll(async () => (await state(page)).pressed).toEqual(['q:q-1:yes'])
  await expect(page.getByTestId('mine').filter({ hasText: 'Да, начал' })).toBeVisible()
  await expect(page.getByText('«Сборы в зал» начат в 06:43.')).toBeVisible()
  await expect(asked.getByRole('button', { name: /начал|нет/ })).toHaveCount(0)
  await assertFits(page, 'question')
})

test('only the send button is filled', async ({ page }) => {
  await enter(page)
  await expect.poll(() => filledButtons(page)).toBe(0)
  await message(page).fill('привет')
  await expect.poll(() => filledButtons(page)).toBe(1)
  await message(page).fill('')
  await addAction(page, 'Записать тренировку')
  await expect(page.getByTestId('form')).toBeVisible()
  await expect.poll(() => filledButtons(page)).toBe(1)
})

test('the end of the dialog stays in sight when the keyboard takes the screen', async ({ page }) => {
  await enter(page)
  const left = () => page.getByTestId('timeline').evaluate((box) => Math.round(box.scrollHeight - box.scrollTop - box.clientHeight))
  await expect.poll(left).toBeLessThan(2)
  const size = page.viewportSize()!
  const keyboard = Math.round(size.height * 0.42)
  await message(page).focus()
  await page.setViewportSize({ width: size.width, height: size.height - keyboard })
  await expect.poll(left).toBeLessThan(2)
  const height = (await page.getByTestId('timeline').boundingBox())!.height
  expect(height).toBeGreaterThan(size.height - keyboard - 260)
  const field = (await message(page).boundingBox())!
  expect(field.y + field.height).toBeLessThanOrEqual(size.height - keyboard)
  await shot(page, 'keyboard')
})

test('the line comes back by itself after a break', async ({ page }) => {
  await enter(page)
  await expect(page.getByText('Нет связи, подключаюсь заново')).toHaveCount(0)
  await page.request.get('/test/cut?hold=3500')
  await expect(page.getByText('Нет связи, подключаюсь заново')).toBeVisible()
  await shot(page, 'offline')
  await expect(page.getByText('Нет связи, подключаюсь заново')).toHaveCount(0, { timeout: 15_000 })
  await message(page).fill('после обрыва')
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(page.getByTestId('timeline').getByText('Принял: после обрыва')).toBeVisible()
})

test('an old server without the new fields still reads in Russian', async ({ page }) => {
  await page.request.get('/test/reset')
  await page.request.get('/test/legacy?on=1')
  await page.addInitScript(() => window.localStorage.setItem('chat_token', 'test-key'))
  await page.goto('/')
  await expect(page.getByTestId('mine').first()).toBeVisible()
  await openMenu(page, 'Подробно')
  const day = page.getByTestId('run').first()
  await expect(day.getByTestId('step').filter({ hasText: 'Смотрю сессии помидоров за 15 декабря' })).toContainText('найдено: 3')
  await expect(day).toContainText('Открыт навык «Помидоры»')
  await expect(day).toContainText('Решаю, что сделать')
  await expect(day).toContainText('Сервис спорта не ответил за 30 секунд')
  const text = (await page.locator('body').innerText()).replace(/\s+/g, ' ')
  expect(text).not.toMatch(/pomodoro_sessions|tasks_list_day|sport_overview|thinkingmachines|The user asks|"date"|\{"/)
  await day.getByTestId('step').filter({ hasText: 'Смотрю сессии помидоров' }).click()
  const details = page.getByTestId('step-details')
  await expect(details).toContainText('Дата')
  await expect(details).toContainText('15 декабря')
  await expect(details).not.toContainText('"date"')
  await shot(page, 'legacy-step')
  await closeDetails(page)
  await openThread(page, 'Наблюдение')
  await expect(page.getByTestId('run').filter({ hasText: 'Работа стоит' })).toContainText('Не писал: идёт помидор')
})

test('nothing is wider than the screen at every width', async ({ page }) => {
  test.setTimeout(150_000)
  await enter(page)
  const widths = isPhone() ? [360, 393, 412] : [1280, 1024, 900]
  const height = isPhone() ? 800 : 800
  for (const width of widths) {
    await page.setViewportSize({ width, height })
    const label = `${width}`
    await expect(page.getByTestId('turn-line').first()).toBeVisible()
    await assertFits(page, `диалог ${label}`)
    await shot(page, `w${label}-dialog`)

    await turnLines(page).nth(0).click()
    await assertFits(page, `ход работы ${label}`)
    await shot(page, `w${label}-turn-open`)
    await steps(page).filter({ hasText: 'Пишу ответ' }).click()
    await expect(page.getByTestId('step-details')).toBeVisible()
    await assertFits(page, `шаг ${label}`)
    await shot(page, `w${label}-step`)
    await closeDetails(page)
    await turnLines(page).nth(0).click()

    if (isPhone()) {
      await assertFits(page, `вкладки ${label}`)
      await tabOf(page, 'Данные').click()
      await shot(page, `w${label}-tabs`)
      await tabOf(page, 'Чат').click()
    }

    await openThread(page, 'Наблюдение')
    await assertFits(page, `наблюдение ${label}`)
    await shot(page, `w${label}-journal`)
    await openThread(page, 'План дня')
    await expect(page.getByTestId('day-report')).toBeVisible()
    await assertFits(page, `отчёт ${label}`)
    await showFromStart(page, '15 декабря')
    await shot(page, `w${label}-report`)
    await openThread(page, 'Данные')
    await assertFits(page, `данные ${label}`)
    await openThread(page, 'Чат')

    await openCamera(page)
    await shoot(page, 2)
    await assertFits(page, `камера ${label}`)
    await shot(page, `w${label}-camera`)
    await cameraOf(page).getByRole('button', { name: 'Готово (2)' }).click()
    await expect(cameraOf(page)).toHaveCount(0)
    const remove = page.getByRole('button', { name: 'Убрать фото' })
    await remove.first().click()
    await expect(page.getByTestId('photo')).toHaveCount(1)
    await remove.first().click()
    await expect(page.getByTestId('photo')).toHaveCount(0)
  }
})

test('the chat app offers to let the bot read the phone, and stays quiet once allowed', async ({ page }) => {
  await page.addInitScript(() => {
    const phone = { health: 'ask', usage: 'ask', error: '' }
    Object.assign(window, {
      ChatHost: {
        token: () => 'test-key',
        phoneState: () => JSON.stringify(phone),
        phoneAllow: () => {
          if (phone.health === 'ask') phone.health = 'ok'
          else phone.usage = 'ok'
          window.dispatchEvent(new Event('phone-state'))
        },
      },
    })
  })
  await enter(page)
  const bar = page.getByTestId('phone-bar')
  await expect(bar).toContainText('Разреши боту видеть сон, тренировки и экран')
  if (isPhone()) expect((await bar.boundingBox())!.height).toBeLessThanOrEqual(50)
  await assertTappable(bar.getByRole('button', { name: 'Разрешить' }))
  await shot(page, 'phone-access')
  await bar.getByRole('button', { name: 'Разрешить' }).click()
  await expect(bar).toContainText('Разреши боту видеть время в приложениях')
  await bar.getByRole('button', { name: 'Разрешить' }).click()
  await expect(bar).toHaveCount(0)
})

test('the phone bar asks for notifications first, then for working in the background', async ({ page }) => {
  await page.addInitScript(() => {
    const phone = { notify: 'ask', battery: 'ask', health: 'ok', usage: 'ok', error: '' }
    Object.assign(window, {
      ChatHost: {
        token: () => 'test-key',
        phoneState: () => JSON.stringify(phone),
        phoneAllow: () => {
          if (phone.notify === 'ask') phone.notify = 'ok'
          else phone.battery = 'ok'
          window.dispatchEvent(new Event('phone-state'))
        },
      },
    })
  })
  await enter(page)
  const bar = page.getByTestId('phone-bar')
  await expect(bar).toContainText('Разреши боту присылать уведомления о сообщениях')
  await shot(page, 'phone-notify')
  await bar.getByRole('button', { name: 'Разрешить' }).click()
  await expect(bar).toContainText('Разреши работу в фоне, чтобы сообщения приходили вовремя')
  await shot(page, 'phone-battery')
  await bar.getByRole('button', { name: 'Разрешить' }).click()
  await expect(bar).toHaveCount(0)
})

test('without the phone bridge there is no phone bar', async ({ page }) => {
  await enter(page)
  await expect(page.getByTestId('phone-bar')).toHaveCount(0)
})

const unsentOf = (page: Page) => page.getByTestId('unsent')
const sendingOf = (page: Page) => page.getByTestId('sending')
const replyBar = (page: Page) => page.getByTestId('reply-bar')
const actionsOf = (page: Page) => page.getByRole('menu', { name: 'Действия с сообщением' })
const mineOf = (page: Page, text: string) => page.getByTestId('mine').filter({ hasText: text })
const botOf = (page: Page, text: string) => page.getByTestId('bot').filter({ hasText: text })
const lostLine = (page: Page) => page.getByText('Нет связи, подключаюсь заново')
const scrollTopOf = (page: Page) => page.getByTestId('timeline').evaluate((box) => box.scrollTop)

interface Point {
  x: number
  y: number
}

async function middle(target: Locator): Promise<Point> {
  await target.scrollIntoViewIfNeeded()
  const box = (await target.boundingBox())!
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 }
}

async function finger(page: Page, from: Point, to: Point, hold = 0) {
  const cdp = await page.context().newCDPSession(page)
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [from] })
  const steps = from.x === to.x && from.y === to.y ? 0 : 10
  for (let i = 1; i <= steps; i += 1) {
    const at = { x: from.x + ((to.x - from.x) * i) / steps, y: from.y + ((to.y - from.y) * i) / steps }
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [at] })
    await page.waitForTimeout(16)
  }
  await page.waitForTimeout(hold)
  return { lift: () => cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] }) }
}

async function swipe(page: Page, from: Point, dx: number, dy = 0) {
  await (await finger(page, from, { x: from.x + dx, y: from.y + dy })).lift()
}

async function openActions(page: Page, target: Locator) {
  if (isPhone()) {
    const at = await middle(target)
    await (await finger(page, at, at, 700)).lift()
  } else await target.click({ button: 'right' })
  await expect(actionsOf(page)).toBeVisible()
}

async function answerTo(page: Page, target: Locator) {
  await openActions(page, target)
  await actionsOf(page).getByRole('menuitem', { name: 'Ответить' }).click()
  await expect(replyBar(page)).toBeVisible()
}

const press = (target: Locator) => (isPhone() ? target.tap() : target.click())
const sendButton = (page: Page) => page.getByRole('button', { name: 'Отправить' })

async function sendText(page: Page, text: string) {
  await message(page).fill(text)
  await sendButton(page).click()
}

async function say(page: Page, text: string, shown = text) {
  await page.request.get(`/test/say?text=${encodeURIComponent(text)}`)
  await expect(botOf(page, shown)).toBeVisible()
  return botOf(page, shown).getByText(shown)
}

test('a swipe to the left answers a message and the bubble follows the finger', async ({ page }) => {
  test.skip(!isPhone(), 'сдвиг пальцем только на телефоне')
  await enter(page)
  const text = await say(page, 'Ответь вот на это')
  const target = botOf(page, 'Ответь вот на это')
  const left = async () => (await target.boundingBox())!.x
  const before = await left()
  await swipe(page, await middle(text), -30)
  await expect(replyBar(page)).toHaveCount(0)
  await expect.poll(left).toBe(before)

  const at = await middle(text)
  const held = await finger(page, at, { x: at.x - 90, y: at.y })
  await expect(page.getByTestId('reply-arrow')).toBeVisible()
  expect(await left()).toBeLessThan(before - 40)
  await shot(page, 'swipe')
  await held.lift()
  await expect(replyBar(page)).toContainText('Бот')
  await expect(replyBar(page)).toContainText('Ответь вот на это')
  await expect(message(page)).toBeFocused()
  await expect(page.getByTestId('reply-arrow')).toHaveCount(0)
  await expect.poll(left).toBe(before)
  expect(await back(page)).toBe(false)
  await expect(replyBar(page)).toHaveCount(0)
})

test('a vertical drag over messages scrolls the feed and answers nothing', async ({ page }) => {
  test.skip(!isPhone(), 'жесты пальцем только на телефоне')
  await enter(page)
  const text = await say(page, 'Листай мимо меня')
  await expect.poll(() => scrollTopOf(page)).toBeGreaterThan(200)
  const before = await scrollTopOf(page)
  await swipe(page, await middle(text), -20, 220)
  await expect.poll(() => scrollTopOf(page)).toBeLessThan(before - 80)
  await expect(replyBar(page)).toHaveCount(0)
  await expect(actionsOf(page)).toHaveCount(0)
})

test('a long press offers to answer and to copy, buttons inside a bubble keep working', async ({ page }) => {
  test.skip(!isPhone(), 'долгое нажатие только на телефоне')
  await page.context().grantPermissions(['camera', 'clipboard-read', 'clipboard-write'])
  await enter(page)
  const text = await say(page, 'Скопируй **эту** строку', 'Скопируй эту строку')
  await openActions(page, text)
  for (const name of ['Ответить', 'Скопировать']) expect((await actionsOf(page).getByRole('menuitem', { name }).boundingBox())!.height).toBeGreaterThanOrEqual(48)
  await assertFits(page, 'меню сообщения')
  await actionsOf(page).getByRole('menuitem', { name: 'Скопировать' }).click()
  await expect(actionsOf(page)).toHaveCount(0)
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe('Скопируй эту строку')

  await openActions(page, text)
  expect(await back(page)).toBe(false)
  await expect(actionsOf(page)).toHaveCount(0)

  await page.request.get('/test/ask')
  const yes = botOf(page, 'Начал собираться?').getByRole('button', { name: 'Да, начал' })
  await swipe(page, await middle(yes), -100)
  await expect(replyBar(page)).toContainText('Начал собираться?')
  expect((await state(page)).pressed).toEqual([])
  await expect(async () => {
    await yes.tap({ timeout: 1000 })
    await expect.poll(async () => (await state(page)).pressed, { timeout: 3000 }).toEqual(['q:q-1:yes'])
  }).toPass({ timeout: 15000 })
})

test('the menu of a message marks it, stands clear of the press and leaves the field focused', async ({ page }) => {
  await enter(page)
  const text = await say(page, 'Отметь меня')
  await message(page).focus()
  await openActions(page, text)
  const marked = page.locator('[data-lit]')
  await expect(marked).toHaveCount(1)
  await expect(marked).toContainText('Отметь меня')
  const at = await middle(text)
  const menu = (await actionsOf(page).boundingBox())!
  expect(menu.y > at.y || menu.y + menu.height < at.y).toBe(true)
  await page.waitForTimeout(400)
  await expect(message(page)).toBeFocused()
  await expect(page.getByRole('group', { name: 'Быстрые действия' })).toHaveCount(0)
  await press(actionsOf(page).getByRole('menuitem', { name: 'Скопировать' }))
  await expect(actionsOf(page)).toHaveCount(0)
  await expect(marked).toHaveCount(0)
  await expect(message(page)).toBeFocused()
})

test('the time stays inside the own bubble however long the text is', async ({ page }) => {
  await enter(page)
  await sendText(page, 'Обед: гречка с курицей и салат без соуса')
  await expect(page.getByTestId('timeline').getByText('Принял: Обед: гречка с курицей и салат без соуса')).toBeVisible()
  const stamps = page.getByTestId('mine').getByTestId('stamp')
  await expect(stamps.first()).toBeAttached()
  const spilled = await stamps.evaluateAll((all) => all.filter((stamp) => stamp.getBoundingClientRect().bottom > stamp.parentElement!.getBoundingClientRect().bottom + 0.5).length)
  expect(spilled).toBe(0)
})

test('a tap on the feed lands even while the empty field loses focus', async ({ page }) => {
  await enter(page)
  await page.request.get('/test/ask')
  const yes = botOf(page, 'Начал собираться?').getByRole('button', { name: 'Да, начал' })
  await message(page).focus()
  const box = (await yes.boundingBox())!
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
  await page.mouse.down()
  await page.waitForTimeout(150)
  await page.mouse.up()
  await expect.poll(async () => (await state(page)).pressed).toEqual(['q:q-1:yes'])
  await expect(page.getByRole('group', { name: 'Быстрые действия' })).toBeVisible()
})

test('an answer carries the message it replies to and its quote leads back', async ({ page }) => {
  await enter(page)
  const asked = mineOf(page, 'Привет, что у меня на сегодня?').first()
  await answerTo(page, asked.getByText('Привет, что у меня на сегодня?'))
  await expect(replyBar(page)).toContainText('Ты')
  await expect(replyBar(page)).toContainText('Привет, что у меня на сегодня?')
  await expect(message(page)).toBeFocused()
  await sendText(page, 'что из этого главное')
  await expect(replyBar(page)).toHaveCount(0)
  await expect.poll(async () => (await state(page)).sent[0]?.reply_to).toMatch(/^[0-9a-f-]{36}$/)
  const quote = mineOf(page, 'что из этого главное').getByTestId('quote')
  await expect(quote).toContainText('Ты')
  await expect(quote).toContainText('Привет, что у меня на сегодня?')
  if (isPhone()) expect((await quote.boundingBox())!.height).toBeGreaterThanOrEqual(48)
  await expect(page.getByTestId('timeline').getByText('Принял: что из этого главное')).toBeVisible()
  await expect(mineOf(page, 'что из этого главное')).toHaveCount(1)
  await expect(sendingOf(page)).toHaveCount(0)
  await assertFits(page, 'цитата')
  await press(quote)
  await expect(page.locator('[data-lit]')).toContainText('Привет, что у меня на сегодня?')
  await expect(asked).toBeInViewport()
  await expect(page.locator('[data-lit]')).toHaveCount(0)
})

test('quotes of the bot, of cards and of photos read well and a lost original says so', async ({ page }) => {
  await enter(page)
  await page.request.get('/test/quote')
  await page.request.get('/test/quote?missing=1')
  const known = botOf(page, 'Отвечаю на твой вопрос').getByTestId('quote')
  await expect(known).toContainText('Ты')
  await expect(known).toContainText('Привет, что у меня на сегодня?')
  const lost = botOf(page, 'Отвечаю на старое').getByTestId('quote')
  await expect(lost).toHaveText('Сообщение выше')
  expect(await lost.evaluate((el) => el.tagName)).toBe('DIV')

  await addAction(page, 'Частые блюда')
  await answerTo(page, page.getByTestId('form').getByRole('heading'))
  await expect(replyBar(page)).toContainText('Обед: что из этого ты съел?')
  await replyBar(page).getByRole('button', { name: 'Не отвечать' }).click()
  await expect(replyBar(page)).toHaveCount(0)

  await answerTo(page, mineOf(page, 'Обед: гречка с курицей и салат').getByText('Обед: гречка с курицей и салат'))
  await sendText(page, 'это было вчера')
  await expect(mineOf(page, 'это было вчера').getByTestId('quote')).toContainText('Обед: гречка с курицей и салат')
})

test('a removed message cannot be answered', async ({ page }) => {
  await enter(page)
  await removedOf(page).click()
  const gone = botOf(page, 'Ты отвлёкся на 20 минут.').getByText('Ты отвлёкся на 20 минут.')
  if (isPhone()) {
    const at = await middle(gone)
    await (await finger(page, at, at, 700)).lift()
    await swipe(page, at, -100)
  } else {
    await gone.click({ button: 'right' })
    await expect(page.locator('[data-message]').filter({ has: gone }).getByRole('button', { name: 'Ответить' })).toHaveCount(0)
  }
  await expect(actionsOf(page)).toHaveCount(0)
  await expect(replyBar(page)).toHaveCount(0)
})

test('on a laptop the reply button waits beside the bubble and works from the keyboard', async ({ page }) => {
  test.skip(isPhone(), 'кнопка при наведении только на ноутбуке')
  await enter(page)
  const bubble = botOf(page, 'Тренировка записана').getByText('Тренировка записана: 36 минут.')
  const reply = page.locator('[data-message]').filter({ hasText: 'Тренировка записана' }).getByRole('button', { name: 'Ответить' })
  await expect(reply).toHaveCSS('opacity', '0')
  await bubble.hover()
  await expect(reply).toHaveCSS('opacity', '1')
  const at = (await reply.boundingBox())!
  const text = (await bubble.boundingBox())!
  expect(at.x).toBeGreaterThan(text.x + text.width)
  expect(at.x - (text.x + text.width)).toBeLessThan(200)
  await shot(page, 'hover-reply')
  await reply.click()
  await expect(replyBar(page)).toContainText('Тренировка записана: 36 минут.')
  await expect(message(page)).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(replyBar(page)).toHaveCount(0)
  await reply.focus()
  await expect(reply).toHaveCSS('opacity', '1')
  await page.keyboard.press('Enter')
  await expect(replyBar(page)).toBeVisible()
})

test('the typed text and the chosen reply survive a reload and go after sending', async ({ page }) => {
  await enter(page)
  await answerTo(page, mineOf(page, 'Привет, что у меня').getByText('Привет, что у меня на сегодня?'))
  await message(page).fill('недописанное')
  await page.locator('input[type=file]').setInputFiles([png('a.png', 50)])
  await expect(page.getByTestId('photo')).toHaveCount(1)
  await page.reload()
  await expect(message(page)).toHaveValue('недописанное')
  await expect(replyBar(page)).toContainText('Привет, что у меня на сегодня?')
  await expect(page.getByTestId('photo')).toHaveCount(0)
  await sendButton(page).click()
  await expect(page.getByTestId('timeline').getByText('Принял: недописанное')).toBeVisible()
  await page.reload()
  await expect(mineOf(page, 'недописанное')).toHaveCount(1)
  await expect(message(page)).toHaveValue('')
  await expect(replyBar(page)).toHaveCount(0)
})

test('the typed text is still there after the phone closed the chat', async ({ page, context }) => {
  await enter(page)
  await message(page).fill('не отправлено, телефон закрыл чат')
  await page.close()
  const again = await context.newPage()
  await again.addInitScript(() => window.localStorage.setItem('chat_token', 'test-key'))
  await again.goto('/')
  await expect(message(again)).toHaveValue('не отправлено, телефон закрыл чат')
  await sendButton(again).click()
  await expect(message(again)).toHaveValue('')
  await expect.poll(() => again.evaluate(() => window.localStorage.getItem('chat_draft'))).toBeNull()
})

test('a tapped notification brings the chat to the latest message of the dialog', async ({ page }) => {
  await enter(page)
  for (let i = 1; i <= 30; i += 1) await page.request.get(`/test/say?text=Строка ${i}`)
  await expect(botOf(page, 'Строка 30')).toBeVisible()
  await expect(async () => {
    await page.getByTestId('timeline').evaluate((box) => (box.scrollTop = 0))
    await expect(botOf(page, 'Строка 30')).not.toBeInViewport({ timeout: 1000 })
  }).toPass()
  await page.evaluate(() => window.dispatchEvent(new Event('app-latest')))
  await expect(botOf(page, 'Строка 30')).toBeInViewport()
  await openThread(page, 'Наблюдение')
  await page.evaluate(() => window.dispatchEvent(new Event('app-latest')))
  await expect(botOf(page, 'Строка 30')).toBeInViewport()
})

test('a sent copy leaves as soon as the reloaded feed holds the message', async ({ page }) => {
  await enter(page)
  await page.request.get('/test/mute?on=1')
  await sendText(page, 'событие потерялось')
  await expect(sendingOf(page)).toContainText('событие потерялось')
  await page.request.get('/test/mute?on=0')
  await page.request.get('/test/cut?hold=200')
  await expect(sendingOf(page)).toHaveCount(0, { timeout: 15_000 })
  await expect(mineOf(page, 'событие потерялось')).toHaveCount(1)
})

test('equal messages in a row are not taken for one another', async ({ page }) => {
  await enter(page)
  await page.request.get('/test/hold?on=1')
  await sendText(page, 'Привет, что у меня на сегодня?')
  await expect(sendingOf(page)).toHaveCount(1)
  await page.request.get('/test/release')
  await expect(sendingOf(page)).toHaveCount(0)

  await sendText(page, 'ещё раз')
  await sendText(page, 'ещё раз')
  await expect(sendingOf(page)).toHaveCount(2)
  await page.request.get('/test/release')
  await expect(sendingOf(page)).toHaveCount(1)
  await expect(mineOf(page, 'ещё раз')).toHaveCount(2)
  await page.request.get('/test/release')
  await expect(sendingOf(page)).toHaveCount(0)
  await expect(mineOf(page, 'ещё раз')).toHaveCount(2)
})

test('without a connection the last page of the dialog stays and nothing typed is lost', async ({ page }) => {
  await enter(page)
  for (let i = 1; i <= 45; i += 1) await page.request.get(`/test/say?text=Запись ${i}`)
  await expect(botOf(page, 'Запись 45')).toBeVisible()
  const kept = () => page.evaluate(() => (JSON.parse(window.localStorage.getItem('chat_dialog') ?? '[]') as unknown[]).length)
  await expect.poll(kept).toBe(40)

  await page.route('**/api/**', (route) => route.abort('internetdisconnected'))
  await page.reload()
  await expect(lostLine(page)).toBeVisible()
  await expect(botOf(page, 'Запись 45')).toBeVisible()
  await expect(page.getByRole('alert')).toHaveCount(0)
  await sendText(page, 'напиши без связи')
  await expect(unsentOf(page)).toContainText('напиши без связи')
  await expect(unsentOf(page)).toContainText('Не отправлено')
  await expect(message(page)).toHaveValue('')
  const again = unsentOf(page).getByRole('button', { name: 'Повторить' })
  if (isPhone()) expect((await again.boundingBox())!.height).toBeGreaterThanOrEqual(48)
  await expect(again).toBeInViewport()
  await assertFits(page, 'не отправлено')

  await page.reload()
  await expect(unsentOf(page)).toContainText('напиши без связи')
  await page.unroute('**/api/**')
  await expect(lostLine(page)).toHaveCount(0, { timeout: 15_000 })
  await unsentOf(page).getByRole('button', { name: 'Повторить' }).click()
  await expect(unsentOf(page)).toHaveCount(0)
  await expect(page.getByTestId('timeline').getByText('Принял: напиши без связи')).toBeVisible()
  await expect(mineOf(page, 'напиши без связи')).toHaveCount(1)
  expect((await state(page)).sent).toHaveLength(1)
})

test('an unsent message can be removed', async ({ page }) => {
  await enter(page)
  await sendText(page, 'сломайся')
  await openActions(page, unsentOf(page).getByText('сломайся'))
  await expect(actionsOf(page).getByRole('menuitem')).toHaveText(['Повторить', 'Скопировать', 'Удалить'])
  await actionsOf(page).getByRole('menuitem', { name: 'Удалить' }).click()
  await expect(unsentOf(page)).toHaveCount(0)
  await page.reload()
  await expect(page.getByTestId('mine').first()).toBeVisible()
  await expect(unsentOf(page)).toHaveCount(0)
})

test('screens of the quote, the reply line, the menu and the unsent message', async ({ page }) => {
  if (isPhone() && test.info().project.name === 'mobile') await page.setViewportSize({ width: 390, height: 844 })
  await enter(page)
  await page.request.get('/test/quote')
  await answerTo(page, botOf(page, 'Отвечаю на твой вопрос').getByText('Отвечаю на твой вопрос'))
  await sendText(page, 'перенеси тренировку на 19:00')
  await expect(page.getByTestId('timeline').getByText('Принял: перенеси тренировку на 19:00')).toBeVisible()
  await shot(page, 'screen-quote')
  const target = botOf(page, 'Принял: перенеси').getByText('Принял: перенеси тренировку на 19:00')
  await answerTo(page, target)
  await message(page).fill('и напомни за час')
  await shot(page, 'screen-reply-line')
  await message(page).fill('')
  await replyBar(page).getByRole('button', { name: 'Не отвечать' }).click()
  await openActions(page, target)
  await shot(page, 'screen-menu')
  await page.keyboard.press('Escape')
  await answerTo(page, target)
  await sendText(page, 'сломайся')
  await expect(unsentOf(page)).toContainText('Не отправлено')
  await shot(page, 'screen-unsent')
})

test.describe('a start with no connection', () => {
  test.use({ serviceWorkers: 'allow' })

  test('the page opens by itself and shows the kept dialog', async ({ page }) => {
    if (isPhone() && test.info().project.name === 'mobile') await page.setViewportSize({ width: 390, height: 844 })
    await enter(page)
    const stored = () => page.evaluate(async () => (await (await caches.open('chat-shell')).keys()).map((r) => new URL(r.url).pathname))
    await expect.poll(async () => (await stored()).filter((path) => path === '/' || /\.(js|css)$/.test(path)).length).toBeGreaterThanOrEqual(3)
    await page.request.get('/test/down?on=1')
    await page.reload()
    await expect(mineOf(page, 'Привет, что у меня на сегодня?')).toBeVisible()
    await expect(lostLine(page)).toBeVisible()
    await shot(page, 'screen-offline')
    await page.request.get('/test/down?on=0')
    await expect(lostLine(page)).toHaveCount(0, { timeout: 15_000 })
  })
})

const fetchedBy = async (page: Page) => ((await (await page.request.get('/test/state')).json()) as { fetched: { name: string; from: number }[] }).fetched
const versionOf = (page: Page) => page.evaluate(() => document.documentElement.dataset.release ?? 'first')
const keptPage = (page: Page) =>
  page.evaluate(async () => {
    const held = await (await caches.open('chat-shell')).match(new URL('./', document.baseURI).href)
    if (!held) return 'none'
    return (await held.text()).includes('-next.js') ? 'next' : 'first'
  })
const greeting = (page: Page) => mineOf(page, 'Привет, что у меня на сегодня?')

test('the feed and the field need neither the journal, the camera nor the details', async ({ page }) => {
  await enter(page)
  const names = (await fetchedBy(page)).map((file) => file.name)
  expect(names.filter((name) => /(Journal|Inspector|CameraPage|Viewer|UsagePanel)-/.test(name))).toEqual([])
  expect(names.some((name) => name.startsWith('assets/react-'))).toBe(true)
})

test.describe('a new version over a poor connection', () => {
  test.use({ serviceWorkers: 'allow' })

  test('the kept version stays until every file of the new one has arrived', async ({ page }) => {
    await enter(page)
    await expect.poll(() => keptPage(page)).toBe('first')
    const before = (await fetchedBy(page)).length
    await page.request.get('/test/deploy')
    await page.request.get('/test/break?at=20480')
    await page.reload()
    await expect(greeting(page)).toBeVisible()
    expect(await versionOf(page)).toBe('first')
    await expect.poll(async () => (await fetchedBy(page)).filter((file) => file.from === 20480).length, { timeout: 20_000 }).toBeGreaterThan(1)
    expect(await keptPage(page)).toBe('first')

    await page.request.get('/test/break')
    await page.reload()
    await expect.poll(() => keptPage(page), { timeout: 20_000 }).toBe('next')
    await page.reload()
    await expect(greeting(page)).toBeVisible()
    expect(await versionOf(page)).toBe('next')
    const since = (await fetchedBy(page)).slice(before)
    expect(since.filter((file) => !file.name.endsWith('-next.js'))).toEqual([])
    expect(since.filter((file) => file.from === 0)).toHaveLength(1)
  })

  test('a file that breaks off again and again is taken piece by piece', async ({ page }) => {
    await enter(page)
    await expect.poll(() => keptPage(page)).toBe('first')
    await page.request.get('/test/deploy')
    await page.request.get('/test/break?every=20480')
    await page.reload()
    await expect.poll(() => keptPage(page), { timeout: 40_000 }).toBe('next')
    const starts = (await fetchedBy(page)).filter((file) => file.name.endsWith('-next.js')).map((file) => file.from)
    expect(starts.length).toBeGreaterThan(2)
    expect([...new Set(starts)].sort((a, b) => a - b)).toEqual(starts)
    await page.reload()
    await expect(greeting(page)).toBeVisible()
    expect(await versionOf(page)).toBe('next')
  })

  test('a page kept ahead of its files opens the version before it', async ({ page }) => {
    await enter(page)
    await expect.poll(() => keptPage(page)).toBe('first')
    await page.request.get('/test/deploy')
    await page.request.get('/test/break?at=20480')
    await page.evaluate(async () => {
      const home = new URL('./', document.baseURI).href
      await (await caches.open('chat-shell')).put(home, await fetch(home, { cache: 'no-store' }))
    })
    await page.reload()
    await expect(greeting(page)).toBeVisible()
    expect(await versionOf(page)).toBe('first')

    await page.request.get('/test/break')
    const arrived = () => page.evaluate(async () => (await (await caches.open('chat-shell')).keys()).some((kept) => kept.url.endsWith('-next.js')))
    await expect.poll(arrived, { timeout: 30_000 }).toBe(true)
    await page.reload()
    await expect(greeting(page)).toBeVisible()
    expect(await versionOf(page)).toBe('next')
  })

  test('a first visit over a broken connection says it is loading and gets through by itself', async ({ page }) => {
    await page.request.get('/test/reset')
    await page.request.get('/test/break?at=20480')
    await page.addInitScript(() => window.localStorage.setItem('chat_token', 'test-key'))
    await page.goto('/')
    const loading = page.locator('#boot')
    await expect(loading).toBeVisible()
    await expect(loading).toContainText('Связь плохая, пробую ещё раз…', { timeout: 30_000 })
    await shot(page, 'screen-loading')
    await page.request.get('/test/break')
    await expect(greeting(page)).toBeVisible({ timeout: 45_000 })
    await expect(loading).toBeHidden()
  })
})
