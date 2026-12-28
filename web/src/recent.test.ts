import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import App from './App.vue'
import draft from './testdata/campaign.json?raw'
import campaigns from './testdata/campaigns.json?raw'
import config from './testdata/config.json?raw'

enableAutoUnmount(afterEach)
const scrolled = vi.fn()
beforeEach(() => {
  sessionStorage.clear()
  Element.prototype.scrollIntoView = scrolled // jsdom'da yok
})

const reply = (body: string, status = 200) => async () => new Response(body, { status })
const listOf = (...changes: object[]) => JSON.stringify({ campaigns: changes.map((c, i) => ({ id: i + 1, brief: 'x', status: 'draft', problems: 0, ...c })) })

// pageOf from'dan to'ya kadar inen numaralarla bir sayfadır.
const pageOf = (from: number, to: number, more: boolean) =>
  JSON.stringify({ campaigns: Array.from({ length: from - to + 1 }, (_, i) => ({ id: from - i, brief: 'x', status: 'draft', problems: 0 })), more })

async function open(answer: (signal: AbortSignal, url: string) => Promise<Response>, path = '/') {
  history.replaceState(null, '', path)
  const read = vi.fn(answer)
  let drop = () => {}
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
    if (url === '/api/config') return new Response(config)
    if (/^\/api\/campaigns(\?|$)/.test(url)) return read(init.signal!, url)
    if (url === '/api/generate') return new Promise((_, reject) => (drop = () => reject(new TypeError())))
    return new Response(draft)
  })
  const page = mount(App, { attachTo: document.body })
  await flushPromises()
  return {
    page,
    read,
    drop: () => drop(),
    ids: () => page.findAll('.recent a').map((a) => Number(a.attributes('href')!.split('/').pop())),
    more: () => page.find('.recent button'),
    rows: () => page.findAll('.recent li').map((li) => li.findAll('b, span').map((e) => e.text())),
    back: async () => {
      history.replaceState(null, '', '/')
      dispatchEvent(new PopStateEvent('popstate'))
      await flushPromises()
    },
  }
}

test('gerçek cevap: beş durum, hazır brieflerin altında', async () => {
  const { page, rows } = await open(reply(campaigns))
  expect(rows()).toEqual([
    ['Kampanya 5', 'Yalnızca İstanbul', 'Onay bekliyor'],
    ['Kampanya 4', 'Hafta sonu kargo bedava', 'Sırada'],
    ['Kampanya 3', 'Geri çağır', 'Gönderiliyor'],
    ['Kampanya 2', 'Bütün kullanıcılara yeni sezonu duyur', 'Gönderildi'],
    ['Kampanya 1', 'Sepetini bırakanlara %30 indirim', 'Bitti, 14 mesaj sorunlu'],
  ])
  expect(page.findAll('.recent .tag').map((tag) => tag.classes().slice(1))).toEqual([[], [], [], ['good'], ['warn']])
  expect(page.findAll('.examples h3').map((h) => h.text())).toEqual(["Hazır brief'ler", 'Desteklenmeyen istek örneği', 'Kampanyalar'])
})

test('gönderim sürerken sorunlu mesaj yazmaz', async () => {
  const { rows } = await open(reply(listOf({ status: 'sending', problems: 3 })))
  expect(rows()).toEqual([['Kampanya 1', 'x', 'Gönderiliyor']])
})

test('uzun brief kesilir, emoji bölünmez, HTML yazı olarak görünür', async () => {
  const { page, rows } = await open(reply(listOf({ brief: '😀'.repeat(2000) }, { brief: '<img src=x>\n\n  sonra' })))
  expect(rows().map((r) => r[1])).toEqual(['😀'.repeat(200), '<img src=x> sonra'])
  expect(page.find('img').exists()).toBe(false)
})

test('kampanya yoksa ve cevap gelmeden bölüm görünmez', async () => {
  expect((await open(reply('{"campaigns":[]}'))).page.find('.recent').exists()).toBe(false)
  expect((await open(() => new Promise(() => {}))).page.find('.recent').exists()).toBe(false)
})

test.each<[string, () => Promise<Response>]>([
  ['bağlantı yok', () => Promise.reject(new TypeError('Failed to fetch'))],
  ['sunucu hatası', reply(campaigns, 500)],
  ['JSON değil', reply('<!doctype html>')],
  ['liste yok', reply('{}')],
])('%s: kısa hata yazar, brief formu çalışır', async (_, answer) => {
  const { page } = await open(answer)
  expect(page.get('.recent').text()).toContain('Liste okunamadı')
  await page.get('.examples button').trigger('click')
  expect(page.get('textarea').element.value).toBe(JSON.parse(config).examples[0].brief)
  await page.get('form').trigger('submit')
  expect(page.get('.stage [role=status]').text()).toContain('Brief okunuyor')
})

test('cevap vermeyen istek 5 saniyede bırakılır', async () => {
  const stop = new AbortController()
  const timeout = vi.spyOn(AbortSignal, 'timeout').mockReturnValue(stop.signal)
  const { page } = await open((signal) => new Promise((_, reject) => signal.addEventListener('abort', () => reject(signal.reason))))
  expect(timeout.mock.calls).toEqual([[5000], [5000]]) // ayar ve liste
  stop.abort()
  await flushPromises()
  expect(page.get('.recent').text()).toContain('Liste okunamadı')
  timeout.mockRestore()
})

