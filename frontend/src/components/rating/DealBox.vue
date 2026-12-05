<script setup>
import { ref, computed } from 'vue'
import { api } from '../../api'
import { handleApiError, formatDate } from '../../store'
import { dealView } from '../../rating'

// Сделка по завершённому лоту глазами продавца или победителя (contact.deal из GET /lots/{id})
const props = defineProps({
  lotId: { type: Number, required: true },
  contact: { type: Object, required: true }
})
const emit = defineEmits(['changed'])

const busy = ref(false)
const error = ref('')
const view = computed(() => dealView(props.contact.deal, props.contact.role))

async function confirm() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const deal = await api.confirmDeal(props.lotId)
    emit('changed', deal)
  } catch (e) {
    error.value = handleApiError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="view" class="deal-box" :class="'tone-' + view.tone">
    <div class="deal-text">{{ view.text }}</div>
    <div v-if="contact.deal.autoConfirmAt && contact.deal.status === 'pending'" class="muted small">
      Если вторая сторона не ответит, сделка будет засчитана {{ formatDate(contact.deal.autoConfirmAt) }}
    </div>
    <div class="deal-actions">
      <button v-if="view.canConfirm" class="button small" type="button" :disabled="busy" @click="confirm">
        Сделка состоялась
      </button>
      <slot />
    </div>
    <div v-if="error" class="error">{{ error }}</div>
  </div>
</template>
