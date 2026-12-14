import { expect, test, type Page } from '@playwright/test'
import { join } from 'node:path'

async function shot(page: Page, name: string) {
  if (!process.env.UITEST_SHOTS) return
  await page.screenshot({ path: join(process.env.UITEST_SHOTS, `${test.info().project.name}-${name}.png`) })
}

async function enter(page: Page) {
  await page.request.get('/test/reset')
  await page.addInitScript(() => window.localStorage.setItem('chat_token', 'test-key'))
  await page.goto('/')
  await expect(page.getByTestId('mine').first()).toBeVisible()
}

const openThread = (page: Page, title: string) => page.getByRole('button', { name: new RegExp(`^${title}`) }).locator('visible=true').click()

test('the key is asked once and a wrong one is refused', async ({ page }) => {
  await page.request.get('/test/reset')
  await page.goto('/')
  await page.getByLabel('Ключ доступа').fill('wrong')
  await page.getByRole('button', { name: 'Войти' }).click()
  await expect(page.getByText('Ключ не подошёл')).toBeVisible()
  await page.getByLabel('Ключ доступа').fill('test-key')
  await page.getByRole('button', { name: 'Войти' }).click()
  await expect(page.getByText('Сколько я сегодня работал?').first()).toBeVisible()
  await page.reload()
  await expect(page.getByTestId('timeline')).toBeVisible()
})

test('every step of an answer is in sight and unfolds', async ({ page }) => {
  await enter(page)
  const run = page.getByTestId('run').first()
  await expect(run).toContainText('12 тыс. → 560')
  await expect(run).toContainText('$0,0006')
  await expect(run.getByTestId('step')).toHaveCount(4)
  await expect(run).toContainText('pomodoro_history(from: «2026-01-01», to: «2026-01-01»)')
  await expect(run).toContainText('сервис не ответил')
  await run.getByTestId('step').nth(2).getByRole('button').click()
  await expect(run.getByText('Размышления')).toBeVisible()
  await expect(run.getByText('Надо посчитать помидоры')).toBeVisible()
  await shot(page, 'dialog')
  await page.getByRole('button', { name: 'Подробно' }).click()
  await expect(run.getByTestId('step')).toHaveCount(0)
  await run.getByRole('button').first().click()
  await expect(run.getByTestId('step')).toHaveCount(4)
})

test('corrections and removals of the bot stay visible', async ({ page }) => {
  await enter(page)
  await expect(page.getByText('бот удалил')).toBeVisible()
  await page.getByText('исправлено').click()
  await expect(page.getByText('Было: Тренировки не было.')).toBeVisible()
})

test('a message shows the work live and then the answer', async ({ page }) => {
  await enter(page)
  await page.getByLabel('Сообщение', { exact: true }).fill('что дальше')
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(page.getByLabel('идёт')).toBeVisible()
  await expect(page.getByText('tasks_list(date: «today»)')).toBeVisible()
  await expect(page.getByText('Принял: что дальше')).toBeVisible()
  await expect(page.getByTestId('mine').filter({ hasText: 'что дальше' })).toHaveCount(1)
  await expect(page.getByLabel('идёт')).toHaveCount(0)
  await expect(page.getByLabel('Сообщение', { exact: true })).toHaveValue('')
})

test('a refused message stays in the field', async ({ page }) => {
  await enter(page)
  await page.getByLabel('Сообщение', { exact: true }).fill('сломайся')
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(page.getByRole('alert')).toContainText('сообщение не передано')
  await expect(page.getByLabel('Сообщение', { exact: true })).toHaveValue('сломайся')
  await expect(page.getByTestId('mine')).toHaveCount(1)
})

test('a photo takes two presses and can be removed', async ({ page }) => {
  await enter(page)
  await page.getByRole('button', { name: 'Сфотографировать' }).click()
  const shutter = page.getByRole('button', { name: 'Снять' })
  await expect(shutter).toBeEnabled()
  await shot(page, 'camera')
  await shutter.click()
  await expect(page.getByTestId('camera')).toHaveCount(0)
  await expect(page.getByTestId('photo')).toHaveCount(1)
  await page.getByRole('button', { name: 'Сфотографировать' }).click()
  await expect(shutter).toBeEnabled()
  await shutter.click()
  await expect(page.getByTestId('photo')).toHaveCount(2)
  await page.getByRole('button', { name: 'Убрать фото' }).first().click()
  await expect(page.getByTestId('photo')).toHaveCount(1)
  await page.getByLabel('Сообщение', { exact: true }).fill('обед')
  await shot(page, 'photo')
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(page.getByText('Принял: обед')).toBeVisible()
  await expect(page.getByTestId('photo')).toHaveCount(0)
  await expect(page.getByTestId('mine').filter({ hasText: 'обед' }).locator('img')).toBeVisible()
  const { sent, sizes } = (await (await page.request.get('/test/state')).json()) as { sent: { attachments: string[] }[]; sizes: number[] }
  expect(sent[0].attachments).toHaveLength(1)
  expect(Math.min(...sizes)).toBeGreaterThan(1000)
})