test('sayfa açılınca ve kampanyadan dönünce okunur, kendiliğinden yenilenmez', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'setInterval'] })
  const { page, read, rows, back } = await open(reply(listOf({ status: 'queued' })))
  vi.advanceTimersByTime(600_000)
  await flushPromises()
  expect(read).toHaveBeenCalledTimes(1)
  vi.useRealTimers()

  await page.get('.recent a').trigger('click')
  await flushPromises()
  expect(location.pathname).toBe('/campaigns/1')
  expect(page.find('.recent').exists()).toBe(false)
  read.mockImplementation(reply(listOf({ status: 'finished' })))
  await back()
  expect(read).toHaveBeenCalledTimes(2)
  expect(rows()[0][2]).toBe('Gönderildi')
})

test('kampanya linkiyle açılan sayfa listeyi dönünce okur', async () => {
  const { read, back } = await open(reply(campaigns), '/campaigns/1')
  expect(read).not.toHaveBeenCalled()
  await back()
  expect(read).toHaveBeenCalledTimes(1)
})

test('Ctrl ile ve orta tıklama tarayıcıya bırakılır', async () => {
  const { page } = await open(reply(campaigns))
  const link = page.get('.recent a')
  expect(link.attributes('href')).toBe('/campaigns/5')
  const press = (type: string, init: MouseEventInit) => {
    const event = new MouseEvent(type, { bubbles: true, cancelable: true, ...init })
    document.addEventListener(type, (e) => { prevented = e.defaultPrevented; e.preventDefault() }, { once: true }) // jsdom sayfa açamaz
    let prevented = false
    link.element.dispatchEvent(event)
    return prevented
  }
  for (const key of ['ctrlKey', 'metaKey', 'shiftKey']) expect(press('click', { [key]: true })).toBe(false)
  expect(press('auxclick', { button: 1 })).toBe(false)
  expect(location.pathname).toBe('/')
  expect(press('click', {})).toBe(true)
  expect(location.pathname).toBe('/campaigns/5')
})

test('üretim sürerken gizlenir, hata olursa geri gelir', async () => {
  const { page, drop } = await open(reply(campaigns))
  await page.get('textarea').setValue('Duyur')
  await page.get('form').trigger('submit')
  await flushPromises()
  expect(page.get('.recent').isVisible()).toBe(false)
  drop()
  await flushPromises()
  expect(page.get('.recent').isVisible()).toBe(true)
})

const down = (from: number, to: number) => Array.from({ length: from - to + 1 }, (_, i) => from - i)

test('daha eskileri sona eklenir, odak ilk yeni satıra geçer, kutu başa dönmez, son sayfada düğme kaybolur', async () => {
  const { page, read, ids, more } = await open(async (_, url) => {
    const before = Number(new URL(url, 'http://x').searchParams.get('before') ?? 46)
    return new Response(pageOf(before - 1, Math.max(before - 20, 1), before > 21))
  })
  const box = page.get('.recent ul').element
  const focus = vi.spyOn(HTMLElement.prototype, 'focus')
  box.scrollTop = 700
  expect(ids()).toEqual(down(45, 26))
  for (const [url, from] of [['/api/campaigns?before=26', 25], ['/api/campaigns?before=6', 5]] as const) {
    ;(more().element as HTMLElement).focus()
    await more().trigger('click')
    await more().trigger('click') // okunurken ikinci basış istek atmaz
    await flushPromises()
    expect(read.mock.lastCall![1]).toBe(url)
    expect(document.activeElement?.getAttribute('href')).toBe(`/campaigns/${from}`)
    expect(focus).toHaveBeenLastCalledWith({ preventScroll: true })
    expect(scrolled).toHaveBeenLastCalledWith({ block: 'nearest' })
    expect(box.scrollTop).toBe(700)
  }
  expect(read).toHaveBeenCalledTimes(3)
  expect(ids()).toEqual(down(45, 1))
  expect(more().exists()).toBe(false)
  focus.mockRestore()
})

test('sonraki sayfa okunamazsa satırlar ve odak kalır, düğme yeniden dener', async () => {
  const { page, read, ids, more } = await open(reply(pageOf(25, 6, true)))
  ;(more().element as HTMLElement).focus()
  read.mockImplementation(reply('{"code":"internal"}', 500))
  await more().trigger('click')
  await flushPromises()
  expect(page.get('.recent [role=alert]').text()).toContain('Daha eskileri okunamadı')
  expect(ids()).toEqual(down(25, 6))
  expect(document.activeElement).toBe(more().element)
  read.mockImplementation(reply(pageOf(5, 1, false)))
  await more().trigger('click')
  expect(page.find('.recent [role=alert]').exists()).toBe(false)
  await flushPromises()
  expect(read.mock.lastCall![1]).toBe('/api/campaigns?before=6')
  expect(ids()).toEqual(down(25, 1))
})

test('okunurken başka yere geçenin odağı alınmaz; eskiler bu sırada silindiyse odak son satırda kalır', async () => {
  const { page, read, ids, more } = await open(reply(pageOf(45, 26, true)))
  read.mockImplementation(reply(pageOf(25, 6, true)))
  ;(more().element as HTMLElement).focus()
  await more().trigger('click')
  const brief = page.get('textarea').element
  brief.focus()
  await flushPromises()
  expect(ids()).toHaveLength(40)
  expect(document.activeElement).toBe(brief)

  read.mockImplementation(reply('{"campaigns":[],"more":false}'))
  ;(more().element as HTMLElement).focus()
  await more().trigger('click')
  await flushPromises()
  expect(more().exists()).toBe(false)
  expect(document.activeElement?.getAttribute('href')).toBe('/campaigns/6')
})
