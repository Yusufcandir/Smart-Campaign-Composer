import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import App from './App.vue'
import type { ChannelStatus, SendingStatus } from './api'
import answers from './testdata/approvals.jsonl?raw'
import approved from './testdata/campaign-approved.json?raw'
import draft from './testdata/campaign.json?raw'
import config from './testdata/config.json?raw'
import statuses from './testdata/status.jsonl?raw'

const [queued, sending, paused, retrying, sent, troubled] = statuses.trim().split('\n')
const reply = (body: string, status = 200) => async () => new Response(body, { status })
const lost = () => Promise.reject(new TypeError('Failed to fetch'))
const never = () => new Promise<Response>(() => {})
const untilAborted = (signal: AbortSignal) =>
  new Promise<Response>((_, reject) => signal.addEventListener('abort', () => reject(signal.reason)))

// changed gerçek cevabın SMS kanalını değiştirir.
function changed(body: string, sms: Partial<ChannelStatus>) {
  const s: SendingStatus = JSON.parse(body)
  Object.assign(s.channels[0], sms)
  return JSON.stringify(s)
}

let hidden = false
function hide(value: boolean) {
  hidden = value
  document.dispatchEvent(new Event('visibilitychange'))
}
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'], now: new Date(2026, 11, 27, 20, 22, 31) })
  Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden })
})
enableAutoUnmount(afterEach)
afterEach(() => {
  hidden = false
  vi.useRealTimers()
  vi.restoreAllMocks()
})

async function open(answer: (signal: AbortSignal) => Promise<Response>, campaign = approved) {
  history.replaceState(null, '', '/campaigns/1')
  const ask = vi.fn<(signal: AbortSignal) => Promise<Response>>(answer)
  const read = vi.fn(reply(campaign))
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
    if (url === '/api/config') return new Response(config)
    if (url === '/api/campaigns/1/approve') return new Response(answers.trim().split('\n')[3])
    if (url === '/api/campaigns/1/status') return ask(init.signal!)
    return read()
  })
  const page = mount(App, { attachTo: document.body })
  await flushPromises()
  const text = (selector: string) => page.findAll(selector).map((e) => e.text())
  return {
    page,
    ask,
    read,
    tag: () => page.get('.tag'),
    heading: () => page.get('#approved').text(),
    note: () => page.get('.approved > div > .line').text(),
    waits: () => text('.channel .line'),
    rows: () => text('.channel .row'),
    spoken: () => page.get('.approved [role=status]').text(),
    // after süre dolmadan istek atılmadığını, dolunca bir istek atıldığını doğrular.
    after: async (ms: number) => {
      const before = ask.mock.calls.length
      vi.advanceTimersByTime(ms - 1)
      await flushPromises()
      expect(ask).toHaveBeenCalledTimes(before)
      vi.advanceTimersByTime(1)
      await flushPromises()
      expect(ask).toHaveBeenCalledTimes(before + 1)
    },
    // silent bir dakika boyunca, varsa act yapıldıktan sonra da, istek atılmadığını doğrular.
    silent: async (act = () => {}) => {
      const before = ask.mock.calls.length
      act()
      vi.advanceTimersByTime(60_000)
      await flushPromises()
      expect(ask).toHaveBeenCalledTimes(before)
    },
  }
}

test.each([
  ['sırada', queued, 'Sırada', 'Sırada', [], 'Varsa önceki mesajlar bitince başlar.', ['', '']],
  ['gönderiliyor', sending, 'Gönderiliyor', 'Gönderiliyor', [], '', ['', '']],
  ['SMS durdu', paused, 'Gönderiliyor', 'Gönderiliyor', [], '', ['Hız sınırı doldu, 4 sn sonra devam eder', '']],
  ['tekrar bekliyor', retrying, 'Gönderiliyor', 'Gönderiliyor', [], '', ['', '1 mesaj 40 sn sonra yeniden denenecek']],
  ['gönderildi', sent, 'Gönderildi', 'Gönderildi', ['good'], '', ['', '']],
  ['sorunlu bitti', troubled, 'Bitti', 'Gönderim bitti, 4 mesaj sorunlu', ['warn'], '', ['', '']],
])('%s: etiket, başlık ve kanal satırı', async (_, answer, tag, heading, color, note, waits) => {
  const p = await open(reply(answer))
  expect(p.tag().text()).toBe(tag)
  expect(p.tag().classes()).toEqual(['tag', ...color])
  expect(p.heading()).toBe(heading)
  expect(p.note()).toBe(note)
  expect(p.waits()).toEqual(waits)
  expect(p.page.get('.approved').text()).toContain('Onaylandı: 25 Aralık 2026')
})

