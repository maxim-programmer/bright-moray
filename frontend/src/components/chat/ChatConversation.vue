<script setup>
import { ref, computed, watch, nextTick, onMounted } from 'vue'
import { state } from '../../store'
import { chat, backToList, closeChat, loadOlder, sendMessage, setPeerBlocked, chatError, markActiveRead } from '../../chat'
import {
  MAX_MESSAGE_LENGTH,
  charCount,
  isSystem,
  isReadByPeer,
  composeBlockReason,
  formatChatDay,
  sameDay,
  normalizeBody
} from '../../chatUtil'

// Переписка в окне чата: история с подгрузкой вверх, отправка, «прочитано». Пожаловаться и
// заблокировать собеседника можно в его профиле (ссылка — никнейм в шапке); здесь только снятие блокировки.

const list = ref(null)
const input = ref(null)
const text = ref('')
const unblocking = ref(false)
const unblockError = ref('')

const dialog = computed(() => chat.active)
const me = computed(() => state.user?.id)
const peerName = computed(() => (dialog.value ? dialog.value.peer.username : ''))
const blockReason = computed(() => composeBlockReason(dialog.value, state.user))
const length = computed(() => charCount(normalizeBody(text.value)))
const tooLong = computed(() => length.value > MAX_MESSAGE_LENGTH)
const canSend = computed(() => dialog.value && !blockReason.value && length.value > 0 && !tooLong.value)

// Сообщения с разделителями дней
const items = computed(() => {
  const out = []
  let prev = null
  for (const m of chat.messages) {
    if (!prev || !sameDay(prev.createdAt, m.createdAt)) out.push({ key: 'day-' + m.id, day: formatChatDay(m.createdAt, state.now) })
    out.push({ key: m.id, message: m })
    prev = m
  }
  return out
})

const time = (ms) => new Date(ms).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })

/* --- прокрутка --- */

function nearBottom() {
  const el = list.value
  return !el || el.scrollHeight - el.scrollTop - el.clientHeight < 80
}

function scrollToBottom() {
  const el = list.value
  if (el) el.scrollTop = el.scrollHeight
}

let firstId = null
let lastId = null
watch(
  () => chat.messages,
  async (messages) => {
    const el = list.value
    const newFirst = messages.length ? messages[0].id : null
    const newLast = messages.length ? messages[messages.length - 1].id : null
    const prepended = firstId != null && newFirst != null && newFirst < firstId && newLast === lastId
    const wasNearBottom = nearBottom()
    const oldHeight = el ? el.scrollHeight : 0
    const oldTop = el ? el.scrollTop : 0
    const mineAppended = newLast != null && newLast !== lastId && messages[messages.length - 1].senderId === me.value
    const initial = lastId == null
    firstId = newFirst
    lastId = newLast
    await nextTick()
    if (!list.value) return
    if (prepended) {
      // ранние сообщения добавились сверху — оставляем на месте то, что пользователь читал
      list.value.scrollTop = oldTop + (list.value.scrollHeight - oldHeight)
    } else if (initial || wasNearBottom || mineAppended) {
      scrollToBottom()
    }
  }
)

watch(
  () => chat.outbox.length,
  async () => {
    await nextTick()
    scrollToBottom()
  }
)

function onScroll() {
  const el = list.value
  if (el && el.scrollTop < 60 && chat.hasMore && !chat.olderLoading) loadOlder()
  if (nearBottom()) markActiveRead()
}

/* --- профиль собеседника --- */

// На телефоне окно чата закрывает весь экран — прячем его, чтобы был виден открытый профиль
function onProfileClick() {
  if (window.matchMedia('(max-width: 560px)').matches) closeChat()
}

/* --- отправка --- */

async function submit() {
  if (!canSend.value) return
  const value = text.value
  text.value = '' // не ждём ответа: можно писать следующее сообщение
  const ok = await sendMessage(value)
  if (!ok && !text.value) text.value = value // не отправилось — возвращаем текст в поле
  await nextTick()
  input.value?.focus()
}

function onKeydown(e) {
  // Enter — отправить, Shift+Enter — новая строка (во время набора IME Enter не трогаем)
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    submit()
  }
}

/* --- снятие блокировки --- */

async function unblock() {
  unblocking.value = true
  unblockError.value = ''
  try {
    await setPeerBlocked(dialog.value.peer.id, false)
  } catch (e) {
    unblockError.value = chatError(e)
  } finally {
    unblocking.value = false
  }
}

// Переключились на другой диалог — сбрасываем всё, что относилось к прошлому
watch(
  () => dialog.value?.id,
  () => {
    text.value = ''
    unblockError.value = ''
    firstId = lastId = null
  }
)

