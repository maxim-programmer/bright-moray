<script setup>
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { useRouter } from 'vue-router'
import { notifications, loadNotifications, readAllNotifications, followNote } from '../../notifications'
import { badgeCount } from '../../notificationsUtil'
import NotificationItem from './NotificationItem.vue'

const router = useRouter()
const open = ref(false)
const root = ref(null)

function toggle() {
  open.value = !open.value
  if (open.value && !notifications.loaded) loadNotifications()
}

function close() {
  open.value = false
}

function pick(note) {
  close()
  followNote(note, router)
}

// клик мимо панели и Esc закрывают её
function onDocClick(e) {
  if (open.value && root.value && !root.value.contains(e.target)) close()
}
function onKey(e) {
  if (e.key === 'Escape') close()
}
onMounted(() => {
  document.addEventListener('click', onDocClick)
  document.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  document.removeEventListener('click', onDocClick)
  document.removeEventListener('keydown', onKey)
})
</script>

<template>
  <div ref="root" class="notif">
    <button
      class="notif-bell"
      type="button"
      :aria-label="notifications.unread ? `Уведомления: ${notifications.unread} непрочитанных` : 'Уведомления'"
      :aria-expanded="open"
      @click="toggle"
    >
      <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9" />
        <path d="M10.3 21a1.94 1.94 0 0 0 3.4 0" />
      </svg>
      <span v-if="notifications.unread" class="notif-badge">{{ badgeCount(notifications.unread) }}</span>
    </button>

    <div v-if="open" class="notif-panel" role="dialog" aria-label="Уведомления">
      <div class="notif-head">
        <b>Уведомления</b>
        <button v-if="notifications.unread" class="link notif-head-action" type="button" @click="readAllNotifications()">
          Прочитать все
        </button>
      </div>

      <div class="notif-list">
        <div v-if="notifications.error" class="notif-empty error-text">
          {{ notifications.error }}
          <button class="link" type="button" @click="loadNotifications()">Повторить</button>
        </div>
        <div v-else-if="notifications.loaded && !notifications.list.length" class="notif-empty muted">
          Пока уведомлений нет
        </div>
        <NotificationItem v-for="note in notifications.list" :key="note.id" :note="note" @pick="pick" />
        <div v-if="notifications.loading" class="notif-empty muted">Загрузка…</div>
        <button
          v-else-if="notifications.hasMore"
          class="notif-more"
          type="button"
          @click="loadNotifications(true)"
        >
          Показать ещё
        </button>
      </div>

      <router-link to="/settings#notifications" class="notif-foot" @click="close">Настроить уведомления</router-link>
    </div>
  </div>
</template>
