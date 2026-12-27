<script setup>
import { formatDate } from '../../store'

// Переписка в жалобе: сообщения автора — справа, того, на кого пожаловались, — слева.
const props = defineProps({
  messages: { type: Array, required: true },
  complaint: { type: Object, required: true },
  admin: { type: Boolean, default: false }
})

function sender(m) {
  const { author, target } = props.complaint
  if (m.senderId === author.id) return author.username
  if (m.senderId === target.id) return target.username
  return '№' + m.senderId
}

function side(m) {
  if (m.senderId == null) return 'system'
  return m.senderId === props.complaint.author.id ? 'author' : 'target'
}
</script>

<template>
  <ol class="complaint-chat">
    <li v-for="m in messages" :key="m.id" :class="side(m)">
      <div class="meta">
        <b v-if="m.senderId != null">{{ sender(m) }}</b>
        <span class="muted">{{ formatDate(m.createdAt) }}</span>
        <router-link v-if="m.lotId" :to="(admin ? '/admin/lots/' : '/lots/') + m.lotId" class="link">лот №{{ m.lotId }}</router-link>
      </div>
      <div class="complaint-text">{{ m.body }}</div>
    </li>
  </ol>
</template>
