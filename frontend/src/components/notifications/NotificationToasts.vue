<script setup>
import { useRouter } from 'vue-router'
import { notifications, dismissToast, followNote } from '../../notifications'
import NotificationItem from './NotificationItem.vue'

const router = useRouter()

function pick(toast) {
  dismissToast(toast.key)
  followNote(toast.note, router)
}
</script>

<template>
  <div class="notif-toasts" aria-live="polite">
    <TransitionGroup name="notif-toast">
      <div v-for="toast in notifications.toasts" :key="toast.key" class="notif-toast">
        <NotificationItem :note="toast.note" compact @pick="pick(toast)" />
        <button class="notif-toast-close" type="button" aria-label="Закрыть" @click="dismissToast(toast.key)">×</button>
      </div>
    </TransitionGroup>
  </div>
</template>
