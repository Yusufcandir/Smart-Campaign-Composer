export interface Example {
  brief: string
  unsupported: boolean // desteklenmeyen istek içerir, bilerek hata verir
}

export interface Config {
  model: string // mock LLM çalışıyorsa "mock"
  examples: Example[]
}

// getConfig cevap beklenen biçimde değilse de hata verir; yoksa mock uyarısı sessizce kaybolurdu.
export async function getConfig(): Promise<Config> {
  const response = await fetch('/api/config', { signal: AbortSignal.timeout(5000) })
  if (!response.ok) throw new Error(`HTTP ${response.status}`)
  const config: Config = await response.json()
  if (!config.model) throw new Error('model yok')
  return config
}

export interface Texts {
  sms: string
  email_subject: string
  email_body: string
}

export interface Audience {
  description: string
  everyone: boolean // koşul yok, bütün kullanıcılar
  recipients: number
  sms_recipients?: number // onaylanmış kampanyada bilinmez
  email_recipients?: number
  warnings: string[]
}

export interface Content extends Texts {
  campaign_id: number
  warnings: string[]
}

export type GenerateEvent =
  | { name: 'start'; data: { model: string } }
  | { name: 'segment'; data: Audience }
  | { name: 'text'; data: { field: keyof Texts; text: string } }
  | { name: 'reset'; data: { reason: string; note: string } }
  | { name: 'content'; data: Content }
  | { name: 'error'; data: { message: string } }

interface Length {
  max_length: number
  over_limit: number // sınırı aşan kişi
}

// En uzun hâl: isim dışındaki karakterler + değişken sayısı * longest_name.
export interface Limit {
  limit: number
  longest_name: number
}

export interface Preview {
  current: boolean // kitle versiyon kaydedildiğinden beri aynı
  approvable: boolean
  everyone: boolean
  recipients: number
  messages: number
  sms: (Length & { recipients: number; fallback: number; max_parts: number; total_parts: number }) | null // kanal kapalıysa null
  email: { recipients: number; fallback: number; subject: Length; body: Length } | null
  limits: Record<keyof Texts, Limit>
  examples: { channel: 'sms' | 'email'; kind: 'first' | 'longest' | 'fallback'; subject?: string; body: string }[]
  warnings: string[]
  blockers: string[]
}

export interface Approval {
  version_id: number
  approved_at: string
  messages: number // kuyruğa yazılan
}

export interface Campaign {
  brief: string
  approved: Approval | null
  version: {
    id: number
    audience: string
    recipients: number // kaydedildiği andaki kişi sayısı
    sms: { enabled: boolean; body: string }
    email: { enabled: boolean; subject: string; body: string }
  }
  preview: Preview | null // onaylandıysa null
}

// getCampaign kampanyayı veya gösterilecek hatayı döner. retry false ise yeniden denemek sonucu değiştirmez.
export async function getCampaign(id: string): Promise<{ campaign: Campaign } | { error: string; retry: boolean }> {
  if (!/^\d+$/.test(id)) return { error: 'Adresteki kampanya numarası geçersiz. Numara yalnızca rakamlardan oluşur.', retry: false }
  try {
    const response = await fetch(`/api/campaigns/${id}`, { signal: AbortSignal.timeout(10_000) })
    if (response.status === 404) return { error: 'Bu numarayla bir kampanya yok. Silinmiş olabilir veya adres yanlıştır.', retry: false }
    if (!response.ok) return { error: `Sunucuda bir hata oluştu (HTTP ${response.status}), kampanya okunamadı.`, retry: true }
    const campaign: Campaign = await response.json()
    if (!campaign.version) throw new Error('version yok')
    return { campaign }
  } catch (error) {
    if ((error as Error).name === 'TimeoutError') return { error: 'Sunucu 10 saniye içinde cevap vermedi.', retry: true }
    return { error: 'Sunucudan cevap alınamadı. Uygulamanın açık olduğunu kontrol edin.', retry: true }
  }
}

export interface ListedCampaign {
  id: number
  brief: string
  status: 'draft' | 'queued' | 'sending' | 'finished'
  problems: number // başarısız, belirsiz ve izni geri çekilen mesaj
}

// getCampaigns en yeni 20 kampanyayı, before verilirse ondan eski 20 kampanyayı yeniden eskiye döner.
// more daha eskisi olduğunu söyler. Okunamazsa undefined döner.
export async function getCampaigns(before?: number): Promise<{ campaigns: ListedCampaign[]; more: boolean } | undefined> {
  try {
    const response = await fetch(before ? `/api/campaigns?before=${before}` : '/api/campaigns', { signal: AbortSignal.timeout(5000) })
    const page = await response.json()
    if (response.ok && page.campaigns) return page
  } catch {}
}

