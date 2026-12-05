<script setup>
import { ref, onMounted, nextTick, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../../api'
import { state, handleApiError } from '../../store'
import { ratingReserve, freezeTermText } from '../../rating'
import RatingHistory from './RatingHistory.vue'

const PAGE = 10
const route = useRoute()
const root = ref(null)
const info = ref(null)
const history = ref([])
const loading = ref(true)
const more = ref(false)
const error = ref('')

async function load(next = false) {
  error.value = ''
  if (next) more.value = true
  try {
    const data = await api.myRating({ limit: PAGE, offset: next ? history.value.length : 0 })
    info.value = data
    history.value = next ? [...history.value, ...data.history.filter((c) => !history.value.some((h) => h.id === c.id))] : data.history
  } catch (e) {
    error.value = handleApiError(e)
  } finally {
    loading.value = false
    more.value = false
  }
}

onMounted(async () => {
  await load()
  if (route.hash === '#rating') {
    await nextTick()
    root.value?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }
})

// рейтинг изменился (пришло уведомление, store перечитал пользователя) — обновляем историю
watch(
  () => state.user && state.user.rating,
  (now, before) => {
    if (before !== undefined && now !== before) load()
  }
)
</script>

<template>
  <section id="rating" ref="root" class="rating-panel">
    <div class="column-head">
      <h2>Рейтинг</h2>
    </div>
    <div v-if="loading" class="muted">Загрузка…</div>
    <div v-else-if="error" class="error">{{ error }}</div>
    <template v-else-if="info">
      <div class="rating-summary">
        <div class="rating-big" :class="{ low: info.frozen || ratingReserve(info.rating, info.freezeBelow) <= 0 }">
          {{ info.rating }}
        </div>
        <div class="rating-rules">
          <div>
            <b>+{{ info.dealReward }}</b> за каждую состоявшуюся сделку (подтверждают обе стороны),
            <b>−{{ info.dealPenalty }}</b> за сорванную сделку и <b>−{{ info.complaintPenalty }}</b> за подтверждённую жалобу.
          </div>
          <div v-if="info.frozen" class="rating-warn">
            Аккаунт заморожен {{ freezeTermText(info.frozenUntil) }}.
            <template v-if="info.frozenReason">Причина: {{ info.frozenReason }}</template>
          </div>
          <div v-else class="muted">
            Если рейтинг опустится ниже {{ info.freezeBelow }}, аккаунт будет заморожен автоматически
            (запас: {{ ratingReserve(info.rating, info.freezeBelow) }}).
          </div>
        </div>
      </div>
      <div v-if="history.length === 0" class="muted">Изменений рейтинга пока не было.</div>
      <RatingHistory v-else :history="history" />
      <button v-if="history.length < info.total" class="link" type="button" :disabled="more" @click="load(true)">
        Показать ещё
      </button>
    </template>
  </section>
</template>
