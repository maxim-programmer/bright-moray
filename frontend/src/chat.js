// Внутренний чат: состояние окна чата, диалоги, переписка и счётчик непрочитанных.
// Протокол — docs/API.md, раздел «Внутренний чат». Сообщения идут по общему сокету (realtime.js),
// всё остальное (список, история, поиск, блокировка) — по REST. Пока сокета нет,
// сообщение отправляется по REST; после переподключения данные перечитываются.

import { reactive, watch } from 'vue'
import { api, ApiError } from './api'
import { state, handleApiError, formatMoney } from './store'
import { setChatEnabled, onChatEvent, chatRequest, chatSocketReady } from './realtime'
import { mergeMessages, mergeLatestPage, upsertDialog, withMessage, chatErrorText, normalizeBody, validateBody, auctionDraft } from './chatUtil'

const PAGE = 50 // сообщений на страницу истории

export const chat = reactive({
  open: false, // окно чата раскрыто
  view: 'list', // 'list' — диалоги и поиск, 'dialog' — переписка
  unread: 0, // всего непрочитанных — счётчик на кнопке

  dialogs: [], // диалоги с сообщениями, свежие сверху
  dialogsLoaded: false,
  dialogsLoading: false,
  dialogsError: '',

  active: null, // открытый диалог (Dialog); может быть ещё пустым и не входить в dialogs
  messages: [], // переписка открытого диалога, от старых к новым
  hasMore: false, // есть более ранние сообщения
  messagesLoading: false,
  olderLoading: false,
  messagesError: '',
  outbox: [], // отправляемые сейчас: { localId, body }
  sendError: '',
  draft: '', // текст, который нужно подставить в поле ввода
  opening: false, // открываем диалог (POST /chat/dialogs)
  openError: ''
})

let localSeq = 0
let dialogsSeq = 0
let activeSeq = 0 // растёт при каждом открытии диалога: устаревшие ответы отбрасываем

function errorText(e) {
  if (e instanceof ApiError) return handleApiError(e) // при конце сессии store выведет из аккаунта
  return chatErrorText(e?.code, e?.message)
}

function reset() {
  Object.assign(chat, {
    open: false,
    view: 'list',
    unread: 0,
    dialogs: [],
    dialogsLoaded: false,
    dialogsLoading: false,
    dialogsError: '',
    active: null,
    messages: [],
    hasMore: false,
    messagesLoading: false,
    olderLoading: false,
    messagesError: '',
    outbox: [],
    sendError: '',
    opening: false,
    openError: ''
  })
  dialogsSeq++
  activeSeq++
}

/* ---------- Вход и выход ---------- */

watch(
  () => state.user?.id ?? null,
  (id, previous) => {
    if (id !== previous) reset()
    setChatEnabled(id != null)
    if (id != null) loadUnread()
  },
  { immediate: true }
)

async function loadUnread() {
  try {
    const { unread } = await api.chatUnread()
    if (state.user) chat.unread = unread
  } catch {
    // счётчик не критичен: обновится с первым событием или при открытии окна
  }
}

/* ---------- Список диалогов ---------- */

export async function loadDialogs() {
  const seq = ++dialogsSeq
  chat.dialogsLoading = true
  chat.dialogsError = ''
  try {
    const data = await api.chatDialogs()
    if (seq !== dialogsSeq) return
    chat.dialogs = data.dialogs
    chat.unread = data.unread
    chat.dialogsLoaded = true
    // открытый диалог мог измениться (блокировка, прочитано), пока мы не слушали
    if (chat.active) {
      const fresh = data.dialogs.find((d) => d.id === chat.active.id)
      if (fresh) chat.active = mergeActive(fresh)
    }
  } catch (e) {
    if (seq === dialogsSeq) chat.dialogsError = errorText(e)
  } finally {
    if (seq === dialogsSeq) chat.dialogsLoading = false
  }
}

// Новая версия открытого диалога: «прочитано» только растёт (событие могло обогнать ответ)
function mergeActive(next) {
  const current = chat.active
  if (!current || current.id !== next.id) return next
  return {
    ...next,
    myReadId: Math.max(current.myReadId || 0, next.myReadId || 0),
    peerReadId: Math.max(current.peerReadId || 0, next.peerReadId || 0),
    lastMessage: !current.lastMessage || (next.lastMessage && next.lastMessage.id >= current.lastMessage.id) ? next.lastMessage : current.lastMessage
  }
}