test('sayılar kanal başına yazar, yoldaki mesaj bekleyenlerdedir', async () => {
  const p = await open(reply(changed(sending, { total: 2197, sent: 1401, waiting: 716, sending: 1, retrying: 79 })))
  expect(p.rows()).toEqual(['SMS 1.401 / 2.197 gönderildi', 'Email 3 / 7 gönderildi'])
  const rows = (channel: number) => {
    const list = p.page.findAll('.channel dl')[channel]
    return list.findAll('dt').map((dt, i) => `${dt.text()} ${list.findAll('dd')[i].text()}`)
  }
  expect(rows(0)).toEqual(['Bekleyen 717', 'Tekrar denenecek 79', 'Başarısız 0', 'Sonucu belirsiz 0'])
  expect(rows(1)).toEqual(['Bekleyen 3', 'Tekrar denenecek 1', 'Başarısız 0', 'Sonucu belirsiz 0'])

  p.ask.mockImplementation(reply(troubled))
  await p.after(1000)
  expect(rows(0)).toEqual(['Bekleyen 0', 'Tekrar denenecek 0', 'Başarısız 1', 'Sonucu belirsiz 1'])
  expect(rows(1)).toEqual(['Bekleyen 0', 'Tekrar denenecek 0', 'Başarısız 0', 'Sonucu belirsiz 1', 'İzni geri çekilen 1'])
  expect(p.page.findAll('.approved li').map((li) => li.text().slice(0, 12))).toEqual(['Başarısız me', 'Sonucu belir', 'İzni geri çe'])
})

test('ilerleme çubuğu kanal adıyla ve sayılarla okunur', async () => {
  const p = await open(reply(sending))
  const bars = p.page.findAll<HTMLProgressElement>('progress')
  expect(bars.map((b) => document.getElementById(b.attributes('aria-labelledby')!)?.textContent)).toEqual(['SMS', 'Email'])
  expect(bars.map((b) => b.attributes('aria-valuetext'))).toEqual(['3 / 7 gönderildi', '3 / 7 gönderildi'])
  expect(bars.map((b) => [b.element.value, b.element.max])).toEqual([[3, 7], [3, 7]])
})

