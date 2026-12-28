import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import App from './App.vue'
import type { Campaign } from './api'
import approved from './testdata/campaign-approved.json?raw'
import blocked from './testdata/campaign-blocked.json?raw'
import normal from './testdata/campaign.json?raw'
import config from './testdata/config.json?raw'
import realStream from './testdata/generate.sse?raw'

enableAutoUnmount(afterEach)
const reply = (body: string | null, status = 200) => async () => new Response(body, { status })
const lost = () => Promise.reject(new DOMException('', 'TimeoutError'))
const missing = reply('{"code":"not_found","message":"Kampanya bulunamadı."}', 404)
const stale = reply('{"code":"stale_version","message":"Kampanyanın daha yeni bir versiyonu var."}', 409)
const alreadyApproved = reply('{"code":"already_approved","message":"Onaylanmış kampanya silinemez."}', 409)

// shown ekrandaki, newer başka sekmede kaydedilen versiyondur.
const shown = (JSON.parse(normal) as Campaign).version.id
const newer = (() => {
  const c: Campaign = JSON.parse(normal)
  c.version.id = shown + 4
  c.preview!.examples[0].body = 'Yeni Ali'
  return JSON.stringify(c)
})()

let ask: ReturnType<typeof vi.fn>
beforeEach(() => {
  sessionStorage.clear()
  ask = vi.fn(() => true)
  vi.stubGlobal('confirm', ask)
})

async function open(first = normal, path = '/campaigns/1') {
  history.replaceState(null, '', path)
  const read = vi.fn<() => Promise<Response>>(reply(first))
  const remove = vi.fn<(url: string) => Promise<Response>>(reply(null, 204))
  const write = vi.fn<() => Promise<Response>>(missing) // kayıt ve onay
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
    if (url === '/api/config') return new Response(config)
    if (url === '/api/campaigns') return new Response('{"campaigns":[]}')
    if (url === '/api/generate') return new Response(realStream)
    if (url.endsWith('/status')) return new Promise<Response>(() => {})
    if (init.method === 'POST') return write()
    if (init.method !== 'DELETE') return read()
    return remove(url)
  })
  const page = mount(App, { attachTo: document.body })
  await flushPromises()
  const button = (text: string) => page.findAll('.columns button').find((b) => b.text() === text)
  return {
    page,
    read,
    remove,
    write,
    button,
    click: async (text: string) => {
      await button(text)!.trigger('click')
      await flushPromises()
    },
    left: () => page.get('.columns').text(),
    alert: () => page.get('.decision [role=alert]').text(),
    // gone silinmiş kampanyanın ekranıdır: neden ve çıkış yazar, basılacak düğme kalmaz.
    gone: () => {
      expect(page.get('.head [role=alert]').text()).toMatch(/silinmiş.*mesaj gönderilmedi.*Brief'e dön/)
      expect(page.findAll('.columns button')).toHaveLength(0)
      expect(page.find('.columns :is(.result, .panel, .tag)').exists()).toBe(false)
      expect(document.activeElement?.tagName).toBe('H2')
      expect(document.activeElement?.getAttribute('aria-describedby')).toBeNull()
    },
  }
}

test('silmeden önce sorar, silince brief sayfasına döner', async () => {
  const p = await open()
  ask.mockReturnValueOnce(false)
  await p.click('Kampanyayı sil')
  expect(ask).toHaveBeenCalledExactlyOnceWith(expect.stringMatching(/Kampanya 1 .*geri alınamaz/))
  expect(p.remove).not.toHaveBeenCalled()
  expect(location.pathname).toBe('/campaigns/1')

  await p.click('Kampanyayı sil')
  expect(p.remove).toHaveBeenCalledExactlyOnceWith(`/api/campaigns/1?version_id=${shown}`)
  expect(location.pathname).toBe('/')
  expect(p.page.get('form').isVisible()).toBe(true)
  expect(document.activeElement?.id).toBe('brief')
})

test('düğme yalnızca onay beklerken vardır', async () => {
  let p = await open(blocked) // onaylanamayan taslak da silinebilir
  expect(p.button('Kampanyayı sil')).toBeDefined()
  p.page.unmount()
  p = await open(approved)
  expect(p.button('Kampanyayı sil')).toBeUndefined()
  p.page.unmount()
  p = await open()
  await p.click('Düzenle')
  expect(p.button('Kampanyayı sil')).toBeUndefined()
})

test('silinirken ikinci basış istek atmaz, onay ve düzenleme kapalıdır', async () => {
  const p = await open()
  p.remove.mockImplementation(() => new Promise(() => {}))
  await p.click('Kampanyayı sil')
  await p.click('Siliniyor…')
  await p.click('Düzenle')
  await p.click('Onayla ve gönder')
  expect(ask).toHaveBeenCalledTimes(1)
  expect(p.remove).toHaveBeenCalledTimes(1)
  expect(p.write).not.toHaveBeenCalled()
  expect(p.page.find('form.edit').exists()).toBe(false)
  expect(p.page.get('#approve-note').text()).toContain('silinirken')
  expect(p.page.get<HTMLInputElement>('#channel-sms').element.disabled).toBe(true)
})

test('onay sürerken silinemez', async () => {
  const p = await open()
  p.write.mockImplementation(() => new Promise(() => {}))
  await p.page.get('.approve button').trigger('click')
  await p.click('Kampanyayı sil')
  expect(ask).not.toHaveBeenCalled()
})

