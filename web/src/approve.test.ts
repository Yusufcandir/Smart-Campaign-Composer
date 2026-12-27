import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, expect, test, vi } from 'vitest'
import App from './App.vue'
import type { Campaign } from './api'
import answers from './testdata/approvals.jsonl?raw'
import approvedAnswer from './testdata/campaign-approved.json?raw'
import blocked from './testdata/campaign-blocked.json?raw'
import normal from './testdata/campaign.json?raw'
import config from './testdata/config.json?raw'

enableAutoUnmount(afterEach)
const [stale, audienceChanged, notApprovable, success, otherApproved] = answers.trim().split('\n')
const reply = (body: string, status = 200) => async () => new Response(body, { status })
const lost = () => Promise.reject(new DOMException('', 'TimeoutError'))
const never = () => new Promise<Response>(() => {})

// changed gerçek cevabın değiştirilmiş hâlidir.
function changed(change: (c: Campaign) => void, body = normal) {
  const c: Campaign = JSON.parse(body)
  change(c)
  return JSON.stringify(c)
}
const approvedBy = (version: number) => changed((c) => (c.approved!.version_id = c.version.id = version), approvedAnswer)
const newer = changed((c) => {
  c.version.id = 5
  c.version.sms.body = 'Yeni {{first_name}}'
  c.preview!.examples[0].body = 'Yeni Ali'
  c.preview!.messages = 1234
})

async function open(first = normal) {
  history.replaceState(null, '', '/campaigns/1')
  const read = vi.fn<() => Promise<Response>>(reply(first))
  const save = vi.fn<(body: unknown) => Promise<Response>>()
  const send = vi.fn<(body: unknown, signal: AbortSignal) => Promise<Response>>()
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
    if (url === '/api/config') return new Response(config)
    if (url === '/api/campaigns') return new Response('{"campaigns":[]}') // liste recent.test.ts içinde
    if (url === '/api/campaigns/1/versions') return save(JSON.parse(init.body as string))
    if (url === '/api/campaigns/1/approve' && init.method === 'POST') return send(JSON.parse(init.body as string), init.signal!)
    if (url === '/api/campaigns/1/status') return never() // gönderim ekranı sending.test.ts içinde
    expect(url).toBe('/api/campaigns/1')
    return read()
  })
  const page = mount(App, { attachTo: document.body })
  await flushPromises()
  const button = () => page.get<HTMLButtonElement>('.approve button')
  const click = async (text: string) => {
    await page.findAll('.columns button').find((b) => b.text() === text)!.trigger('click')
    await flushPromises()
  }
  return {
    page,
    read,
    save,
    send,
    button,
    click,
    approve: async () => {
      button().element.focus()
      await button().trigger('click')
      await flushPromises()
    },
    // refused düğmenin kapalı olduğunu ve basılınca istek atmadığını doğrular, yazan nedeni döner.
    refused: async () => {
      const before = send.mock.calls.length
      expect(button().attributes('aria-disabled')).toBe('true')
      expect(button().text()).toBe('Onayla ve gönder') // gitmeyecek mesajın sayısı yazmaz
      expect(button().attributes('aria-describedby')).toBe('approve-note')
      await button().trigger('click')
      await flushPromises()
      expect(send).toHaveBeenCalledTimes(before)
      return page.get('#approve-note').text()
    },
    alert: () => page.get('.decision [role=alert]').text(),
    status: () => page.get('.decision > [role=status]').text(),
    focused: () => document.activeElement?.id || document.activeElement?.textContent,
  }
}