test.each<[string, Partial<ChannelStatus>, string, string]>([
  ['bir kanal başladıysa sırada değildir', { waiting: 6, sending: 1 }, 'Gönderiliyor', ''],
  ['sırada beklerken kanal durabilir', { paused_seconds: 2 }, 'Sırada', 'Hız sınırı doldu, 2 sn sonra devam eder'],
  ['duraklama tekrardan önce gelir', { waiting: 0, sent: 6, retrying: 1, next_retry_seconds: 0, paused_seconds: 3 }, 'Gönderiliyor', 'Hız sınırı doldu, 3 sn sonra devam eder'],
  ['birden çok tekrar', { waiting: 0, sent: 5, retrying: 2, next_retry_seconds: 9 }, 'Gönderiliyor', 'İlk yeniden deneme 9 sn sonra'],
  ['bir dakikadan kısa tekrar', { waiting: 0, sent: 6, retrying: 1, next_retry_seconds: 59 }, 'Gönderiliyor', '1 mesaj 59 sn sonra yeniden denenecek'],
  ['bir dakikalık tekrar', { waiting: 0, sent: 6, retrying: 1, next_retry_seconds: 60 }, 'Gönderiliyor', '1 mesaj yaklaşık 1 dk sonra yeniden denenecek'],
  ['dakika en yakına yuvarlanır', { waiting: 0, sent: 6, retrying: 1, next_retry_seconds: 331 }, 'Gönderiliyor', '1 mesaj yaklaşık 6 dk sonra yeniden denenecek'],
  ['birden çok uzun tekrar', { waiting: 0, sent: 5, retrying: 2, next_retry_seconds: 80 }, 'Gönderiliyor', 'İlk yeniden deneme yaklaşık 1 dk sonra'],
  ['uzun duraklama', { paused_seconds: 331 }, 'Sırada', 'Hız sınırı doldu, yaklaşık 6 dk sonra devam eder'],
  ['sırası gelen tekrar', { waiting: 0, sent: 6, retrying: 1, next_retry_seconds: 0 }, 'Gönderiliyor', '1 mesaj birazdan yeniden denenecek'],
  ['bekleyen varken tekrar yazmaz', { waiting: 1, sent: 5, retrying: 1, next_retry_seconds: 9 }, 'Gönderiliyor', ''],
  ['yolda varken tekrar yazmaz', { waiting: 0, sending: 1, sent: 5, retrying: 1, next_retry_seconds: 9 }, 'Gönderiliyor', ''],
  ['kanalı biten kampanyada duraklama yazmaz', { waiting: 0, sent: 7, paused_seconds: 3 }, 'Gönderiliyor', ''],
])('%s', async (_, sms, tag, wait) => {
  const p = await open(reply(changed(queued, sms)))
  expect(p.tag().text()).toBe(tag)
  expect(p.waits()[0]).toBe(wait)
})

test('onaydan sonra sayfa yenilenmeden gönderim başlar', async () => {
  const p = await open(never, draft)
  expect(p.ask).not.toHaveBeenCalled() // onaysız kampanyada sorulmaz
  p.read.mockImplementation(reply(approved))
  await p.page.get('.approve button').trigger('click')
  await flushPromises()
  expect(p.ask).toHaveBeenCalledTimes(1) // kampanya yeniden okununca ikinci kez sorulmaz
  expect(p.tag().text()).toBe('Onaylandı')
  expect(document.activeElement?.id).toBe('approved')
  const heading = document.activeElement
  p.ask.mockImplementation(reply(sending))
  hide(true)
  hide(false)
  await flushPromises()
  expect(p.heading()).toBe('Gönderiliyor')
  expect(document.activeElement).toBe(heading) // odak ilk cevapla kaybolmaz
})

test('sonraki istek cevaptan 1 saniye sonra çıkar, aynı anda tek istek olur, bitince durur', async () => {
  const p = await open(reply(queued))
  let finish!: (r: Response) => void
  p.ask.mockImplementation(() => new Promise((resolve) => (finish = resolve)))
  await p.after(1000)
  await p.silent() // cevap gelmeden yenisi çıkmaz
  finish(new Response(sending))
  await flushPromises()
  p.ask.mockImplementation(reply(sent))
  await p.after(1000)
  expect(p.heading()).toBe('Gönderildi')
  await p.silent()
  await p.silent(() => (hide(true), hide(false)))
})

test('bağlantı kopunca sayılar kalır, aralık uzar, gelince 1 saniyeye döner', async () => {
  const p = await open(reply(paused))
  p.ask.mockImplementation(lost)
  await p.after(1000)
  expect(p.note()).toBe('Güncellenemiyor, son bilgi 20:22:31')
  expect(p.rows()).toEqual(['SMS 3 / 7 gönderildi', 'Email 3 / 7 gönderildi'])
  expect(p.tag().text()).toBe('Gönderiliyor')
  expect(p.waits()).toEqual(['', '']) // eski süre yanlış olurdu
  await p.after(2000)
  p.ask.mockImplementation(reply('{"code":"internal"}', 500))
  await p.after(5000)
  p.ask.mockImplementation(reply('<!doctype html>'))
  await p.after(10_000)
  p.ask.mockImplementation(reply('{}'))
  await p.after(10_000)
  expect(p.note()).toBe('Güncellenemiyor, son bilgi 20:22:31')
  p.ask.mockImplementation(reply(sending))
  await p.after(10_000)
  expect(p.note()).toBe('')
  await p.after(1000)
  p.ask.mockImplementation(lost)
  await p.after(1000)
  expect(p.note()).toBe('Güncellenemiyor, son bilgi 20:23:10')
  await p.after(2000) // sayaç baştan başlar
})

