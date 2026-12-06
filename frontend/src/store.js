import { reactive } from 'vue'
import { api, ApiError, onSessionExpired, SESSION_GONE_CODES } from './api'
import { reconnectRealtime } from './realtime'
import { statusText } from './status'

export const state = reactive({
  user: null, // профиль из /auth/me; null — не вошли. Токены и id в браузерных хранилищах не держим
  authNotice: '', // почему пользователя вывели из аккаунта — показывается на странице входа
  categories: [], // справочники грузятся один раз при старте
  dorms: [],
  now: Date.now(), // серверное время, обновляется раз в секунду
  initError: ''
})

/* ---------- Серверное время ---------- */

// Часы клиента могут врать, поэтому таймеры считаем как Date.now() + поправка от /api/time
let timeOffset = 0

export function serverNow() {
  return Date.now() + timeOffset
}

async function syncTime() {
  const sent = Date.now()
  const { now } = await api.serverTime()
  const received = Date.now()
  // ответ пришёл примерно в середине между отправкой и получением
  timeOffset = now - Math.round((sent + received) / 2)
  state.now = serverNow()
}

// Поправка по серверному времени из WebSocket-сообщения (hello.now). Задержку доставки
// одного сообщения не знаем, поэтому это грубее, чем syncTime(), но не требует запроса.
export function setServerTime(now) {
  if (typeof now !== 'number' || !Number.isFinite(now)) return
  timeOffset = now - Date.now()
  state.now = serverNow()
}

setInterval(() => {
  state.now = serverNow()
}, 1000)

/* ---------- Инициализация сессии ---------- */

let initPromise = null

// Вызывается router guard'ом перед первой навигацией. Повторные вызовы ждут тот же запрос.
export function initSession() {
  if (!initPromise) {
    initPromise = bootstrap().then((ok) => {
      if (!ok) initPromise = null // при следующей навигации попробуем ещё раз
    })
  }
  return initPromise
}

async function bootstrap() {
  const [me, time, categories, dorms] = await Promise.allSettled([
    api.me(),
    syncTime(),
    state.categories.length ? state.categories : api.categories(),
    state.dorms.length ? state.dorms : api.dorms()
  ])
  const errors = []
  for (const [key, result] of [['categories', categories], ['dorms', dorms]]) {
    if (result.status === 'fulfilled') state[key] = result.value
    else errors.push(result.reason)
  }
  if (me.status === 'fulfilled') {
    state.user = me.value
  } else {
    state.user = null
    if (me.reason?.code === 'account_blocked') {
      // сервер уже стёр cookie: показываем причину на странице входа, а не как сбой загрузки
      state.authNotice = me.reason.message
    } else if (me.reason?.status !== 401) {
      // 401 — просто не вошли, это не ошибка
      errors.push(me.reason)
    }
  }
  if (time.status === 'rejected') errors.push(time.reason)
  state.initError = errors.length ? errors[0].message || 'Ошибка сервера' : ''
  return errors.length === 0
}

// Перечитать текущего пользователя (рейтинг и заморозка меняются по событиям сервера)
export async function reloadUser() {
  try {
    const me = await api.me()
    if (state.user && state.user.id === me.id) state.user = me
  } catch {
    // конец сессии обработает общая логика api; остальное не критично
  }
}

/* ---------- Ошибки API и конец сессии ---------- */

let unauthorizedHandler = null

// router.js регистрирует сюда переход на страницу входа
export function onUnauthorized(handler) {
  unauthorizedHandler = handler
}

// Сессия закончилась (refresh отказал или сервер не узнаёт нас даже после обновления):
// забываем пользователя и отправляем на вход. Гостю, у которого сессии и не было, ничего не показываем.
function sessionEnded(message) {
  if (!state.user) return
  state.user = null
  state.authNotice = message || 'Сессия завершена, войдите заново'
  reconnectRealtime() // сокет должен стать анонимным
  if (unauthorizedHandler) unauthorizedHandler()
}

// api.js сам вызывает refresh на 401; сюда попадаем, только если обновить сессию не вышло
onSessionExpired((error) => sessionEnded(error.message))