test('düğme mesaj sayısını yazar, ekrandaki versiyonu onaylar ve kampanyayı yeniden okur', async () => {
  const p = await open(changed((c) => ((c.version.id = 7), (c.preview!.messages = 1735))))
  const ask = vi.fn()
  vi.stubGlobal('confirm', ask)
  expect(p.button().text()).toBe('Onayla ve 1.735 mesajı gönder')
  expect(p.page.get('#approve-note').text()).toContain('geri alınamaz')
  expect(p.page.text()).not.toContain('API ile')
  p.send.mockImplementation(reply(success))
  p.read.mockImplementation(reply(approvedBy(7)))
  await p.approve()
  expect(p.send).toHaveBeenCalledExactlyOnceWith({ version_id: 7 }, expect.anything())
  expect(ask).not.toHaveBeenCalled()
  expect(p.read).toHaveBeenCalledTimes(2)
  expect(p.page.get('.panel').text().match(/onaylandı/gi)).toHaveLength(1)
  expect(p.page.get('.tag').text()).toBe('Onaylandı')
  expect(p.status()).toBe('')
  expect(p.page.get('.approved').text()).toMatch(/25 Aralık 2026.*3 mesaj gönderim kuyruğuna/) // yeniden okunan cevap
  expect(p.page.find('.approve').exists() || p.page.find('.channels').exists()).toBe(false)
  expect(p.focused()).toBe('approved')
})

test('onaydan sonraki okuma gecikse veya başarısız olsa da onay görünür', async () => {
  const p = await open()
  let fail!: (reason: Error) => void
  p.send.mockImplementation(reply(success))
  p.read.mockImplementation(() => new Promise((_, reject) => (fail = reject)))
  await p.approve()
  expect(p.page.get('.approved').text()).toMatch(/25 Aralık 2026.*7 mesaj gönderim kuyruğuna/) // onay cevabı
  fail(new Error())
  await flushPromises()
  expect(p.page.get('.approved').text()).toContain('7 mesaj')
  expect(p.status()).toContain('son hâli yeniden okunamadı')
  expect(p.page.get('.bubble').text()).toBe('Merhaba {{first_name}}, %30')
})

test('onay sürerken ikinci basış istek atmaz, Düzenle ve kutular kapalıdır', async () => {
  const p = await open()
  p.send.mockImplementation(never)
  p.button().trigger('click')
  p.button().trigger('click') // ekran güncellenmeden
  await flushPromises()
  await p.approve()
  expect(p.send).toHaveBeenCalledTimes(1)
  expect(p.button().text()).toBe('Onaylanıyor…')
  await p.click('Düzenle')
  expect(p.page.find('form.edit').exists()).toBe(false)
  for (const channel of ['sms', 'email']) expect(p.page.get<HTMLInputElement>(`#channel-${channel}`).element.disabled).toBe(true)
})

test('engel, düzenleme, kutu kaydı ve çakışma onayı durdurur, neden yazar', async () => {
  expect(await (await open(blocked)).refused()).toContain('nedeni yukarıda')

  const p = await open()
  await p.click('Düzenle')
  expect(await p.refused()).toContain('Metin düzenlenirken')
  await p.page.get('[id="sms.body"]').setValue('Benim')
  p.save.mockImplementation(reply(stale, 409))
  p.read.mockImplementation(reply(newer))
  await p.page.get('form.edit').trigger('submit')
  await flushPromises()
  expect(await p.refused()).toContain('hangi metinle')
  await p.click('Son versiyonu al')
  expect(p.button().text()).toBe('Onayla ve 1.234 mesajı gönder')

  p.save.mockImplementation(never)
  await p.page.get('#channel-sms').setValue(false)
  expect(await p.refused()).toContain('Kanal kaydedilirken')
})

test('approvable false ise engel listesi boş olsa da onaylanamaz', async () => {
  const p = await open(changed((c) => (c.preview!.approvable = false)))
  await p.refused()
  expect(p.page.get('.tag').text()).toBe('Onaylanamaz')
})

