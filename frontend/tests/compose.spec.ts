import { test, expect } from '@playwright/test'

// Uses the seeded local Compose database. Run with PRUVATEST=compose.
test('Mobil rezervasyon panele yansır ve iptal edilince koltuk geri açılır', async ({
  page,
  browser,
}) => {
  const password = process.env.ADMIN_PASSWORD
  if (!password) throw new Error('Yerel test için ADMIN_PASSWORD gerekli.')
  await page.goto('/admin/login')
  await page.locator('[name=username]').fill(process.env.ADMIN_USERNAME ?? 'admin')
  await page.locator('[name=password]').fill(password)
  await page.getByRole('button', { name: 'Giriş yap' }).click()
  await page
    .getByRole('combobox', { name: 'Tekne', exact: true })
    .selectOption({ label: 'Prenses Miraç' })
  const counter = page.locator('.an-next strong')
  await expect(page.locator('.an-upcoming h2').first()).toHaveText('Prenses Miraç')
  const initial = await counter.innerText()
  const [n, cap] = initial.split(' / ')
  const guest = await browser.newPage({ viewport: { width: 390, height: 844 } })
  await guest.goto('http://localhost:8088/book/prenses-mirac')
  const action = guest.getByRole('button', { name: /1 kişi için rezervasyon yap/ })
  await expect(action).toBeVisible()
  const response = guest.waitForResponse((r) => r.url().endsWith('/public/reservations'))
  await action.click()
  const result = await response
  expect(result.status()).toBe(201)
  const { data } = await result.json()
  await expect(guest.locator('code')).toHaveText(data.reference)
  await expect(guest.getByText('Ödeme alınmamıştır.')).toBeVisible()
  await guest.close()
  await page.bringToFront()
  await expect(counter).toHaveText(Number(n) + 1 + ' / ' + cap, { timeout: 35000 })
  await page.locator('.an-next a').click()
  const row = page.getByRole('row').filter({ hasText: data.reference })
  await row.getByRole('button', { name: 'Yönet' }).click()
  await page.getByRole('button', { name: 'Rezervasyonu iptal et' }).click()
  await page.getByRole('button', { name: 'İptali onayla' }).click()
  await expect(row).toContainText('İptal edildi')
  await page.goto('/admin')
  await page
    .getByRole('combobox', { name: 'Tekne', exact: true })
    .selectOption({ label: 'Prenses Miraç' })
  await expect(counter).toHaveText(initial)
})
test.setTimeout(60000)