// Обновить диалог и в списке, и (если он открыт) в шапке переписки
function updateDialog(id, fn) {
  const inList = chat.dialogs.find((d) => d.id === id)
  if (inList) chat.dialogs = upsertDialog(chat.dialogs, fn(inList))
  if (chat.active && chat.active.id === id) chat.active = fn(chat.active)
}

/* ---------- Окно ---------- */

export function openChat() {
  chat.open = true
  if (!chat.dialogsLoaded && !chat.dialogsLoading) loadDialogs()
  refreshMe()
  markActiveRead()
}

export function closeChat() {
  chat.open = false
}

export function toggleChat() {
  if (chat.open) closeChat()
  else openChat()
}

// Сброс открытой переписки. Ответы прежних запросов отбросит activeSeq, поэтому их флаги
// загрузки сбрасываем здесь — иначе они остались бы включёнными у следующего диалога.
function resetActive() {
  activeSeq++
  chat.messages = []
  chat.outbox = []
  chat.hasMore = false
  chat.messagesLoading = false
  chat.olderLoading = false
  chat.opening = false
  chat.messagesError = ''
  chat.sendError = ''
  chat.openError = ''
}

export function backToList() {
  resetActive()
  chat.view = 'list'
  chat.active = null
  if (!chat.dialogsLoading) loadDialogs()
}

// Заморозку снимает администратор: перечитываем профиль, чтобы поле ввода не осталось выключенным зря
function refreshMe() {
  api.me().then(
    (user) => {
      if (state.user && user.id === state.user.id) state.user = user
    },
    () => {}
  )
}

/* ---------- Переписка ---------- */

// Открыть диалог: по объекту Dialog, по id диалога или с пользователем ({ userId }).
// Используется списком, поиском и кнопкой «Написать» на странице лота.
export async function openDialog(target) {
  resetActive()
  chat.open = true
  chat.view = 'dialog'
  const seq = activeSeq

  let dialog = target && target.peer ? target : null
  chat.active = dialog
  if (!dialog) {
    chat.opening = true
    try {
      if (target.dialogId) dialog = await api.chatDialog(target.dialogId)
      else dialog = await api.openChatDialog(target.userId)
    } catch (e) {
      if (seq === activeSeq) chat.openError = errorText(e)
      return
    } finally {
      if (seq === activeSeq) chat.opening = false
    }
    if (seq !== activeSeq) return
    chat.active = dialog
  }
  if (!chat.dialogsLoaded && !chat.dialogsLoading) loadDialogs()
  refreshMe()
  await loadMessages(seq)
}

// Открыть диалог с собеседником по завершённому лоту (lot.contact = { userId, role, dialogId? }) и подставить
// в поле ввода шаблон первого сообщения. Это только черновик: его можно изменить, стереть или отправить.
// Если после торгов я этому человеку уже писал, шаблон не нужен.
export async function openContact(lot) {
  const { contact } = lot
  await openDialog(contact.dialogId ? { dialogId: contact.dialogId } : { userId: contact.userId })
  if (chat.active?.peer.id !== contact.userId || chat.messagesError) return // открыли другой диалог или не загрузилось
  const me = state.user?.id
  if (chat.messages.some((m) => m.senderId === me && m.createdAt >= lot.endsAt)) return
  chat.draft = auctionDraft(contact.role, lot.title, formatMoney(lot.currentPrice))
}

async function loadMessages(seq) {
  const id = chat.active.id
  chat.messagesLoading = true
  try {
    const page = await api.chatMessages(id, { limit: PAGE })
    if (seq !== activeSeq) return
    chat.messages = mergeMessages(chat.messages, page.messages) // события могли прийти раньше ответа
    chat.hasMore = page.hasMore
    applyReadIds(page)
    markActiveRead()
  } catch (e) {
    if (seq === activeSeq) chat.messagesError = errorText(e)
  } finally {
    if (seq === activeSeq) chat.messagesLoading = false
  }
}

function applyReadIds({ myReadId, peerReadId }) {
  if (!chat.active) return
  chat.active = {
    ...chat.active,
    myReadId: Math.max(chat.active.myReadId || 0, myReadId || 0),
    peerReadId: Math.max(chat.active.peerReadId || 0, peerReadId || 0)
  }
}

