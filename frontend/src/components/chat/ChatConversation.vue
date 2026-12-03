<script setup>
import { ref, computed, watch, nextTick, onMounted } from 'vue'
import { state } from '../../store'
import { chat, backToList, closeChat, loadOlder, sendMessage, setBlocked, reportDialog, chatError, markActiveRead } from '../../chat'
import {
  MAX_MESSAGE_LENGTH,
  MAX_REPORT_LENGTH,
  charCount,
  isSystem,
  isReadByPeer,
  composeBlockReason,
  formatChatDay,
  sameDay,
  normalizeBody
} from '../../chatUtil'

// Переписка в окне чата: история с подгрузкой вверх, отправка, «прочитано», блокировка и жалоба.

const list = ref(null)
const input = ref(null)
const text = ref('')
const menuOpen = ref(false)
const modal = ref('') // '' | 'report' | 'block' | 'unblock'
const modalBusy = ref(false)
const modalError = ref('')
const reason = ref('')
const reasonInput = ref(null)
const modalCancel = ref(null)
const notice = ref('') // «Жалоба отправлена…»

const dialog = computed(() => chat.active)
const me = computed(() => state.user?.id)
const peerName = computed(() => (dialog.value ? dialog.value.peer.name || dialog.value.peer.username : ''))
const blockReason = computed(() => composeBlockReason(dialog.value, state.user))
const length = computed(() => charCount(normalizeBody(text.value)))
const tooLong = computed(() => length.value > MAX_MESSAGE_LENGTH)
const canSend = computed(() => dialog.value && !blockReason.value && length.value > 0 && !tooLong.value)
const reasonLength = computed(() => charCount(reason.value.trim()))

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
  menuOpen.value = false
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

/* --- меню: блокировка и жалоба --- */

function openModal(kind) {
  menuOpen.value = false
  modalError.value = ''
  reason.value = ''
  modal.value = kind
  // autofocus не срабатывает у элементов, добавленных позже; в подтверждении фокус — на «Отмена»
  nextTick(() => (kind === 'report' ? reasonInput.value : modalCancel.value)?.focus())
}

function closeModal() {
  if (modalBusy.value) return
  modal.value = ''
}

async function confirmBlock() {
  if (modalBusy.value) return
  modalBusy.value = true
  modalError.value = ''
  try {
    await setBlocked(modal.value === 'block')
    modal.value = ''
  } catch (e) {
    modalError.value = chatError(e)
  } finally {
    modalBusy.value = false
  }
}

async function submitReport() {
  if (modalBusy.value) return
  const value = reason.value.trim()
  if (!value) {
    modalError.value = 'Опишите, что не так'
    return
  }
  if (reasonLength.value > MAX_REPORT_LENGTH) {
    modalError.value = `Текст жалобы не длиннее ${MAX_REPORT_LENGTH} символов`
    return
  }
  modalBusy.value = true
  modalError.value = ''
  try {
    const res = await reportDialog(value)
    modal.value = ''
    notice.value = res.attached
      ? `Жалоба отправлена. Администратор увидит последние сообщения (${res.attached}) и разберётся.`
      : 'Жалоба отправлена. Администратор разберётся.'
  } catch (e) {
    modalError.value = chatError(e)
  } finally {
    modalBusy.value = false
  }
}