test('back closes the camera, then returns to the dialog, then leaves', async ({ page }) => {
  await enter(page)
  const back = () => page.evaluate(() => window.dispatchEvent(new Event('app-back', { cancelable: true })))
  await page.getByRole('button', { name: 'Сфотографировать' }).click()
  await expect(page.getByTestId('camera')).toBeVisible()
  expect(await back()).toBe(false)
  await expect(page.getByTestId('camera')).toHaveCount(0)
  await openThread(page, 'Данные')
  await expect(page.getByLabel('Сообщение', { exact: true })).toBeHidden()
  expect(await back()).toBe(false)
  await expect(page.getByLabel('Сообщение', { exact: true })).toBeVisible()
  expect(await back()).toBe(true)
})

test('a form is filled with buttons', async ({ page }) => {
  await enter(page)
  await page.getByRole('button', { name: 'Записать тренировку' }).click()
  const form = page.getByTestId('form')
  await expect(form).toHaveCount(1)
  await form.getByRole('button', { name: 'Грудь' }).click()
  await expect(form.getByRole('button', { name: 'Грудь' })).toHaveAttribute('aria-pressed', 'true')
  await form.getByRole('button', { name: 'Бёдра' }).click()
  await expect(form.getByRole('button', { name: 'Бёдра' })).toHaveAttribute('aria-pressed', 'true')
  await shot(page, 'form')
  await form.getByRole('button', { name: 'Записать' }).click()
  await expect(form.getByText('Записано')).toBeVisible()
  await expect(form.getByRole('button')).toHaveCount(0)
})

test('background threads are only read and mark what is new', async ({ page }) => {
  await enter(page)
  await openThread(page, 'Наблюдение')
  await expect(page.getByText('Писать не о чем: отвлечение 20 минут')).toBeVisible()
  await expect(page.getByLabel('Сообщение', { exact: true })).toBeHidden()
  await expect(page.getByText('сюда нельзя писать')).toBeVisible()
  await shot(page, 'watch')
  await openThread(page, 'Чат')
  await expect(page.getByLabel('Сообщение', { exact: true })).toBeVisible()
  await page.request.get('/test/background')
  const row = page.getByRole('button', { name: /^Наблюдение/ }).locator('visible=true')
  await expect(row.getByTestId('fresh')).toBeVisible()
  await row.click()
  await expect(page.getByText('Исправил одно сообщение')).toBeVisible()
  await expect(row.getByTestId('fresh')).toHaveCount(0)
})

test('older runs are added above without a jump', async ({ page }) => {
  await enter(page)
  await openThread(page, 'Данные')
  await expect(page.getByText('Обмен 60', { exact: true })).toBeInViewport()
  await expect(page.getByTestId('run')).toHaveCount(40)
  await page.getByTestId('timeline').evaluate((box) => (box.scrollTop = 0))
  const anchor = page.getByText('Обмен 21', { exact: true })
  const before = await anchor.boundingBox()
  await page.getByRole('button', { name: 'Раньше' }).click()
  await expect(page.getByTestId('run')).toHaveCount(60)
  const after = await anchor.boundingBox()
  expect(Math.abs(after!.y - before!.y)).toBeLessThan(45)
  await expect(page.getByRole('button', { name: 'Раньше' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Вниз' }).click()
  await expect(page.getByText('Обмен 60', { exact: true })).toBeInViewport()
})

test('the end of the dialog stays in sight when the keyboard takes half of the screen', async ({ page }) => {
  await enter(page)
  const left = () =>
    page.getByTestId('timeline').evaluate((box) => Math.round(box.scrollHeight - box.scrollTop - box.clientHeight))
  await expect.poll(left).toBeLessThan(2)
  const size = page.viewportSize()!
  await page.setViewportSize({ width: size.width, height: Math.round(size.height / 2) })
  await expect.poll(left).toBeLessThan(2)
})

test('the line comes back by itself after a break', async ({ page }) => {
  await enter(page)
  await expect(page.getByLabel('на связи')).toBeVisible()
  await page.request.get('/test/cut')
  await expect(page.getByLabel('нет связи')).toBeVisible()
  await expect(page.getByLabel('на связи')).toBeVisible()
  await page.getByLabel('Сообщение', { exact: true }).fill('после обрыва')
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(page.getByText('Принял: после обрыва')).toBeVisible()
})

test('nothing is wider than the screen', async ({ page }) => {
  await enter(page)
  for (const title of ['Чат', 'Наблюдение', 'Данные']) {
    await openThread(page, title)
    await expect(page.getByTestId('run').first()).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)
  }
})
