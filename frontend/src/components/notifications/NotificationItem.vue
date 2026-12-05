<script setup>
import { computed } from 'vue'
import { state } from '../../store'
import { noteTime, noteTone } from '../../notificationsUtil'

const props = defineProps({
  note: { type: Object, required: true },
  compact: { type: Boolean, default: false } // во всплывающей подсказке время не показываем
})
defineEmits(['pick'])

const tone = computed(() => noteTone(props.note.type))
</script>

<template>
  <button
    class="notif-item"
    :class="['tone-' + tone, { unread: !note.read, compact }]"
    type="button"
    @click="$emit('pick', note)"
  >
    <span class="notif-dot" aria-hidden="true"></span>
    <span class="notif-text">
      <span class="notif-title">
        {{ note.title }}
        <span v-if="note.count > 1" class="notif-count">×{{ note.count }}</span>
      </span>
      <span class="notif-body">{{ note.body }}</span>
      <span v-if="!compact" class="notif-time">{{ noteTime(note.updatedAt, state.now) }}</span>
    </span>
  </button>
</template>