test('ilk cevap alınamazsa onay görünür kalır ve yeniden denenir', async () => {
  const p = await open(lost)
  expect(p.tag().text()).toBe('Onaylandı')
  expect(p.note()).toContain('okunamadı')
  expect(p.page.get('.approved').text()).toContain('3 mesaj gönderim kuyruğuna')
  p.ask.mockImplementation(reply(sending))
  await p.after(2000)
  expect(p.heading()).toBe('Gönderiliyor')
})

test('cevap vermeyen istek 5 saniyede bırakılır', async () => {
  const limit = new AbortController()
  const timeout = vi.spyOn(AbortSignal, 'timeout').mockReturnValue(limit.signal)
  const p = await open(reply(sending))
  p.ask.mockImplementation(untilAborted)
  await p.after(1000)
  expect(timeout).toHaveBeenLastCalledWith(5000)
  expect(p.note()).toBe('')
  limit.abort()
  await flushPromises()
  expect(p.note()).toContain('Güncellenemiyor')
})

test('sekme arka plandayken durur, dönünce hemen yenilenir', async () => {
  const p = await open(reply(queued))
  hide(true)
  await p.silent()
  p.ask.mockImplementation(untilAborted)
  hide(false)
  expect(p.ask).toHaveBeenCalledTimes(2) // beklemeden
  hide(true) // istek yoldayken
  expect(p.ask.mock.lastCall![0].aborted).toBe(true)
  await p.silent()
  expect(p.note()).not.toContain('Güncellenemiyor') // kendi kestiğimiz istek kopma sayılmaz
  p.ask.mockImplementation(reply(sending))
  hide(false)
  await flushPromises()
  expect(p.heading()).toBe('Gönderiliyor')
  await p.after(1000)
})

test('arka planda açılan sekme ancak görününce sorar', async () => {
  hidden = true
  const p = await open(reply(sending))
  await p.silent()
  expect(p.ask).not.toHaveBeenCalled()
  hide(false)
  await flushPromises()
  expect(p.heading()).toBe('Gönderiliyor')
})

test('sayfadan çıkınca durur', async () => {
  const p = await open(reply(sending))
  p.ask.mockImplementation(never)
  await p.after(1000)
  await p.page.get('.head a').trigger('click')
  await flushPromises()
  expect(p.ask.mock.lastCall![0].aborted).toBe(true)
  await p.silent()
  await p.silent(() => (hide(true), hide(false)))
})

test('ekran okuyucu yalnızca başlangıcı, bitişi ve bağlantıyı duyar', async () => {
  const p = await open(never)
  const region = p.page.get('.approved [role=status]').element
  expect(p.spoken()).toBe('')
  const heard: string[] = []
  const hear = async (answer: () => Promise<Response>, ms: number) => {
    p.ask.mockImplementation(answer)
    const before = p.spoken()
    await p.after(ms)
    if (p.spoken() !== before) heard.push(p.spoken())
  }
  p.ask.mockImplementation(reply(queued))
  hide(true)
  hide(false)
  await flushPromises()
  expect(p.spoken()).toBe('')
  await hear(reply(sending), 1000)
  await hear(reply(paused), 1000)
  await hear(reply(sending), 1000)
  await hear(lost, 1000)
  await hear(lost, 2000)
  await hear(reply(retrying), 5000)
  await hear(lost, 1000)
  await hear(reply(troubled), 2000)
  expect(heard).toEqual([
    'Gönderiliyor.',
    'Bağlantı koptu, gönderim durumu güncellenemiyor.',
    'Bağlantı geri geldi.',
    'Bağlantı koptu, gönderim durumu güncellenemiyor.',
    'Bağlantı geri geldi. Gönderim bitti, 4 mesaj sorunlu.',
  ])
  expect(p.page.get('.approved [role=status]').element).toBe(region)
})