// Шаблон сообщения после аукциона: подставляем, если пользователь ещё ничего не набрал
watch(
  () => chat.draft,
  async (draft) => {
    if (!draft) return
    chat.draft = ''
    if (text.value.trim()) return
    text.value = draft
    await nextTick()
    input.value?.focus()
  },
  { immediate: true }
)

// Поле ввода растёт вместе с текстом (предел — max-height в стилях)
watch(
  text,
  () => {
    const el = input.value
    if (!el) return
    el.style.height = 'auto'
    el.style.height = el.scrollHeight + 2 + 'px' // 2 — рамка
  },
  { flush: 'post' }
)

onMounted(() => {
  scrollToBottom()
  input.value?.focus()
})
</script>

<template>
  <header class="chat-head">
    <button class="chat-icon-button" type="button" aria-label="К списку диалогов" @click="backToList">←</button>
    <router-link
      v-if="dialog"
      :to="'/users/' + dialog.peer.id"
      class="chat-peer chat-peer-link"
      title="Открыть профиль"
      @click="onProfileClick"
    >
      <b>{{ peerName }}</b>
    </router-link>
    <div v-else class="chat-peer">
      <b>{{ chat.opening ? 'Открываем диалог…' : 'Диалог' }}</b>
    </div>
    <button class="chat-icon-button" type="button" aria-label="Закрыть чат" @click="closeChat">×</button>
  </header>

  <div v-if="chat.openError" class="chat-empty">
    <div class="error">{{ chat.openError }}</div>
    <button class="link small" type="button" @click="backToList">← К диалогам</button>
  </div>

  <template v-else>
    <div ref="list" class="chat-messages" aria-live="polite" @scroll.passive="onScroll">
      <div v-if="chat.olderLoading" class="chat-older muted small">Загружаем ранние сообщения…</div>
      <button v-else-if="chat.hasMore" class="chat-older link small" type="button" @click="loadOlder">Показать ранние сообщения</button>
      <div v-if="chat.messagesError" class="error chat-inline-error">{{ chat.messagesError }}</div>
      <div v-if="(chat.messagesLoading || chat.opening) && !chat.messages.length" class="chat-empty muted">Загрузка…</div>
      <div v-else-if="!chat.messages.length && !chat.outbox.length && !chat.messagesError" class="chat-empty muted">
        Сообщений пока нет
      </div>

      <template v-for="item in items" :key="item.key">
        <div v-if="item.day" class="chat-day"><span>{{ item.day }}</span></div>
        <div v-else-if="isSystem(item.message)" class="chat-system">
          <div class="chat-system-body">{{ item.message.body }}</div>
          <router-link v-if="item.message.lotId" :to="'/lots/' + item.message.lotId" class="link small">Открыть лот №{{ item.message.lotId }}</router-link>
          <span class="chat-time">{{ time(item.message.createdAt) }}</span>
        </div>
        <div v-else class="chat-bubble" :class="item.message.senderId === me ? 'mine' : 'theirs'">
          <div class="chat-body">{{ item.message.body }}</div>
          <span class="chat-time">
            {{ time(item.message.createdAt) }}
            <template v-if="item.message.senderId === me">
              <span v-if="isReadByPeer(item.message, dialog)" class="chat-read" title="Прочитано" aria-label="Прочитано">✓✓</span>
              <span v-else class="chat-read unread" title="Доставлено" aria-label="Доставлено, не прочитано">✓</span>
            </template>
          </span>
        </div>
      </template>

      <div v-for="m in chat.outbox" :key="'out-' + m.localId" class="chat-bubble mine sending">
        <div class="chat-body">{{ m.body }}</div>
        <span class="chat-time">отправляется…</span>
      </div>
    </div>

    <div v-if="blockReason" class="chat-blocked">
      {{ blockReason }}
      <button v-if="dialog && dialog.blockedByMe" class="link small" type="button" :disabled="unblocking" @click="unblock">Разблокировать</button>
      <span v-if="unblockError" class="error">{{ unblockError }}</span>
    </div>
    <form v-else class="chat-compose" @submit.prevent="submit">
      <div v-if="chat.sendError" class="error chat-inline-error">{{ chat.sendError }}</div>
      <div class="chat-compose-row">
        <textarea
          ref="input"
          v-model="text"
          rows="1"
          placeholder="Сообщение…"
          aria-label="Текст сообщения"
          :disabled="!dialog"
          @keydown="onKeydown"
        ></textarea>
        <button class="button small" type="submit" :disabled="!canSend">Отправить</button>
      </div>
      <div v-if="length > MAX_MESSAGE_LENGTH - 100" class="chat-counter small" :class="{ over: tooLong }">
        {{ length }} / {{ MAX_MESSAGE_LENGTH }}
      </div>
    </form>
  </template>
</template>
