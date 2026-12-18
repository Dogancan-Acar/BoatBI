import { test, expect } from '@playwright/test'
test('Yönetim paneli oturum gerektirir', async ({ page }) => {
  await page.route('**/api/v1/admin/me', (r) =>
    r.fulfill({ status: 401, json: { error: { code: 'unauthorized', message: 'Oturum gerekli' } } }),
  )
  await page.goto('/admin')
  await expect(page).toHaveURL(/\/admin\/login$/)
  await expect(page.getByRole('heading', { name: 'İşletme girişi' })).toBeVisible()
})
test('Fiyat ve yer değişiminde kullanıcıdan yeniden onay alır', async ({ page }) => {
  const trips = [8, 0, 4].map((remaining, i) => ({
    trip_id: 'trip-' + i,
    remaining,
    trip_date: '2026-12-' + (18 + i),
    unit_price_kurus: 150000,
    campaign: null,
  }))
  await page.route('**/api/v1/public/boats/prenses-mirac', (r) =>
    r.fulfill({ json: { data: { name: 'Prenses Miraç', capacity: 50, operator_name: 'Test' } } }),
  )
  await page.route('**/api/v1/public/boats/prenses-mirac/trips', (r) =>
    r.fulfill({ json: { data: trips } }),
  )
  const posts: unknown[] = []
  await page.route('**/api/v1/public/reservations', (r) => {
    posts.push(r.request().postDataJSON())
    const conflict = (code: string, details: object) =>
      r.fulfill({ status: 409, json: { error: { code, message: 'Tur değişti', details } } })
    if (posts.length === 1) return conflict('price_changed', { current_unit_price_kurus: 160000 })
    if (posts.length === 2) return conflict('capacity_exceeded', { remaining: 1 })
    if (posts.length === 3) return conflict('trip_unavailable', {})
    return r.fulfill({
      status: 201,
      json: {
        data: {
          reference: 'DEMO-ABC123',
          boat_name: 'Prenses Miraç',
          trip_date: trips[2].trip_date,
          passenger_count: 1,
          total_price_kurus: 150000,
          payment_collected: false,
        },
      },
    })
  })
  await page.goto('/book/prenses-mirac')
  const button = (name: string) => page.getByRole('button', { name })
  const dates = page.locator('.booking-dates button')
  await expect(dates.nth(1)).toBeDisabled()
  await button('Kişi sayısını artır').click()
  await button('2 kişi için rezervasyon yap').click()
  const approve = button('Onayla ve rezervasyon yap')
  await expect(approve).toBeVisible()
  expect(posts).toEqual([{ trip_id: 'trip-0', passenger_count: 2, quoted_unit_price_kurus: 150000 }])
  await approve.click()
  const reserve2 = button('2 kişi için rezervasyon yap')
  await expect(reserve2).toBeDisabled()
  await expect(page.getByText(/Yeni fiyatı onaylıyor musunuz/)).toHaveCount(0)
  expect(posts[1]).toMatchObject({ quoted_unit_price_kurus: 160000 })
  await button('Kişi sayısını azalt').click()
  await button('1 kişi için rezervasyon yap').click()
  await expect(page.getByText('Seçtiğiniz gün artık müsait değil.')).toBeVisible()
  await dates.last().click()
  await button('1 kişi için rezervasyon yap').click()
  await expect(page.getByText('DEMO-ABC123')).toBeVisible()
  expect(posts[3]).toEqual({ trip_id: 'trip-2', passenger_count: 1, quoted_unit_price_kurus: 150000 })
})
test('Belirsiz sunucu veya ağ hatasında çift rezervasyonu önleyen uyarı gösterir', async ({ page }) => {
  await page.route('**/api/v1/public/boats/prenses-mirac', (r) =>
    r.fulfill({ json: { data: { name: 'Prenses Miraç', capacity: 50, operator_name: 'Test' } } }),
  )
  await page.route('**/api/v1/public/boats/prenses-mirac/trips', (r) =>
    r.fulfill({
      json: {
        data: [
          {
            trip_id: 'trip-0',
            remaining: 5,
            trip_date: '2026-12-20',
            unit_price_kurus: 150000,
            campaign: null,
          },
        ],
      },
    }),
  )
  let attempt = 0
  await page.route('**/api/v1/public/reservations', (r) => {
    attempt++
    if (attempt === 1) return r.fulfill({ status: 502, contentType: 'text/html', body: 'Bad Gateway' })
    return r.fulfill({
      status: 500,
      json: { error: { code: 'internal', message: 'Beklenmeyen hata' } },
    })
  })
  await page.goto('/book/prenses-mirac')
  const action = page.getByRole('button', { name: /1 kişi için rezervasyon yap/ })
  await action.click()
  await expect(page.getByText(/Rezervasyon doğrulanamadı/)).toBeVisible()
  await action.click()
  await expect(page.getByText(/Rezervasyon doğrulanamadı/)).toBeVisible()
})