// Подгрузка более ранних сообщений (прокрутка вверх)
export async function loadOlder() {
  if (!chat.active || !chat.hasMore || chat.olderLoading || !chat.messages.length) return
  const seq = activeSeq
  chat.olderLoading = true
  try {
    const page = await api.chatMessages(chat.active.id, { before: chat.messages[0].id, limit: PAGE })
    if (seq !== activeSeq) return
    chat.messages = mergeMessages(page.messages, chat.messages)
    chat.hasMore = page.hasMore
  } catch (e) {
    if (seq === activeSeq) chat.messagesError = errorText(e)
  } finally {
    if (seq === activeSeq) chat.olderLoading = false
  }
}

// После переподключения: свежая страница истории открытого диалога
async function resyncActive() {
  if (!chat.active || chat.messagesLoading) return
  const seq = activeSeq
  const id = chat.active.id
  try {
    const page = await api.chatMessages(id, { limit: PAGE })
    if (seq !== activeSeq) return
    const merged = mergeLatestPage(chat.messages, page)
    chat.messages = merged.messages
    if (merged.hasMore !== null) chat.hasMore = merged.hasMore
    applyReadIds(page)
    markActiveRead()
  } catch {
    // не страшно: следующие события и действия пользователя всё равно придут
  }
}

/* ---------- «Прочитано» ---------- */

let readInFlight = null // { dialogId, upTo } запроса, который сейчас летит

// Окно открыто, переписка видна и вкладка активна — отмечаем показанные сообщения прочитанными
export function markActiveRead() {
  const dialog = chat.active
  if (!chat.open || chat.view !== 'dialog' || !dialog || !chat.messages.length) return
  if (typeof document !== 'undefined' && document.hidden) return
  const myReadId = dialog.myReadId || 0
  // свои сообщения в «непрочитанные» не входят — отмечать нечего, если новых чужих нет
  const me = state.user?.id
  if (!chat.messages.some((m) => m.id > myReadId && m.senderId !== me)) return
  const upTo = chat.messages[chat.messages.length - 1].id
  const id = dialog.id
  if (readInFlight && readInFlight.dialogId === id && upTo <= readInFlight.upTo) return
  const flight = { dialogId: id, upTo }
  readInFlight = flight
  const done = (res) => {
    applyRead(id, res.readId, res.dialogUnread, res.unread)
  }
  const viaRest = () => api.chatRead(id, upTo).then(done)
  const request = chatSocketReady()
    ? chatRequest({ type: 'chat_read', dialogId: id, upTo }).then(done, (e) => (e.code === 'not_connected' || e.code === 'unauthorized' ? viaRest() : Promise.reject(e)))
    : viaRest()
  request
    .catch((e) => {
      if (e instanceof ApiError) handleApiError(e)
    })
    .finally(() => {
      if (readInFlight === flight) readInFlight = null
    })
}

function applyRead(dialogId, readId, dialogUnread, unread) {
  if (typeof unread === 'number') chat.unread = unread
  updateDialog(dialogId, (d) => ({ ...d, myReadId: Math.max(d.myReadId || 0, readId || 0), unread: dialogUnread }))
}

if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) markActiveRead()
  })
}

/* ---------- Отправка ---------- */

// Отправить сообщение в открытый диалог. Возвращает true, если сообщение записано.
export async function sendMessage(text) {
  const dialog = chat.active
  if (!dialog) return false
  const invalid = validateBody(text)
  if (invalid) {
    chat.sendError = invalid
    return false
  }
  const body = normalizeBody(text)
  const id = dialog.id
  const seq = activeSeq
  const item = { localId: ++localSeq, body }
  chat.outbox.push(item)
  chat.sendError = ''
  try {
    const message = await deliver(id, body)
    if (seq === activeSeq) chat.messages = mergeMessages(chat.messages, [message])
    sentOwn(id, message)
    return true
  } catch (e) {
    const code = e?.code
    if (code === 'account_frozen' && state.user) state.user = { ...state.user, frozen: true }
    if (code === 'you_blocked_peer' || code === 'blocked_by_peer') refreshDialog(id)
    if (seq === activeSeq) chat.sendError = errorText(e)
    return false
  } finally {
    chat.outbox = chat.outbox.filter((m) => m.localId !== item.localId)
  }
}

