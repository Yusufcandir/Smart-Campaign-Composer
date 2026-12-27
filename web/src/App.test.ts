import { flushPromises, mount } from '@vue/test-utils'
import { expect, test, vi } from 'vitest'
import App from './App.vue'

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })
const mock = { model: 'mock', examples: [{ brief: 'Bütün kullanıcılara duyur.', unsupported: false }] }

async function open(answer: () => Promise<Response>) {
  const fetch = vi.fn<(...request: Parameters<typeof globalThis.fetch>) => Promise<Response>>(answer)
  vi.stubGlobal('fetch', async (...request: Parameters<typeof fetch>) =>
    String(request[0]) === '/api/campaigns' ? json({ campaigns: [] }) : fetch(...request)) // liste recent.test.ts içinde
  const page = mount(App)
  await flushPromises()
  return { page, fetch }
}

test('mock çalışıyorsa uyarı kalıcıdır', async () => {
  const { page, fetch } = await open(async () => json(mock))
  expect(fetch).toHaveBeenCalledWith('/api/config', expect.anything())
  expect(page.get('h1').text()).toBe('Smart Campaign Composer')
  expect(page.get('[role=status]').text()).toContain('Deneme modu: Claude kullanılmıyor')
  expect(page.get('[role=status]').find('button').exists()).toBe(false) // kapatma düğmesi yok
})

test('Claude çalışıyorsa uyarı yok', async () => {
  const { page } = await open(async () => json({ model: 'claude-haiku-5-5', examples: [] }))
  expect(page.get('[role=status]').text()).toBe('')
  expect(page.find('.examples').exists()).toBe(false)
  expect(page.find('form').exists()).toBe(true)
})

test.each<[string, () => Promise<Response>]>([
  ['bağlantı yok', () => Promise.reject(new TypeError('Failed to fetch'))],
  ['sunucu hatası', async () => json(mock, 500)],
  ['JSON değil', async () => new Response('<!doctype html>')],
  ['model alanı yok', async () => json({ examples: [] })],
])('%s: hata görünür, yeniden denenebilir', async (_, answer) => {
  const { page, fetch } = await open(answer)
  expect(page.get('[role=alert]').text()).toContain('Sunucudan cevap alınamadı')
  expect(page.get('[role=status]').text()).toBe('')

  fetch.mockImplementation(async () => json(mock))
  await page.get('button').trigger('click')
  await flushPromises()
  expect(fetch).toHaveBeenCalledTimes(2)
  expect(page.get('[role=alert]').text()).toBe('')
  expect(page.get('[role=status]').text()).toContain('Deneme modu')
})

// Sunucu bağlantıyı açık tutup susarsa sayfa sonsuza kadar beklemez.
test('hiç cevap gelmezse süre dolunca hata görünür', async () => {
  const stop = new AbortController()
  const timeout = vi.spyOn(AbortSignal, 'timeout').mockReturnValue(stop.signal)
  vi.stubGlobal('fetch', (_: string, init: RequestInit) =>
    new Promise((_, reject) => init.signal!.addEventListener('abort', () => reject(init.signal!.reason))))
  const page = mount(App)
  await flushPromises()
  expect(timeout).toHaveBeenCalledWith(5000)
  expect(page.get('main').text()).toBe('')
  stop.abort()
  await flushPromises()
  expect(page.get('[role=alert]').text()).toContain('Sunucudan cevap alınamadı')
})

test('yeniden denerken ikinci basış yeni istek atmaz', async () => {
  const { page, fetch } = await open(() => Promise.reject(new TypeError()))
  fetch.mockImplementation(() => new Promise(() => {}))
  await page.get('button').trigger('click')
  await page.get('button').trigger('click')
  expect(page.get('button').text()).toBe('Deneniyor…')
  expect(fetch).toHaveBeenCalledTimes(2)
})
