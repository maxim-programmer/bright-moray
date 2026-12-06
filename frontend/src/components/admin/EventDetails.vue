<script setup>
import { computed } from 'vue'
import { eventDetails } from '../../views/admin/format'
import { eventNames } from '../../store'

// Подробности события журнала: по строке на факт, обычным текстом
const props = defineProps({ event: { type: Object, required: true } })
const lines = computed(() => eventDetails(props.event, eventNames))
</script>

<template>
  <ul v-if="lines.length" class="event-details">
    <li v-for="(line, i) in lines" :key="i">{{ line }}</li>
  </ul>
  <span v-else class="muted">—</span>
</template>