// По сокету, если он готов; иначе (или если запрос не ушёл) — по REST. Если запрос ушёл, но ответа нет,
// не повторяем: сообщение могло записаться, и повтор его продублировал бы.
async function deliver(dialogId, body) {
  if (chatSocketReady()) {
    try {
      const reply = await chatRequest({ type: 'chat_send', dialogId, body })
      return reply.message
    } catch (e) {
      // not_connected — не отправлено; unauthorized — сокет без сессии (истёк access-токен), сообщение не записано
      if (e.code !== 'not_connected' && e.code !== 'unauthorized') {
        if (e.code === 'account_blocked') throw new ApiError(403, e.code, e.message)
        throw e
      }
    }
  }
  return api.sendChatMessage(dialogId, body)
}

// Моё сообщение записано: обновляем диалог в списке (новый диалог появляется в списке с первым сообщением)
function sentOwn(dialogId, message) {
  const inList = chat.dialogs.find((d) => d.id === dialogId)
  if (inList) {
    chat.dialogs = upsertDialog(chat.dialogs, withMessage(inList, message))
  } else if (chat.active && chat.active.id === dialogId) {
    chat.dialogs = upsertDialog(chat.dialogs, withMessage(chat.active, message))
  }
  if (chat.active && chat.active.id === dialogId) chat.active = withMessage(chat.active, message)
}

async function refreshDialog(id) {
  try {
    const dialog = await api.chatDialog(id)
    replaceDialog(dialog)
  } catch {
    // не страшно — состояние придёт событием chat_dialog
  }
}

function replaceDialog(dialog) {
  if (chat.dialogs.some((d) => d.id === dialog.id)) chat.dialogs = upsertDialog(chat.dialogs, dialog)
  if (chat.active && chat.active.id === dialog.id) chat.active = mergeActive(dialog)
}

/* ---------- Блокировка ---------- */

// Запретить пользователю писать мне или снять запрет. → Dialog
export async function setPeerBlocked(userId, blocked) {
  const updated = blocked ? await api.blockChatPeer(userId) : await api.unblockChatPeer(userId)
  replaceDialog(updated)
  if (chat.active?.id === updated.id) chat.sendError = ''
  return updated
}

export { errorText as chatError }

/* ---------- События сокета ---------- */

onChatEvent((m) => {
  if (!state.user) return
  switch (m.type) {
    case 'hello':
      // соединение (пере)открыто: пока его не было, события могли потеряться
      if (m.userId == null) return
      if (chat.dialogsLoaded || chat.open) loadDialogs()
      else loadUnread()
      resyncActive()
      return
    case 'chat_message': {
      if (typeof m.unread === 'number') chat.unread = m.unread
      const message = m.message
      if (m.dialog) {
        replaceOrInsert(m.dialog)
      } else {
        updateDialog(m.dialogId, (d) => withMessage(d, message))
      }
      if (chat.active && chat.active.id === m.dialogId) {
        // переписка ещё грузится — сообщение всё равно покажем, ответ истории склеится по id
        chat.messages = mergeMessages(chat.messages, [message])
        markActiveRead()
      }
      return
    }
    case 'chat_read':
      applyRead(m.dialogId, m.readId, m.dialogUnread, m.unread)
      return
    case 'chat_peer_read':
      if (m.userId === state.user.id) return
      updateDialog(m.dialogId, (d) => ({ ...d, peerReadId: Math.max(d.peerReadId || 0, m.readId || 0) }))
      return
    case 'chat_dialog':
      replaceOrInsert(m.dialog)
      return
  }
})

// Диалог глазами получателя из события: обновить или добавить в список
function replaceOrInsert(dialog) {
  const inList = chat.dialogs.find((d) => d.id === dialog.id)
  if (inList || dialog.lastMessage) {
    const merged = inList
      ? {
          ...dialog,
          myReadId: Math.max(inList.myReadId || 0, dialog.myReadId || 0),
          peerReadId: Math.max(inList.peerReadId || 0, dialog.peerReadId || 0)
        }
      : dialog
    if (chat.dialogsLoaded || inList) chat.dialogs = upsertDialog(chat.dialogs, merged)
  }
  if (chat.active && chat.active.id === dialog.id) chat.active = mergeActive(dialog)
}
