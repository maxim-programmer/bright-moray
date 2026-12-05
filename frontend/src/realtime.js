// Реалтайм по WebSocket (протокол — docs/API.md, раздел «WebSocket»).
//
// Одно соединение на вкладку — общее для торгов и чата. Открывается при первой подписке на лот
// или когда пользователь вошёл (чату сокет нужен всегда, пока есть сессия), и закрывается, когда
// не нужно ни то ни другое. При обрыве переподключается с экспоненциальной задержкой 1 с → 30 с
// (с джиттером) и заново шлёт subscribe на все открытые лоты: пропущенные события сервер не
// присылает, их заменяет snapshot (чат после переподключения сам перечитывает данные по REST).

import { reactive } from 'vue'
import { state, setServerTime } from './store'
import { api } from './api'

const MIN_DELAY_MS = 1000
const MAX_DELAY_MS = 30000
const IDLE_CLOSE_MS = 5000 // при переходе между лотами не рвём соединение сразу
const CHAT_REPLY_MS = 10000 // столько ждём ответа на chat_send / chat_read

export const realtime = reactive({
  connected: false, // сокет открыт и прислал hello
  userId: null // кого сервер узнал по cookie; null — аноним
})

// lotId → Set обработчиков (message) => void
const subscriptions = new Map()

let socket = null
let attempt = 0
let reconnectTimer = null
let idleTimer = null
let reqSeq = 0
let anonRetries = 0 // переподключений «вошли, а сокет анонимный» подряд — не больше одного

let chatEnabled = false // пользователь вошёл: держим сокет открытым ради чата
const chatListeners = new Set() // (message) => void — события chat_*, уведомления и hello
const pending = new Map() // reqId → { resolve, reject, timer } для chat_send / chat_read

// Сокет нужен, пока есть подписки на лоты или включён чат
function wanted() {
  return subscriptions.size > 0 || chatEnabled
}

function emitChat(message) {
  for (const listener of [...chatListeners]) listener(message)
}

// Ответа на запрос уже не будет (сокет закрылся): ждущие получают ошибку
function failPending() {
  for (const [reqId, entry] of pending) {
    clearTimeout(entry.timer)
    entry.reject(new RealtimeError('network', 'Связь с сервером прервалась'))
    pending.delete(reqId)
  }
}

// Ошибка запроса по сокету: code — код сервера (как в REST) или 'network' / 'not_connected'
export class RealtimeError extends Error {
  constructor(code, message) {
    super(message)
    this.code = code
  }
}

