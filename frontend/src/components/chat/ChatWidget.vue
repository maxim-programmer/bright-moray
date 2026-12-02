<script setup>
import { ref, computed, watch, onUnmounted, nextTick } from 'vue'
import { api } from '../../api'
import { state } from '../../store'
import { chat, toggleChat, closeChat, openDialog, loadDialogs, chatError } from '../../chat'
import { badgeText, previewText, formatChatTime } from '../../chatUtil'
import ChatConversation from './ChatConversation.vue'

// Плавающая кнопка чата справа снизу и окно: диалоги, поиск людей своего общежития, переписка.

const tab = ref('dialogs') // 'dialogs' | 'people'
const query = ref('')
const people = ref([])
const peopleLoading = ref(false)
const peopleError = ref('')
const peopleLoaded = ref(false)
let searchTimer
let searchSeq = 0

const badge = computed(() => badgeText(chat.unread))
const me = computed(() => state.user?.id)

async function searchPeople() {
  clearTimeout(searchTimer)
  const seq = ++searchSeq
  peopleLoading.value = true
  peopleError.value = ''
  try {
    const { users } = await api.chatUsers(query.value.trim())
    if (seq !== searchSeq) return
    people.value = users
    peopleLoaded.value = true
  } catch (e) {
    if (seq === searchSeq) peopleError.value = chatError(e)
  } finally {
    if (seq === searchSeq) peopleLoading.value = false
  }
}

watch(query, () => {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(searchPeople, 350)
})

function setTab(name) {
  tab.value = name
  if (name === 'people' && !peopleLoaded.value) searchPeople()
  if (name === 'dialogs' && !chat.dialogsLoading) loadDialogs()
}

function writeTo(user) {
  openDialog(user.dialogId ? { dialogId: user.dialogId } : { userId: user.id })
}

// Новый пользователь — новые люди и диалоги: сбрасываем поиск
watch(
  () => state.user?.id,
  () => {
    tab.value = 'dialogs'
    query.value = ''
    people.value = []
    peopleLoaded.value = false
    searchSeq++
  }
)

const panel = ref(null)
watch(
  () => chat.open,
  async (open) => {
    if (!open) return
    await nextTick()
    panel.value?.focus()
  }
)

function onKeydown(e) {
  if (e.key === 'Escape') closeChat()
}

onUnmounted(() => clearTimeout(searchTimer))
</script>

<template>
  <div v-if="state.user" class="chat-widget">
    <section
      v-if="chat.open"
      ref="panel"
      class="chat-panel"
      role="dialog"
      aria-label="Сообщения"
      tabindex="-1"
      @keydown="onKeydown"
    >
      <ChatConversation v-if="chat.view === 'dialog'" />

      <template v-else>
        <header class="chat-head">
          <h2>Сообщения</h2>
          <button class="chat-icon-button" type="button" aria-label="Закрыть чат" @click="closeChat">×</button>
        </header>
        <div class="chat-tabs" role="tablist">
          <button type="button" role="tab" :aria-selected="tab === 'dialogs'" :class="{ active: tab === 'dialogs' }" @click="setTab('dialogs')">
            Диалоги
          </button>
          <button type="button" role="tab" :aria-selected="tab === 'people'" :class="{ active: tab === 'people' }" @click="setTab('people')">
            Найти соседа
          </button>
        </div>

        <div v-if="tab === 'dialogs'" class="chat-list">
          <div v-if="chat.dialogsError" class="error chat-inline-error">
            {{ chat.dialogsError }}
            <button class="link small" type="button" @click="loadDialogs">Повторить</button>
          </div>
          <div v-if="!chat.dialogsLoaded && chat.dialogsLoading" class="chat-empty muted">Загрузка…</div>
          <div v-else-if="chat.dialogsLoaded && !chat.dialogs.length" class="chat-empty muted">
            Диалогов пока нет. Найдите соседа по общежитию во вкладке «Найти соседа» — или дождитесь итогов аукциона:
            диалог с продавцом или победителем появится здесь сам.
          </div>
          <button
            v-for="d in chat.dialogs"
            :key="d.id"
            type="button"
            class="chat-dialog-item"
            :class="{ unread: d.unread > 0 }"
            @click="openDialog(d)"
          >
            <span class="chat-avatar" aria-hidden="true">{{ (d.peer.name || d.peer.username)[0] }}</span>
            <span class="chat-dialog-main">
              <span class="chat-dialog-top">
                <b class="chat-dialog-name">{{ d.peer.name || d.peer.username }}</b>
                <span class="chat-dialog-time muted">{{ d.lastMessage ? formatChatTime(d.lastMessage.createdAt, state.now) : '' }}</span>
              </span>
              <span class="chat-dialog-bottom">
                <span class="chat-dialog-preview">{{ previewText(d, me) }}</span>
                <span v-if="d.blockedByMe" class="chat-tag">заблокирован</span>
                <span v-if="d.unread > 0" class="chat-count" :aria-label="'Непрочитанных: ' + d.unread">{{ badgeText(d.unread) }}</span>
              </span>
            </span>
          </button>
        </div>

        <div v-else class="chat-list">
          <div class="chat-search">
            <input v-model="query" type="search" maxlength="100" placeholder="Имя или никнейм" aria-label="Поиск соседей по имени или никнейму" />
          </div>
          <p class="chat-note muted small">Написать можно жильцам своего общежития.</p>
          <div v-if="peopleError" class="error chat-inline-error">{{ peopleError }}</div>
          <div v-if="peopleLoading && !people.length" class="chat-empty muted">Ищем…</div>
          <div v-else-if="peopleLoaded && !people.length && !peopleError" class="chat-empty muted">Никого не нашли.</div>
          <button v-for="u in people" :key="u.id" type="button" class="chat-dialog-item" @click="writeTo(u)">
            <span class="chat-avatar" aria-hidden="true">{{ (u.name || u.username)[0] }}</span>
            <span class="chat-dialog-main">
              <b class="chat-dialog-name">{{ u.name || u.username }}</b>
              <span class="chat-dialog-preview muted">@{{ u.username }}</span>
            </span>
            <span class="chat-write">{{ u.dialogId ? 'Открыть' : 'Написать' }}</span>
          </button>
        </div>
      </template>
    </section>

    <button
      class="chat-fab"
      type="button"
      :aria-label="chat.open ? 'Закрыть чат' : badge ? `Сообщения, непрочитанных: ${chat.unread}` : 'Сообщения'"
      :aria-expanded="chat.open"
      @click="toggleChat"
    >
      <svg viewBox="0 0 24 24" width="26" height="26" aria-hidden="true">
        <path
          fill="currentColor"
          d="M4 3h16a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H8.4l-4.7 3.8A1 1 0 0 1 2 21V5a2 2 0 0 1 2-2zm2 5v2h12V8H6zm0 4v2h8v-2H6z"
        />
      </svg>
      <span v-if="badge" class="chat-badge">{{ badge }}</span>
    </button>
  </div>
</template>
