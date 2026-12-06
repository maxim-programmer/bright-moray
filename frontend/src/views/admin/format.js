// Подписи для админ-панели. Чистые функции — проверяются тестами (format.test.js).

// Подписи полей в событиях «изменено»: как значение показать человеку
const MONEY = (v) => money(v)
const FIELDS = {
  title: { label: 'Название', value: (v) => quote(v) },
  description: { label: 'Описание', changedOnly: true },
  image: { label: 'Главное фото', text: 'заменено' },
  category: { label: 'Категория', value: (v, names) => names.category(v) },
  subcategory: { label: 'Подкатегория', value: (v, names) => names.subcategory(v) },
  startPrice: { label: 'Стартовая цена', value: MONEY },
  step: { label: 'Шаг ставки', value: MONEY },
  minBidStep: { label: 'Минимальный шаг', value: MONEY },
  durationSec: { label: 'Длительность', value: (v) => duration(v) },
  minDurationMinutes: { label: 'Минимальная длительность', value: (v) => duration(v * 60) },
  maxDurationMinutes: { label: 'Максимальная длительность', value: (v) => duration(v * 60) },
  defaultDurationMinutes: { label: 'Длительность по умолчанию', value: (v) => duration(v * 60) },
  antiSnipeWindowSec: { label: 'Окно продления', value: (v) => (v ? duration(v) : 'выключено') },
  antiSnipeExtendSec: { label: 'Продление', value: (v) => (v ? duration(v) : 'выключено') },
  moderationMinAuctions: { label: 'Порог модерации новичков, аукционов', value: offOrNumber },
  moderationLotsPerHour: { label: 'Порог модерации, лотов за час', value: offOrNumber },
  ratingStart: { label: 'Стартовый рейтинг', value: String },
  ratingDealReward: { label: 'Начисление за сделку', value: String },
  ratingDealPenalty: { label: 'Списание за сорванную сделку', value: String },
  ratingComplaintPenalty: { label: 'Списание за жалобу', value: String },
  ratingFreezeBelow: { label: 'Автозаморозка ниже', value: String }
}

// Решение о модерации нового лота (поле moderation события lot.created)
const MODERATION_LABELS = {
  new_user: 'на модерацию: у автора мало завершённых аукционов',
  burst: 'на модерацию: много лотов за час',
  admin: 'без модерации: лот администратора',
  trusted: 'без модерации'
}

const LOT_STATUSES = {
  pending: 'на модерации',
  approved: 'одобрен, ждёт начала',
  rejected: 'отклонён',
  active: 'идёт аукцион',
  finished: 'завершён',
  cancelled: 'отменён'
}

// Решение по жалобе на чат и что именно прочитал администратор
const REPORT_DECISIONS = {
  resolved: 'нарушение подтверждено',
  dismissed: 'жалоба отклонена'
}
const CHAT_READ_SCOPES = {
  evidence: 'прочитаны прикреплённые сообщения',
  dialog: 'прочитана переписка до жалобы'
}

// Жалобы на участников торгов (совпадает с COMPLAINT_TYPES в complaints.js)
const COMPLAINT_TYPES = {
  no_contact: 'не вышел на связь',
  suspicious_bids: 'подозрительные ставки',
  prohibited_item: 'запрещённый товар',
  other: 'прочее'
}
const COMPLAINT_DECISIONS = { accepted: 'принята', rejected: 'отклонена' }
const SANCTIONS = { freeze: 'заморозка', block: 'блокировка' }
const DEAL_SIDES = { seller: 'продавец', buyer: 'победитель' }

const RATING_KINDS = {
  deal_completed: 'сделка состоялась',
  deal_failed: 'сорванная сделка',
  complaint: 'подтверждённая жалоба',
  admin: 'вручную'
}