// Возвращает текст ошибки для пользователя. Если сессии больше нет — выводит из аккаунта.
// Сетевые ошибки и 5xx из аккаунта не выкидывают.
export function handleApiError(error) {
  if (error instanceof ApiError) {
    const gone = error.status === 401 && SESSION_GONE_CODES.has(error.code)
    // администратор заблокировал аккаунт: сервер стёр cookie, сессии больше нет
    const blocked = error.status === 403 && error.code === 'account_blocked'
    if (gone || blocked) sessionEnded(error.message)
  }
  return error?.message || 'Ошибка сервера'
}

export const PAGE_SIZE = 20 // столько лотов сервер отдаёт на страницу каталога

export const sortOptions = [
  { id: 'ending', name: 'Скоро завершатся' },
  { id: 'new', name: 'Сначала новые' },
  { id: 'price_asc', name: 'Цена: по возрастанию' },
  { id: 'price_desc', name: 'Цена: по убыванию' },
  { id: 'title_asc', name: 'Название: А → Я' },
  { id: 'title_desc', name: 'Название: Я → А' },
  { id: 'bids', name: 'Больше ставок' }
]

export const statusOptions = [
  { id: 'active', name: 'Активные' },
  { id: 'finished', name: 'Завершённые' },
  { id: 'all', name: 'Все' }
]

/* ---------- Справочники ---------- */

// Администратор изменил категории или общежития — подтягиваем актуальные справочники
export async function reloadReferences() {
  const [categories, dorms] = await Promise.all([api.categories(), api.dorms()])
  state.categories = categories
  state.dorms = dorms
}

export function isAdmin() {
  return state.user?.role === 'admin'
}

export function getCategory(id) {
  return state.categories.find((c) => c.id === id)
}

export function getSubcategory(categoryId, subId) {
  const category = getCategory(categoryId)
  return category ? category.subs.find((s) => s.id === subId) : undefined
}

// Подписи категорий для журнала событий админ-панели (в событиях хранятся id)
export const eventNames = {
  category: (id) => getCategory(id)?.name || String(id),
  subcategory: (id) => {
    for (const c of state.categories) {
      const sub = c.subs.find((s) => s.id === id)
      if (sub) return sub.name
    }
    return String(id)
  }
}

export function getDorm(id) {
  return state.dorms.find((d) => d.id === Number(id))
}

export function getDormLabel(id) {
  const dorm = getDorm(id)
  return dorm ? dorm.name : '—'
}

/* ---------- Лоты ---------- */

// Сервер отдаёт статус с учётом срока, но пока страница открыта, лот может истечь —
// тогда показываем «завершён» сразу, не дожидаясь перезапроса.
export function getStatus(lot) {
  if (lot.status === 'active' && lot.endsAt <= state.now) {
    return 'finished'
  }
  return lot.status
}

export function getStatusText(lot) {
  return statusText(getStatus(lot), lot.bidsCount)
}

// Цену и число ставок не считаем — берём из полей лота
export function getPriceText(lot) {
  if (getStatus(lot) === 'finished' && lot.bidsCount === 0) {
    return '—'
  }
  return formatMoney(lot.currentPrice)
}

/* ---------- Форматирование ---------- */

export function formatMoney(value) {
  return value.toLocaleString('ru-RU') + ' ₽'
}

export function formatDate(timestamp) {
  return new Date(timestamp).toLocaleString('ru-RU', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit'
  })
}