// Переключились на другой диалог — сбрасываем всё, что относилось к прошлому
watch(
  () => dialog.value?.id,
  () => {
    text.value = ''
    notice.value = ''
    menuOpen.value = false
    modal.value = ''
    firstId = lastId = null
  }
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
      <span class="muted small">@{{ dialog.peer.username }}</span>
    </router-link>
    <div v-else class="chat-peer">
      <b>{{ chat.opening ? 'Открываем диалог…' : 'Диалог' }}</b>
    </div>
    <div v-if="dialog" class="chat-menu">
      <button class="chat-icon-button" type="button" aria-label="Действия с диалогом" :aria-expanded="menuOpen" @click="menuOpen = !menuOpen">⋯</button>
      <div v-if="menuOpen" class="chat-menu-list" role="menu">
        <button v-if="!dialog.blockedByMe" type="button" role="menuitem" @click="openModal('block')">Заблокировать</button>
        <button v-else type="button" role="menuitem" @click="openModal('unblock')">Разблокировать</button>
        <button type="button" role="menuitem" class="danger" @click="openModal('report')">Пожаловаться</button>
      </div>
    </div>
    <button class="chat-icon-button" type="button" aria-label="Закрыть чат" @click="closeChat">×</button>
  </header>

  <div v-if="chat.openError" class="chat-empty">
    <div class="error">{{ chat.openError }}</div>
    <button class="link small" type="button" @click="backToList">← К диалогам</button>
  </div>

  <template v-else>
    <div ref="list" class="chat-messages" aria-live="polite" @scroll.passive="onScroll" @click="menuOpen = false">
      <div v-if="chat.olderLoading" class="chat-older muted small">Загружаем ранние сообщения…</div>
      <button v-else-if="chat.hasMore" class="chat-older link small" type="button" @click="loadOlder">Показать ранние сообщения</button>
      <div v-if="chat.messagesError" class="error chat-inline-error">{{ chat.messagesError }}</div>
      <div v-if="(chat.messagesLoading || chat.opening) && !chat.messages.length" class="chat-empty muted">Загрузка…</div>
      <div v-else-if="!chat.messages.length && !chat.outbox.length && !chat.messagesError" class="chat-empty muted">
        Сообщений пока нет. Напишите первым!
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

    <div v-if="notice" class="chat-notice success">
      {{ notice }}
      <button class="chat-icon-button small" type="button" aria-label="Скрыть" @click="notice = ''">×</button>
    </div>

    <div v-if="blockReason" class="chat-blocked">
      {{ blockReason }}
      <button v-if="dialog && dialog.blockedByMe" class="link small" type="button" @click="openModal('unblock')">Разблокировать</button>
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

  <div v-if="modal" class="chat-modal-backdrop" @click.self="closeModal">
    <form
      v-if="modal === 'report'"
      class="chat-modal"
      role="dialog"
      aria-modal="true"
      aria-label="Пожаловаться"
      @submit.prevent="submitReport"
      @keydown.esc.stop="closeModal"
    >
      <h3>Пожаловаться на переписку</h3>
      <p class="muted small">
        К жалобе прикрепятся последние сообщения этого диалога. Администратор прочитает их, только чтобы разобраться с жалобой.
      </p>
      <label class="field">
        Что случилось
        <textarea ref="reasonInput" v-model="reason" rows="4" maxlength="600"></textarea>
      </label>
      <div class="chat-counter small" :class="{ over: reasonLength > MAX_REPORT_LENGTH }">{{ reasonLength }} / {{ MAX_REPORT_LENGTH }}</div>
      <div v-if="modalError" class="error">{{ modalError }}</div>
      <div class="chat-modal-actions">
        <button type="button" class="button small light" :disabled="modalBusy" @click="closeModal">Отмена</button>
        <button type="submit" class="button small danger" :disabled="modalBusy">{{ modalBusy ? 'Отправляем…' : 'Отправить жалобу' }}</button>
      </div>
    </form>

    <form
      v-else
      class="chat-modal"
      role="dialog"
      aria-modal="true"
      :aria-label="modal === 'block' ? 'Заблокировать' : 'Разблокировать'"
      @submit.prevent="confirmBlock"
      @keydown.esc.stop="closeModal"
    >
      <h3>{{ modal === 'block' ? `Заблокировать ${peerName}?` : `Разблокировать ${peerName}?` }}</h3>
      <p class="muted small">
        {{
          modal === 'block'
            ? 'Пока блокировка включена, ни вы, ни собеседник не сможете писать в этот диалог. Разблокировать можно в любой момент.'
            : 'Вы снова сможете переписываться в этом диалоге.'
        }}
      </p>
      <div v-if="modalError" class="error">{{ modalError }}</div>
      <div class="chat-modal-actions">
        <button ref="modalCancel" type="button" class="button small light" :disabled="modalBusy" @click="closeModal">Отмена</button>
        <button type="submit" class="button small" :class="{ danger: modal === 'block' }" :disabled="modalBusy">
          {{ modalBusy ? 'Подождите…' : modal === 'block' ? 'Заблокировать' : 'Разблокировать' }}
        </button>
      </div>
    </form>
  </div>
</template>