const money = (n) => (n == null || n === '' ? '—' : Number(n).toLocaleString('ru-RU') + ' ₽')
const when = (ms) =>
  new Date(ms).toLocaleString('ru-RU', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' })
const signed = (n) => (n > 0 ? '+' + n : n < 0 ? '−' + Math.abs(n) : '0')

function offOrNumber(v) {
  return Number(v) === 0 ? 'выключено' : String(v)
}

// Строка в кавычках, длинная — с многоточием
function quote(v) {
  if (v == null || v === '') return '—'
  const s = String(v)
  return '«' + (s.length > 60 ? s.slice(0, 57) + '…' : s) + '»'
}

// Секунды → «2 д 3 ч», «45 мин», «30 с»
export function duration(sec) {
  const n = Math.round(Number(sec))
  if (!Number.isFinite(n) || n <= 0) return '0 с'
  const d = Math.floor(n / 86400)
  const h = Math.floor((n % 86400) / 3600)
  const m = Math.floor((n % 3600) / 60)
  const s = n % 60
  const parts = []
  if (d) parts.push(d + ' д')
  if (h) parts.push(h + ' ч')
  if (m) parts.push(m + ' мин')
  if (s && !d) parts.push(s + ' с')
  return parts.join(' ')
}

// Названия категорий и подкатегорий по их id. Справочник передаёт страница (см. eventNames в store.js);
// без него показываем сам id.
const plainNames = { category: (id) => String(id), subcategory: (id) => String(id) }

// Одно изменённое поле: «Название: «Старое» → «Новое»»
function changeLine(key, change, names) {
  const f = FIELDS[key]
  // фото при правке автором: сколько добавлено и удалено, без адресов файлов
  if (key === 'images' && change && typeof change === 'object' && !('from' in change)) {
    return imagesText(change)
  }
  if (!f) return null // неизвестное поле не показываем сырыми данными
  if (f.text) return `${f.label}: ${f.text}`
  if (f.changedOnly) return `${f.label} изменено`
  const v = (x) => (x == null || x === '' ? '—' : f.value(x, names))
  return `${f.label}: ${v(change?.from)} → ${v(change?.to)}`
}

function changeLines(changes, names) {
  return Object.entries(changes || {})
    .map(([key, change]) => changeLine(key, change, names))
    .filter(Boolean)
}

function imagesText(d) {
  const delta = [d.added ? `добавлено ${d.added}` : '', d.removed ? `удалено ${d.removed}` : ''].filter(Boolean).join(', ')
  return `Фото: ${delta || 'изменён порядок'}, всего ${d.total ?? 0}`
}

function untilText(until) {
  return until ? `до ${when(until)}` : 'бессрочно, до решения администратора'
}

// Подробности события журнала — строки обычным текстом, по одной мысли на строку.
// names — { category(id), subcategory(id) } для подписей категорий в изменениях лота.
export function eventDetails(e, names = plainNames) {
  const d = e.details || {}
  const title = d.title ? quote(d.title) : ''
  const reason = d.reason ? `Причина: ${d.reason}` : ''
  const lines = []
  const add = (...items) => lines.push(...items)
  switch (e.type) {
    case 'user.registered':
      add(d.username ? `Никнейм ${d.username}` : '', d.name ? `Имя: ${d.name}` : '')
      break
    case 'user.login':
      add(d.ip ? `IP ${d.ip}` : '')
      break
    case 'user.blocked':
      add(reason)
      break
    case 'user.frozen':
      if (d.auto) {
        add(`Автоматически: рейтинг ${d.rating} ниже порога ${d.threshold}`)
      } else {
        add(`Срок: ${untilText(d.until)}`, reason)
      }
      break
    case 'user.unfrozen':
      add(d.expired ? 'Срок заморозки истёк' : 'Снята администратором')
      break
    case 'user.freeze_term':
      add(`Новый срок: ${untilText(d.until)}`, reason)
      break
    case 'user.password_reset':
      add(
        d.ip ? `IP ${d.ip}` : '',
        d.sessionsRevoked != null ? `Завершено сессий: ${d.sessionsRevoked}` : '',
        d.remainingCodes != null ? `Осталось кодов: ${d.remainingCodes}` : ''
      )
      break
    case 'user.recovery_codes':
      add(d.count ? `Выпущено кодов: ${d.count}` : '')
      break
    case 'user.rating_changed':
      add(
        `Рейтинг ${d.from} → ${d.to} (${signed(d.delta)})`,
        RATING_KINDS[d.kind] && d.kind !== 'admin' && !d.reason ? RATING_KINDS[d.kind] : '',
        d.reason ? `Причина: ${d.reason}` : ''
      )
      break
    case 'deal.confirmed':
      add(title, DEAL_SIDES[d.role] ? `Подтвердил ${DEAL_SIDES[d.role]}` : '')
      break
    case 'deal.completed':
      add(title, d.price != null ? `Цена ${money(d.price)}` : '', d.auto ? 'Засчитана автоматически: вторая сторона не ответила' : 'Подтвердили обе стороны')
      break
    case 'deal.failed':
      add(title, d.complaintId ? `По жалобе №${d.complaintId}` : '')
      break
    case 'lot.created':
      add(
        title,
        d.startPrice != null ? `Старт ${money(d.startPrice)}, шаг ${money(d.step)}` : '',
        d.durationSec ? `Длительность ${duration(d.durationSec)}` : '',
        d.images ? `Фото: ${d.images}` : '',
        MODERATION_LABELS[d.moderation] ? capitalize(MODERATION_LABELS[d.moderation]) : ''
      )
      break
    case 'lot.updated':
      add(title, ...changeLines(d.changes, names))
      if (d.status === 'pending' && d.previousStatus && d.previousStatus !== 'pending') add('Лот вернулся на модерацию')
      break
    case 'lot.images_changed':
      add(title, imagesText(d), d.status === 'pending' ? 'Лот вернулся на модерацию' : '')
      break
    case 'lot.approved':
      add(
        title,
        d.auto ? 'Опубликован автоматически' : '',
        d.immediate ? 'Аукцион начался сразу' : d.startsAt ? `Начало ${when(d.startsAt)}` : ''
      )
      break
    case 'lot.rejected':
    case 'lot.cancelled':
      add(title, reason)
      break
    case 'lot.unpublished':
      add(title, LOT_STATUSES[d.previousStatus] ? `Был: ${LOT_STATUSES[d.previousStatus]}` : '', reason)
      break
    case 'lot.deleted':
      add(title, LOT_STATUSES[d.status] ? `Был: ${LOT_STATUSES[d.status]}` : '', d.bids ? `Ставок: ${d.bids}` : '', reason)
      break
    case 'bid.placed':
      add(`Ставка ${money(d.amount)}`, d.extended ? 'Аукцион продлён' : '')
      break
    case 'bid.removed':
      add(
        title,
        `Удалена ставка ${money(d.amount)}`,
        d.newFinalPrice != null ? `Новая итоговая цена ${money(d.newFinalPrice)}` : '',
        reason
      )
      break
    case 'auction.started':
      add(title, d.endsAt ? `Окончание ${when(d.endsAt)}` : '', d.scheduled ? 'По расписанию' : '')
      break
    case 'auction.finished':
    case 'auction.force_finished':
      add(
        title,
        d.finalPrice != null ? `Итоговая цена ${money(d.finalPrice)}` : 'Без ставок',
        d.bids ? `Ставок: ${d.bids}` : '',
        e.type === 'auction.force_finished' ? reason : ''
      )
      break
    case 'auction.cancelled':
      add(title, d.bids ? `Ставок: ${d.bids}` : '', reason)
      break
    case 'auction.annulled':
    case 'auction.dispute_resolved':
      add(title, d.finalPrice != null ? `Итоговая цена ${money(d.finalPrice)}` : '', reason)
      break
    case 'settings.updated':
      add(...changeLines(d.changes, names))
      break
    case 'chat.report_created':
      add(`Жалоба №${d.reportId}`, d.dialogId ? `Диалог №${d.dialogId}` : '', `Прикреплено сообщений: ${d.attached ?? 0}`)
      break
    case 'chat.report_resolved':
      add(`Жалоба №${d.reportId}`, capitalize(REPORT_DECISIONS[d.status] || ''), d.resolution ? `Решение: ${d.resolution}` : '')
      break
    case 'chat.admin_read':
      add(
        `Жалоба №${d.reportId}`,
        capitalize(CHAT_READ_SCOPES[d.scope] || ''),
        `Сообщений: ${d.messages ?? 0}`,
        d.before ? `Раньше сообщения №${d.before}` : ''
      )
      break
    case 'complaint.created':
      add(
        `Жалоба №${d.complaintId}`,
        capitalize(COMPLAINT_TYPES[d.type] || ''),
        d.images ? `Скриншотов: ${d.images}` : '',
        d.messages ? `Сообщений из чата: ${d.messages}` : ''
      )
      break
    case 'complaint.resolved':
      add(
        `Жалоба №${d.complaintId}`,
        [capitalize(COMPLAINT_TYPES[d.type] || ''), COMPLAINT_DECISIONS[d.decision]].filter(Boolean).join(': '),
        d.ratingDelta ? `Рейтинг ${signed(d.ratingDelta)}` : '',
        SANCTIONS[d.sanction] ? `Санкция: ${SANCTIONS[d.sanction]}` : '',
        d.comment ? `Комментарий: ${d.comment}` : ''
      )
      break
    case 'category.created':
    case 'category.updated':
    case 'category.deleted':
    case 'subcategory.created':
    case 'subcategory.updated':
    case 'subcategory.deleted':
    case 'dorm.created':
    case 'dorm.updated':
    case 'dorm.deleted':
      add(d.name ? quote(d.name) : '')
      break
    case 'admin.cli_created':
      add(d.username ? `Никнейм ${d.username}` : '', d.name ? `Имя: ${d.name}` : '')
      break
    case 'admin.cli_promoted':
      add(d.username ? `Никнейм ${d.username}` : '', d.unblocked ? 'Блокировка снята' : '')
      break
    case 'admin.cli_demoted':
    case 'admin.cli_deleted':
      add(d.username ? `Никнейм ${d.username}` : '')
      break
    default:
      // новый тип, о котором интерфейс ещё не знает: показываем только понятные общие поля
      add(title, d.amount != null ? `Сумма ${money(d.amount)}` : '', reason)
  }
  return lines.filter(Boolean)
}

function capitalize(s) {
  return s ? s[0].toUpperCase() + s.slice(1) : ''
}

// Подробности одной строкой (для мест, где нужна строка)
export function describeEvent(e, names) {
  return eventDetails(e, names).join(' · ')
}

// Дата YYYY-MM-DD из поля <input type="date"> → начало этого дня по местному времени (мс)
export function dayStart(value) {
  if (!value) return undefined
  const [y, m, d] = value.split('-').map(Number)
  const t = new Date(y, m - 1, d).getTime()
  return Number.isFinite(t) ? t : undefined
}

// Конец выбранного дня (начало следующего): верхняя граница периода не включается
export function dayEnd(value) {
  if (!value) return undefined
  const [y, m, d] = value.split('-').map(Number)
  const t = new Date(y, m - 1, d + 1).getTime()
  return Number.isFinite(t) ? t : undefined
}

// Значение <input type="datetime-local"> → мс (по местному времени); пусто — undefined
export function localDateTime(value) {
  if (!value) return undefined
  const t = new Date(value).getTime()
  return Number.isFinite(t) ? t : undefined
}

// Среднее с одним знаком после запятой: 2.5 → «2,5»
export function formatAvg(n) {
  return (Math.round(Number(n) * 10) / 10).toLocaleString('ru-RU')
}

// Минуты → «1 сутки», «2 ч», «45 мин» для подсказок в настройках
export function minutesText(min) {
  if (min % 1440 === 0) return `${min / 1440} сут.`
  if (min % 60 === 0) return `${min / 60} ч`
  return `${min} мин`
}