export function formatTimeLeft(endsAt) {
  const diff = endsAt - state.now
  if (diff <= 0) return 'Завершён'
  const totalSeconds = Math.floor(diff / 1000)
  const days = Math.floor(totalSeconds / 86400)
  const hours = Math.floor((totalSeconds % 86400) / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60
  // часы обратного отсчёта: «2 д 03:18:06», «3:18:06», «18:06»
  const pad = (n) => String(n).padStart(2, '0')
  if (days > 0) return `${days} д ${pad(hours)}:${pad(minutes)}:${pad(seconds)}`
  if (hours > 0) return `${hours}:${pad(minutes)}:${pad(seconds)}`
  return `${minutes}:${pad(seconds)}`
}

// Короткий вариант для карточек: «2 д 5 ч», «3 ч 12 мин», «45 с»
export function formatTimeShort(endsAt) {
  const diff = endsAt - state.now
  if (diff <= 0) return 'Завершён'
  const totalMinutes = Math.floor(diff / 60000)
  const days = Math.floor(totalMinutes / 1440)
  const hours = Math.floor((totalMinutes % 1440) / 60)
  const minutes = totalMinutes % 60
  if (days > 0) return days + ' д ' + hours + ' ч'
  if (hours > 0) return hours + ' ч ' + minutes + ' мин'
  if (minutes > 0) return minutes + ' мин'
  return Math.floor(diff / 1000) + ' с'
}

export function isEndingSoon(lot) {
  return getStatus(lot) === 'active' && lot.endsAt - state.now < 60 * 60 * 1000
}

/* ---------- Авторизация ---------- */

// Сервер ставит httpOnly-cookie сессии, в JS храним только профиль
function signedIn(user) {
  state.user = user
  state.authNotice = ''
  reconnectRealtime() // новое подключение возьмёт свежую access-cookie
}

function signedOut() {
  state.user = null
  reconnectRealtime()
}

// Регистрация. Возвращает коды восстановления: сервер показывает их один раз, в этом ответе.
export async function register(data) {
  const { recoveryCodes, ...user } = await api.register({ ...data, dormId: Number(data.dormId) })
  signedIn(user)
  return recoveryCodes || []
}

// Новый пароль по коду восстановления. Сервер отзывает все прежние сессии и (обычно) сразу открывает
// новую на этом устройстве. → { remaining, signedIn }
export async function recoverAccess(data) {
  const { remainingCodes, signedIn: ok, ...user } = await api.recover(data)
  if (ok) signedIn(user)
  return { remaining: remainingCodes, signedIn: ok }
}

export async function login(username, password) {
  signedIn(await api.login(username, password))
}

// Выход на этом устройстве. Если сервер не ответил, cookie ещё живы — остаёмся в аккаунте,
// чтобы пользователь мог повторить выход.
export async function logout() {
  await api.logout()
  signedOut()
}

// Выход на всех устройствах (включая это)
export async function logoutAll() {
  try {
    await api.logoutAll()
  } catch (e) {
    // 401 после неудачного refresh: сессии и так нет — считаем, что вышли
    if (!(e instanceof ApiError && e.status === 401)) throw e
  }
  signedOut()
}

/* ---------- Профиль и настройки ---------- */

// Профиль меняет сервер; в стор кладём то, что он вернул
export async function updateProfile(data) {
  state.user = await api.updateProfile({
    name: data.name,
    dormId: Number(data.dormId)
  })
}

export async function changeUsername(newUsername) {
  state.user = await api.changeUsername(newUsername)
}

// Это устройство сервер сразу пускает в новую сессию (новые cookie), остальные — разлогинивает
export async function changePassword(current, newPassword, confirm) {
  await api.changePassword({ current, newPassword, confirm })
}

// Положение пользователя в торгах по лоту — для «Моих ставок»
export function getMyBidState(lot) {
  const leading = Boolean(state.user) && lot.leaderId === state.user.id
  const status = getStatus(lot)
  if (status === 'cancelled') return { text: 'Аукцион отменён', kind: 'neutral' }
  if (status === 'finished') {
    return leading ? { text: 'Вы выиграли', kind: 'good' } : { text: 'Не выиграли', kind: 'neutral' }
  }
  return leading ? { text: 'Вы лидируете', kind: 'good' } : { text: 'Ставку перебили', kind: 'bad' }
}

// Русское склонение по числу: plural(3, 'ставка', 'ставки', 'ставок') → «ставки»
export function plural(n, one, few, many) {
  const a = Math.abs(n) % 100
  const b = a % 10
  if (a > 10 && a < 20) return many
  if (b === 1) return one
  if (b >= 2 && b <= 4) return few
  return many
}

export function bidsText(n) {
  return n + ' ' + plural(n, 'ставка', 'ставки', 'ставок')
}