function wsUrl() {
  return (location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + '/api/ws'
}

function send(message) {
  if (socket && socket.readyState === WebSocket.OPEN) {
    socket.send(JSON.stringify(message))
    return true
  }
  return false
}

function sendSubscribe(lotId) {
  send({ type: 'subscribe', lotId, reqId: String(++reqSeq) })
}

function connect() {
  clearTimeout(reconnectTimer)
  reconnectTimer = null
  if (socket || !wanted()) return

  let ws
  try {
    ws = new WebSocket(wsUrl())
  } catch {
    scheduleReconnect()
    return
  }
  socket = ws

  ws.onopen = () => {
    // подписки отправляем сразу, hello придёт первым в любом случае
    for (const lotId of subscriptions.keys()) sendSubscribe(lotId)
  }

  ws.onmessage = (event) => {
    let message
    try {
      message = JSON.parse(event.data)
    } catch {
      return
    }
    if (!message || typeof message !== 'object') return

    if (message.type === 'hello') {
      attempt = 0 // соединение действительно живое — сбрасываем задержку
      setServerTime(message.now)
      realtime.userId = message.userId ?? null
      realtime.connected = true
      // Сервер не узнал нас при рукопожатии, хотя мы вошли: access-cookie истекла. Обновляем
      // сессию общей логикой (me → 401 → refresh) и переподключаемся с новой cookie.
      if (realtime.userId != null || !state.user) anonRetries = 0
      else if (state.user && anonRetries < 1) {
        anonRetries++
        api
          .me()
          .then(() => {
            if (socket === ws && state.user) reconnectRealtime()
          })
          .catch(() => {}) // конец сессии уже обработал store, сетевые ошибки не важны
      }
      emitChat(message) // чат перечитывает пропущенное, пока сокета не было
      return
    }

    // Ответы на chat_send / chat_read (и их ошибки) находим по reqId
    if (message.reqId != null && pending.has(message.reqId)) {
      const entry = pending.get(message.reqId)
      pending.delete(message.reqId)
      clearTimeout(entry.timer)
      if (message.type === 'error') entry.reject(new RealtimeError(message.code || 'error', message.message || 'Ошибка сервера'))
      else entry.resolve(message)
      return
    }

    // события чата и уведомления пользователя (notification, notifications_read) — личные, не по лоту
    if (typeof message.type === 'string' && (message.type.startsWith('chat_') || message.type.startsWith('notification'))) {
      emitChat(message)
      return
    }

    if (message.lotId != null) {
      const handlers = subscriptions.get(Number(message.lotId))
      if (handlers) for (const handler of [...handlers]) handler(message)
    }
  }

  ws.onclose = () => {
    if (socket !== ws) return
    socket = null
    realtime.connected = false
    failPending()
    scheduleReconnect()
  }

  // onerror всегда сопровождается onclose — там и переподключаемся
  ws.onerror = () => {}
}

function scheduleReconnect() {
  if (reconnectTimer || !wanted()) return
  const base = Math.min(MAX_DELAY_MS, MIN_DELAY_MS * 2 ** attempt)
  attempt++
  // «равный джиттер»: от половины до полной задержки, чтобы клиенты не ломились разом
  const delay = base / 2 + Math.random() * (base / 2)
  reconnectTimer = setTimeout(connect, delay)
}

function disconnect() {
  clearTimeout(reconnectTimer)
  reconnectTimer = null
  attempt = 0
  if (socket) {
    const ws = socket
    socket = null
    realtime.connected = false
    failPending()
    ws.close(1000)
  }
}

// Вход, выход или конец сессии: сокет аутентифицируется только при рукопожатии,
// поэтому открываем новое соединение (если сейчас кто-то подписан).
export function reconnectRealtime() {
  if (!socket && !reconnectTimer) return
  disconnect()
  connect()
}

// Подписаться на события лота. Возвращает функцию отписки.
// handler получает сообщения snapshot / bid / bid_ok / lot_finished / lot_cancelled / error.
export function subscribeLot(lotId, handler) {
  lotId = Number(lotId)
  clearTimeout(idleTimer)
  idleTimer = null

  let handlers = subscriptions.get(lotId)
  if (!handlers) {
    handlers = new Set()
    subscriptions.set(lotId, handlers)
    sendSubscribe(lotId) // если сокет ещё не открыт — отправится в onopen
  } else {
    // второй подписчик на тот же лот тоже должен получить снимок
    sendSubscribe(lotId)
  }
  handlers.add(handler)
  connect()

  return () => {
    const current = subscriptions.get(lotId)
    if (!current || !current.delete(handler)) return
    if (current.size > 0) return
    subscriptions.delete(lotId)
    send({ type: 'unsubscribe', lotId })
    if (!wanted()) {
      clearTimeout(idleTimer)
      idleTimer = setTimeout(() => {
        if (!wanted()) disconnect()
      }, IDLE_CLOSE_MS)
    }
  }
}

/* ---------- Чат ---------- */

// Включить или выключить чат (store вызывает при входе и выходе). Пока чат включён, сокет
// открыт даже без подписок на лоты: сервер доставляет сообщения на все соединения пользователя.
export function setChatEnabled(enabled) {
  enabled = Boolean(enabled)
  if (chatEnabled === enabled) return
  chatEnabled = enabled
  if (enabled) {
    clearTimeout(idleTimer)
    idleTimer = null
    connect()
  } else if (!wanted()) {
    disconnect()
  }
}

// Подписка на события чата: chat_message, chat_read, chat_peer_read, chat_dialog и hello
// (после hello стоит перечитать данные — пока сокета не было, события могли потеряться).
export function onChatEvent(listener) {
  chatListeners.add(listener)
  return () => chatListeners.delete(listener)
}

// Сокет открыт и сервер узнал пользователя — запросы чата можно слать по нему
export function chatSocketReady() {
  return Boolean(socket && socket.readyState === WebSocket.OPEN && realtime.connected && realtime.userId != null)
}

// Запрос чата по сокету (chat_send / chat_read). Промис получит ответ сервера (chat_sent,
// chat_read_ok) или RealtimeError. Код 'not_connected' — запрос не отправлен (можно повторить по REST);
// 'network' / 'timeout' — отправлен, но ответа нет: сообщение могло записаться, повторять нельзя.
export function chatRequest(message) {
  if (!chatSocketReady()) {
    return Promise.reject(new RealtimeError('not_connected', 'Нет соединения с сервером'))
  }
  const reqId = 'c' + ++reqSeq
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      pending.delete(reqId)
      reject(new RealtimeError('timeout', 'Сервер не ответил'))
    }, CHAT_REPLY_MS)
    pending.set(reqId, { resolve, reject, timer })
    if (!send({ ...message, reqId })) {
      clearTimeout(timer)
      pending.delete(reqId)
      reject(new RealtimeError('not_connected', 'Нет соединения с сервером'))
    }
  })
}

// Если вкладка снова видна или сеть вернулась, а мы ждём переподключения — не тянем время
function reconnectNow() {
  if (!socket && wanted()) {
    attempt = 0
    connect()
  }
}

if (typeof window !== 'undefined') {
  window.addEventListener('online', reconnectNow)
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) reconnectNow()
  })
}