test('stale_version: son versiyon görünür, onay yeniden basılınca ona gider', async () => {
  const p = await open()
  p.send.mockImplementation(reply(stale, 409))
  p.read.mockImplementation(reply(newer))
  await p.approve()
  expect(p.send).toHaveBeenCalledTimes(1)
  expect(p.page.get('.bubble').text()).toBe('Yeni Ali')
  expect(p.alert()).toContain('Kontrol edip yeniden onaylayın')
  expect(p.focused()).toBe('Kampanya 1') // ikinci Enter onaylamasın
  expect(p.button().text()).toBe('Onayla ve 1.234 mesajı gönder')
  p.send.mockImplementation(never)
  await p.approve()
  expect(p.send.mock.calls[1][0]).toEqual({ version_id: 5 })
  expect(p.alert()).toBe('')
})

test('audience_changed: iki sayı yazar, kitle yenilenmeden onaylanamaz', async () => {
  const p = await open()
  p.send.mockImplementation(reply(audienceChanged, 409))
  await p.approve()
  const notice = () => p.page.get('section.notice.error').text()
  expect(notice()).toContain('örnekler eski kitleye ait')
  expect(notice()).toContain('Kaydedildiğinde 2 kişiydi, bugün 4 kişi.')
  expect(p.focused()).toBe('blockers')
  expect(await p.refused()).toContain('nedeni yukarıda')

  // Yenileme başarısızsa engel kalır.
  p.save.mockImplementation(reply('{"code":"internal","message":"İşlem tamamlanamadı."}', 500))
  await p.click('Kitleyi yenile')
  expect(p.alert()).toBe('İşlem tamamlanamadı.')
  expect(notice()).toContain('bugün 4 kişi')
  await p.refused()

  let finish!: (r: Response) => void
  p.save.mockImplementation(() => new Promise((resolve) => (finish = resolve)))
  await p.click('Kitleyi yenile')
  const { sms, email } = (JSON.parse(normal) as Campaign).version
  expect(p.save).toHaveBeenLastCalledWith({ base_version_id: 1, sms: { body: sms.body }, email: { subject: email.subject, body: email.body } })
  await p.refused()
  finish(new Response(newer, { status: 201 }))
  await flushPromises()
  expect(p.page.find('section.notice.error').exists()).toBe(false)
  expect(p.status()).toContain('Yeni önizlemeyi kontrol edip onaylayın')
  expect(p.send).toHaveBeenCalledTimes(1)
  expect(p.button().text()).toBe('Onayla ve 1.234 mesajı gönder')
  p.send.mockImplementation(never)
  await p.approve()
  expect(p.send.mock.calls[1][0]).toEqual({ version_id: 5 })
})

test('kitle sayfa açılmadan değiştiyse de yenileme düğmesi vardır, düzenlerken yoktur', async () => {
  const p = await open(blocked)
  expect(p.page.get('section.notice.error').text()).toContain('Kaydedildiğinde 2 kişiydi, bugün 4 kişi.')
  expect(p.page.text()).toContain('Kitleyi yenile')
  await p.click('Düzenle')
  expect(p.page.text()).not.toContain('Kitleyi yenile')
})

test('yenileme sırasında başka versiyon kaydedildiyse o gösterilir', async () => {
  const p = await open(blocked)
  p.save.mockImplementation(reply(stale, 409))
  p.read.mockImplementation(reply(newer))
  await p.click('Kitleyi yenile')
  expect(p.alert()).toBe('Kampanya başka bir yerde değiştirilmiş, son versiyon gösteriliyor.')
  expect(p.page.get('.bubble').text()).toBe('Yeni Ali')
})

test('not_approvable: sunucunun engelleri görünür', async () => {
  const p = await open()
  p.send.mockImplementation(reply(notApprovable, 422))
  await p.approve()
  expect(p.page.get('section.notice.error').text()).toContain('SMS metni 4 kişide 160 karakter sınırını aşıyor')
  expect(p.page.text()).not.toContain('Kitleyi yenile')
  expect(p.focused()).toBe('blockers')
  await p.refused()
})

test('already_approved: onaylanan versiyon gösterilir', async () => {
  const p = await open()
  p.send.mockImplementation(reply(otherApproved, 409))
  p.read.mockImplementation(reply(approvedBy(9)))
  await p.approve()
  expect(p.status()).toContain('başka bir versiyonla onaylanmış')
  expect(p.page.get('.approved').text()).toContain('3 mesaj')
  expect(p.page.find('.approve').exists()).toBe(false)
})

