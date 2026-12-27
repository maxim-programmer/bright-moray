// Чистые функции чата (без Vue и сети) — проверяются тестами (chatUtil.test.js).

export const MAX_MESSAGE_LENGTH = 1000 // как на сервере (model.ChatMaxBodyRunes), считаем символы

// Длина в символах (а не в UTF-16 единицах): эмодзи считается за один символ, как на сервере
export function charCount(text) {
  return [...String(text || '')].length
}

// Шаблон первого сообщения после аукциона. role — кто собеседник: «Победитель» или «Продавец»
export function auctionDraft(role, title, price) {
  return role === 'Победитель'
    ? `Здравствуйте! Вы победили в аукционе «${title}», итоговая цена ${price}. Когда и где вам удобно забрать лот?`
    : `Здравствуйте! Я победитель аукциона «${title}», итоговая цена ${price}. Когда и где можно забрать лот?`
}

// Как сервер нормализует текст (переводы строк, управляющие символы, пробелы по краям) — для проверки
// до отправки. Сервер проверяет сам, здесь только чтобы не слать заведомо пустое или длинное.
export function normalizeBody(text) {
  return String(text || '')
    .replace(/\r\n/g, '\n')
    // eslint-disable-next-line no-control-regex
    .replace(/[\u0000-\u0008\u000b-\u001f\u007f]/g, '')
    .trim()
}

// Текст до отправки: '' — всё в порядке, иначе текст ошибки
export function validateBody(text) {
  const body = normalizeBody(text)
  if (!body) return 'Сообщение не может быть пустым'
  if (charCount(body) > MAX_MESSAGE_LENGTH) return `Сообщение не длиннее ${MAX_MESSAGE_LENGTH} символов`
  return ''
}

// Объединяет сообщения по id (новые версии заменяют старые) и сортирует от старых к новым
export function mergeMessages(current, incoming) {
  const byId = new Map()
  for (const m of current || []) byId.set(m.id, m)
  for (const m of incoming || []) byId.set(m.id, m)
  return [...byId.values()].sort((a, b) => a.id - b.id)
}

// Свежая страница истории (последние сообщения) после переподключения. Если между тем, что уже
// показано, и этой страницей мог остаться пропуск (страница полная, и её начало новее всего, что у нас есть),
// склеивать нельзя — показываем только свежую страницу. Возвращает { messages, hasMore } или null — оставить как есть.
export function mergeLatestPage(current, page) {
  const fresh = page.messages || []
  if (!current || current.length === 0) return { messages: fresh, hasMore: page.hasMore }
  const newest = current[current.length - 1].id
  if (fresh.length && page.hasMore && fresh[0].id > newest) {
    return { messages: fresh, hasMore: true }
  }
  return { messages: mergeMessages(current, fresh), hasMore: null }
}

// Порядок списка диалогов: свежие сверху (как отдаёт сервер)
export function sortDialogs(dialogs) {
  return [...dialogs].sort((a, b) => b.updatedAt - a.updatedAt || b.id - a.id)
}

// Вставляет или обновляет диалог в списке. В списке только диалоги с сообщениями.
export function upsertDialog(dialogs, dialog) {
  if (!dialog || !dialog.lastMessage) return dialogs.filter((d) => d.id !== (dialog && dialog.id))
  const rest = dialogs.filter((d) => d.id !== dialog.id)
  return sortDialogs([...rest, dialog])
}

// Новое сообщение в диалоге: обновить последнее сообщение и время диалога (lastMessage не откатываем назад)
export function withMessage(dialog, message) {
  if (dialog.lastMessage && dialog.lastMessage.id >= message.id) return dialog
  return { ...dialog, lastMessage: message, updatedAt: Math.max(dialog.updatedAt || 0, message.createdAt) }
}

export function isSystem(message) {
  return message.kind === 'system' || message.senderId == null
}

// Моё сообщение прочитано собеседником
export function isReadByPeer(message, dialog) {
  return Boolean(dialog) && message.id <= (dialog.peerReadId || 0)
}

// Почему нельзя писать в диалог: '' — можно
export function composeBlockReason(dialog, user) {
  if (!dialog) return ''
  if (dialog.blockedByMe) return 'Вы заблокировали собеседника. Разблокируйте его, чтобы продолжить переписку.'
  if (dialog.blockedMe) return 'Собеседник ограничил переписку с вами.'
  if (user && user.frozen) return 'Ваш аккаунт заморожен администратором: писать сообщения нельзя, читать можно.'
  return ''
}

// Тексты ошибок чата по коду. Для кодов, где текст сервера уже готов к показу, берём его.
const ERROR_TEXTS = {
  network: 'Нет связи с сервером. Сообщение не отправлено.',
  timeout: 'Сервер не ответил. Возможно, сообщение не дошло — проверьте переписку.',
  not_found: 'Диалог не найден.'
}

export function chatErrorText(code, serverMessage) {
  if (serverMessage && code !== 'network' && code !== 'timeout') return serverMessage
  return ERROR_TEXTS[code] || serverMessage || 'Ошибка сервера'
}

// Подпись последнего сообщения в списке диалогов
export function previewText(dialog, myId) {
  const m = dialog.lastMessage
  if (!m) return 'Нет сообщений'
  const text = m.body.replace(/\s+/g, ' ')
  if (isSystem(m)) return text
  return m.senderId === myId ? 'Вы: ' + text : text
}

// Время сообщения: сегодня — «14:05», в этом году — «12 мар.», раньше — «12.03.2025»
export function formatChatTime(ms, now = Date.now()) {
  const d = new Date(ms)
  const today = new Date(now)
  if (d.toDateString() === today.toDateString()) {
    return d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })
  }
  if (d.getFullYear() === today.getFullYear()) {
    return d.toLocaleDateString('ru-RU', { day: 'numeric', month: 'short' })
  }
  return d.toLocaleDateString('ru-RU')
}

// Подпись дня над группой сообщений
export function formatChatDay(ms, now = Date.now()) {
  const d = new Date(ms)
  const today = new Date(now)
  const yesterday = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1)
  if (d.toDateString() === today.toDateString()) return 'Сегодня'
  if (d.toDateString() === yesterday.toDateString()) return 'Вчера'
  const opts = { day: 'numeric', month: 'long' }
  if (d.getFullYear() !== today.getFullYear()) opts.year = 'numeric'
  return d.toLocaleDateString('ru-RU', opts)
}

export function sameDay(a, b) {
  return new Date(a).toDateString() === new Date(b).toDateString()
}

// Счётчик на кнопке: больше 99 — «99+»
export function badgeText(n) {
  if (!n || n <= 0) return ''
  return n > 99 ? '99+' : String(n)
}
