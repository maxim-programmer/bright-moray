// Уведомления пользователя: колокольчик со счётчиком, выпадающий список и всплывающие подсказки.
// Протокол — docs/API.md, раздел «Уведомления». Новые приходят по общему сокету (realtime.js),
// список, «прочитано» и настройки — по REST.
//
// Чтобы на странице лота не было дублей (ставки там и так видны вживую), уведомления по открытому
// лоту не всплывают, а сразу отмечаются прочитанными.

import { reactive, watch } from 'vue'
import { api } from './api'
import { state, reloadUser } from './store'
import { onChatEvent } from './realtime'
import { openDialog } from './chat'
import { upsertNote, appendPage, markRead, lotIdFromPath, noteTarget } from './notificationsUtil'

const PAGE = 20
const USER_TYPES = new Set(['rating_changed', 'account_frozen', 'account_unfrozen'])
const TOAST_MS = 6000
const MAX_TOASTS = 3

export const notifications = reactive({
  unread: 0,
  list: [],
  loaded: false,
  loading: false,
  error: '',
  hasMore: false,
  toasts: [] // { key, note }
})

let seq = 0 // растёт при выходе из аккаунта: ответы для прежнего пользователя отбрасываем
let toastSeq = 0

function reset() {
  seq++
  for (const t of notifications.toasts) clearTimeout(t.timer)
  Object.assign(notifications, { unread: 0, list: [], loaded: false, loading: false, error: '', hasMore: false, toasts: [] })
}

watch(
  () => state.user?.id ?? null,
  (id, previous) => {
    if (id !== previous) reset()
    if (id != null) loadUnread()
  },
  { immediate: true }
)

async function loadUnread() {
  const s = seq
  try {
    const { unread } = await api.notificationsUnread()
    if (s === seq) notifications.unread = unread
  } catch {
    // счётчик не критичен: обновится с первым событием
  }
}

// Первая страница (или следующая, more = true)
export async function loadNotifications(more = false) {
  if (notifications.loading) return
  const s = seq
  notifications.loading = true
  notifications.error = ''
  try {
    const page = await api.notifications({ limit: PAGE, offset: more ? notifications.list.length : 0 })
    if (s !== seq) return
    notifications.list = more ? appendPage(notifications.list, page.notifications) : page.notifications
    notifications.hasMore = page.hasMore
    notifications.unread = page.unread
    notifications.loaded = true
  } catch (e) {
    if (s === seq) notifications.error = e.message || 'Не удалось загрузить уведомления'
  } finally {
    if (s === seq) notifications.loading = false
  }
}

export async function readNotification(note) {
  if (note.read) return
  notifications.list = markRead(notifications.list, note.id)
  notifications.unread = Math.max(0, notifications.unread - 1)
  try {
    const { unread } = await api.readNotification(note.id)
    notifications.unread = unread
  } catch {
    // не страшно: при следующей загрузке списка состояние придёт с сервера
  }
}

export async function readAllNotifications(lotId = 0) {
  const s = seq
  notifications.list = markRead(notifications.list, 0, lotId)
  if (!lotId) notifications.unread = 0
  try {
    const { unread } = await api.readAllNotifications(lotId)
    if (s === seq) notifications.unread = unread
  } catch {
    // см. readNotification
  }
}

// Страница лота открыта: его уведомления больше не нужны
export function readLotNotifications(lotId) {
  if (!state.user || !lotId) return
  const hasUnread = notifications.list.some((n) => n.lotId === lotId && !n.read)
  // список мог быть не загружен — тогда спрашиваем сервер, только если вообще есть непрочитанные
  if (hasUnread || (!notifications.loaded && notifications.unread > 0)) readAllNotifications(lotId)
}

// Переход к объекту уведомления (лот, жалоба, диалог, профиль); уведомление становится прочитанным
export function followNote(note, router) {
  readNotification(note)
  const target = noteTarget(note)
  if (!target) return
  if (target.dialog) openDialog({ dialogId: target.dialog })
  else router.push(target.path)
}

export function dismissToast(key) {
  const i = notifications.toasts.findIndex((t) => t.key === key)
  if (i === -1) return
  clearTimeout(notifications.toasts[i].timer)
  notifications.toasts.splice(i, 1)
}

function showToast(note) {
  // группа обновилась — заменяем её подсказку, а не добавляем вторую
  const old = notifications.toasts.find((t) => t.note.id === note.id)
  if (old) dismissToast(old.key)
  const key = ++toastSeq
  const timer = setTimeout(() => dismissToast(key), TOAST_MS)
  notifications.toasts.push({ key, note, timer })
  while (notifications.toasts.length > MAX_TOASTS) dismissToast(notifications.toasts[0].key)
}

onChatEvent((message) => {
  if (!state.user) return
  switch (message.type) {
    case 'hello':
      // после переподключения могли пропустить уведомления
      if (notifications.loaded) loadNotifications()
      else loadUnread()
      break
    case 'notification': {
      const note = message.notification
      if (!note) return
      // рейтинг и заморозка видны в шапке и профиле — перечитываем пользователя
      if (USER_TYPES.has(note.type)) reloadUser()
      if (notifications.loaded) notifications.list = upsertNote(notifications.list, note)
      if (typeof message.unread === 'number') notifications.unread = message.unread
      else if (!note.read) notifications.unread++
      if (note.lotId && note.lotId === lotIdFromPath(location.pathname)) {
        readNotification(note) // пользователь и так смотрит на этот лот
      } else {
        showToast(note)
      }
      break
    }
    case 'notifications_read':
      notifications.list = markRead(notifications.list, message.id || 0, message.lot || 0)
      if (typeof message.unread === 'number') notifications.unread = message.unread
      break
  }
})