// ChannelStatus kampanyanın bir kanaldaki mesajlarıdır; yedi sayının toplamı total'dir.
export interface ChannelStatus {
  channel: 'sms' | 'email'
  total: number
  waiting: number // hiç alınmadı
  sending: number // yolda
  retrying: number
  sent: number
  failed: number
  uncertain: number // gitmiş olabilir
  skipped: number // izin geri çekildi
  paused_seconds: number | null // kanal durmuyorsa null
  next_retry_seconds: number | null // sırası geldiyse 0
}

export interface SendingStatus {
  finished: boolean
  channels: ChannelStatus[] // yalnızca mesajı olan kanallar
}

// getStatus cevap 5 saniye içinde gelmezse, hatalıysa veya signal keserse undefined döner.
export async function getStatus(id: string, signal: AbortSignal): Promise<SendingStatus | undefined> {
  try {
    const response = await fetch(`/api/campaigns/${id}/status`, { signal: AbortSignal.any([signal, AbortSignal.timeout(5000)]) })
    if (!response.ok) return
    const status: SendingStatus = await response.json()
    if (status.channels) return status
  } catch {}
}

// Edit kaydedilecek metinlerdir; null kanalı kapatır.
export interface Edit {
  sms: { body: string } | null
  email: { subject: string; body: string } | null
}

export interface RequestError {
  code: string // sunucunun kodu; "unknown" ise cevap gelmedi, isteğin yapılıp yapılmadığı bilinmiyor
  message: string
  fields?: Record<string, string> // "sms.body" gibi alan ve sorunu
  recipients?: number // audience_changed: bugünkü kişi sayısı
  blockers?: string[] // not_approvable: onayı engelleyen nedenler
}

const unanswered: RequestError = { code: 'unknown', message: 'Sunucudan cevap gelmedi.' }

async function refused(response: Response): Promise<RequestError> {
  const error = await response.json().catch(() => null) // 403 JSON değildir
  return error?.code ? error : { code: 'http', message: `Sunucu isteği kabul etmedi (HTTP ${response.status}).` }
}

// post cevabı döner. key başarılı cevapta mutlaka bulunan alandır; yoksa cevap gelmemiş sayılır.
async function post<T extends object>(url: string, body: object, key: keyof T & string): Promise<T | RequestError> {
  try {
    const response = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
      signal: AbortSignal.timeout(10_000),
    })
    if (!response.ok) return await refused(response)
    const answer: T = await response.json()
    if (!answer[key]) throw new Error(`${key} yok`)
    return answer
  } catch {
    return unanswered
  }
}

// deleteCampaign version son versiyonsa kampanyayı siler. Silindiyse undefined, silinmediyse nedenini döner.
export async function deleteCampaign(id: string, version: number): Promise<RequestError | undefined> {
  try {
    const response = await fetch(`/api/campaigns/${id}?version_id=${version}`, { method: 'DELETE', signal: AbortSignal.timeout(10_000) })
    if (!response.ok) return await refused(response)
  } catch {
    return unanswered
  }
}

export const saveVersion = (id: string, base: number, edit: Edit) =>
  post<Campaign>(`/api/campaigns/${id}/versions`, { base_version_id: base, ...edit }, 'version')

export const approveVersion = (id: string, version: number) =>
  post<Approval>(`/api/campaigns/${id}/approve`, { version_id: version }, 'approved_at')

// Sunucunun olay göndermeden geçirebileceği en uzun süre 75 saniyedir (internal/generate/generate.go).
const maxSilence = 90_000

// generate olayları sırayla bildirir. content geldiyse null, gelmediyse gösterilecek hatayı döner.
export async function generate(brief: string, onEvent: (event: GenerateEvent) => void): Promise<string | null> {
  const silence = new AbortController()
  let timer = 0
  const wait = () => {
    clearTimeout(timer)
    timer = window.setTimeout(() => silence.abort(), maxSilence)
  }
  wait()
  try {
    const response = await fetch('/api/generate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ brief }),
      signal: silence.signal,
    })
    if (!response.ok) {
      const answer = await response.json().catch(() => null) // 403 ve proxy hataları JSON değildir
      return answer?.message ?? `Sunucu isteği kabul etmedi (HTTP ${response.status}).`
    }
    const reader = response.body!.getReader()
    const decoder = new TextDecoder()
    let rest = '' // henüz tamamlanmamış olay
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      const events = (rest + decoder.decode(value, { stream: true })).split('\n\n')
      rest = events.pop()!
      for (const text of events) {
        wait()
        const [, name, data] = /^event: (\w+)\ndata: (.*)$/s.exec(text)!
        const event = { name, data: JSON.parse(data) } as GenerateEvent
        if (event.name === 'error') return event.data.message
        onEvent(event)
        if (event.name === 'content') return null
      }
    }
  } catch {
    if (silence.signal.aborted) return `Sunucu ${maxSilence / 1000} saniyedir cevap vermiyor, beklemekten vazgeçildi. Yeniden deneyin.`
  } finally {
    clearTimeout(timer)
  }
  return 'Sunucuyla bağlantı kesildi. Uygulamanın açık olduğunu kontrol edip yeniden deneyin.'
}