test('bu sırada onaylandıysa silinmediği yazar, onaylanan versiyon görünür', async () => {
  const p = await open()
  p.remove.mockImplementation(alreadyApproved)
  p.read.mockImplementation(reply(approved))
  await p.click('Kampanyayı sil')
  expect(p.page.get('.decision > [role=status]').text()).toMatch(/bu sırada onaylanmış, silinmedi.*gönderim durumu/)
  expect(p.page.find('.approved').exists()).toBe(true)
  expect(p.button('Kampanyayı sil')).toBeUndefined()
  expect(document.activeElement?.id).toBe('approved')
})

test('başka yerde değiştirildiyse silinmez, son versiyon görünür ve ancak yeniden basılınca silinir', async () => {
  for (const answer of [stale, lost]) { // cevap gelmese de okunan kampanya aynı şeyi gösterir
    const p = await open()
    p.remove.mockImplementationOnce(answer)
    p.read.mockImplementation(reply(newer))
    await p.click('Kampanyayı sil')
    expect(p.alert()).toMatch(/değiştirilmiş, silinmedi.*Son versiyon gösteriliyor/)
    expect(p.page.get('.bubble').text()).toBe('Yeni Ali')
    expect(document.activeElement?.tagName).toBe('H2')
    expect(p.remove).toHaveBeenCalledTimes(1)
    await p.click('Kampanyayı sil')
    expect(p.remove).toHaveBeenLastCalledWith(`/api/campaigns/1?version_id=${shown + 4}`)
    expect(location.pathname).toBe('/')
    p.page.unmount()
  }
})

test('değiştirilen kampanya okunamazsa silinmediği, artık yoksa silindiği yazar', async () => {
  const p = await open()
  p.remove.mockImplementation(stale)
  p.read.mockImplementation(lost)
  await p.click('Kampanyayı sil')
  expect(p.alert()).toMatch(/değiştirilmiş, silinmedi.*sayfayı yenileyin/)
  p.read.mockImplementation(missing)
  await p.click('Kampanyayı sil')
  p.gone()
})

test('onaylanmış kampanya okunamazsa da silinmediği ve ne yapılacağı yazar', async () => {
  const p = await open()
  p.remove.mockImplementation(alreadyApproved)
  p.read.mockImplementation(lost)
  await p.click('Kampanyayı sil')
  expect(p.alert()).toMatch(/onaylanmış, silinmedi.*sayfayı yenileyin/)
})

test('başka sekmede silindiyse silme, onay ve kanal kutusu bunu söyler', async () => {
  for (const act of ['sil', 'onayla', 'kutu']) {
    const p = await open()
    p.remove.mockImplementation(missing)
    if (act === 'sil') await p.click('Kampanyayı sil')
    else if (act === 'onayla') await p.page.get('.approve button').trigger('click')
    else await p.page.get('#channel-sms').setValue(false)
    await flushPromises()
    p.gone()
    p.page.unmount()
  }
})

test('düzenlerken başka yerde silindiyse yazılan metin ekranda kalır', async () => {
  const p = await open()
  await p.click('Düzenle')
  await p.page.get('[id="sms.body"]').setValue('Benim metnim')
  const deleted = async () => {
    await p.page.get('form.edit').trigger('submit')
    await flushPromises()
    expect(p.page.get('.edit [role=alert]').text()).toMatch(/silinmiş, değişikliğiniz kaydedilemedi.*kopyalayın/)
    expect(p.page.get<HTMLTextAreaElement>('[id="sms.body"]').element.value).toBe('Benim metnim')
  }
  await deleted()
  p.write.mockImplementation(lost) // kaydın cevabı gelmedi, kampanya okununca yok
  p.read.mockImplementation(missing)
  await deleted()
})

test('onayın cevabı gelmez ve kampanya yoksa silindiği yazar', async () => {
  const p = await open()
  p.write.mockImplementation(lost)
  p.read.mockImplementation(missing)
  await p.page.get('.approve button').trigger('click')
  await flushPromises()
  p.gone()
})

test('silmenin cevabı gelmezse sonuç kampanyadan okunur', async () => {
  const p = await open()
  p.remove.mockImplementation(lost)
  await p.click('Kampanyayı sil')
  expect(p.alert()).toContain('henüz silinmemiş görünüyor. Yeniden deneyin')
  p.read.mockImplementation(lost)
  await p.click('Kampanyayı sil')
  expect(p.alert()).toContain('silinip silinmediği bilinmiyor')
  expect(p.remove).toHaveBeenCalledTimes(2) // kendiliğinden yeniden gönderilmez
  p.read.mockImplementation(missing)
  await p.click('Kampanyayı sil')
  expect(location.pathname).toBe('/')
})

test('sunucu hatasında kampanya durur, neden yazar', async () => {
  const p = await open()
  p.remove.mockImplementation(reply('{"code":"internal","message":"İşlem tamamlanamadı. Yeniden deneyin."}', 500))
  await p.click('Kampanyayı sil')
  expect(p.alert()).toBe('Kampanya silinmedi. İşlem tamamlanamadı. Yeniden deneyin.')
  expect(p.button('Kampanyayı sil')?.attributes('aria-disabled')).toBe('false')
  expect(p.page.get('.bubble').text()).toBe('Merhaba Ali, %30')
})

test('üretilen kampanya silinince geri düğmesi eski metni göstermez', async () => {
  const p = await open(normal, '/')
  await p.page.get('textarea').setValue('Geri çağır')
  await p.page.get('form').trigger('submit')
  await flushPromises()
  expect(location.pathname).toBe('/campaigns/7')
  p.read.mockImplementation(missing)
  history.replaceState(null, '', '/')
  dispatchEvent(new PopStateEvent('popstate'))
  await flushPromises()
  history.replaceState(null, '', '/campaigns/7')
  dispatchEvent(new PopStateEvent('popstate'))
  await flushPromises()
  p.gone()
})