test('cevap gelmezse sonuç kampanyadan okunur', async () => {
  const p = await open()
  const limit = new AbortController()
  const timeout = vi.spyOn(AbortSignal, 'timeout').mockReturnValueOnce(limit.signal)
  p.send.mockImplementation((_, signal) => new Promise((_, reject) => signal.addEventListener('abort', () => reject(signal.reason))))
  await p.approve()
  expect(timeout).toHaveBeenCalledWith(10_000)
  limit.abort() // okununca kampanya hâlâ onaysız
  await flushPromises()
  timeout.mockRestore()
  expect(p.alert()).toContain('henüz onaylanmamış görünüyor')

  p.send.mockImplementation(lost)
  p.read.mockImplementation(lost)
  await p.approve()
  expect(p.send).toHaveBeenCalledTimes(2)
  expect(p.alert()).toContain('onayın yapılıp yapılmadığı bilinmiyor')
  expect(p.page.find('.approved').exists()).toBe(false)

  p.read.mockImplementation(reply(approvedBy(1)))
  await p.approve()
  expect(p.send.mock.calls[2][0]).toEqual({ version_id: 1 })
  expect(p.page.get('.panel').text().match(/onaylandı/gi)).toHaveLength(1)
  expect(p.status()).toBe('')
  expect(p.page.get('.approved').text()).toContain('3 mesaj')
})

test.each([
  ['stale_version', stale, 'daha yeni bir versiyonu var ama okunamadı'],
  ['already_approved', otherApproved, 'başka bir versiyonla onaylanmış ama okunamadı'],
])('%s sonrası kampanya okunamazsa sonuç yine doğru yazar', async (_, answer, want) => {
  const p = await open()
  p.send.mockImplementation(reply(answer, 409))
  p.read.mockImplementation(lost)
  await p.approve()
  expect(p.alert()).toContain(want)
})

test('sunucu hatasında neden yazar, yeniden denenir', async () => {
  const p = await open()
  p.send.mockImplementation(reply('{"code":"internal","message":"İşlem tamamlanamadı."}', 500))
  await p.approve()
  expect(p.alert()).toBe('İşlem tamamlanamadı.')
  await p.approve()
  expect(p.send).toHaveBeenCalledTimes(2)
})

test('engel onay düğmesinin yanındadır; çubuk düzenlerken ve onaydan sonra yapışmaz', async () => {
  const p = await open(blocked)
  const bar = () => p.page.get('.decision')
  expect(bar().find('#blockers').exists() && bar().find('.approve button').exists()).toBe(true)
  expect(p.page.get('.tag').text()).toBe('Onaylanamaz')
  expect(bar().classes()).toContain('stuck')
  await p.click('Düzenle')
  expect(bar().classes()).not.toContain('stuck')
  expect(bar().find('#blockers').exists()).toBe(true) // engel düzenlerken de okunur
  await p.click('Vazgeç')
  expect(bar().classes()).toContain('stuck')

  p.page.unmount()
  const done = await open(approvedAnswer)
  expect(done.page.get('.decision').classes()).not.toContain('stuck')
})

test('duyuru bölgeleri mesajdan önce sayfadadır', async () => {
  const p = await open()
  expect(p.status()).toBe('')
  expect(p.alert()).toBe('')
  const [status, alert] = ['.decision > [role=status]', '.decision [role=alert]'].map((s) => p.page.get(s).element)
  p.send.mockImplementation(reply(otherApproved, 409))
  p.read.mockImplementation(reply(approvedBy(9)))
  await p.approve()
  expect(p.page.get('.decision > [role=status]').element).toBe(status) // aynı öğe, yoksa duyurulmaz
  expect(p.page.get('.decision [role=alert]').element).toBe(alert)
})
