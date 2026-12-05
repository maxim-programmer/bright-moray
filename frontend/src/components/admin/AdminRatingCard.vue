<script setup>
import { ref, watch, onMounted } from 'vue'
import { adminApi } from '../../api'
import { freezeTermText, ratingReserve, FREEZE_TERMS as TERMS } from '../../rating'
import RatingHistory from '../rating/RatingHistory.vue'
import { useLoader, useAction } from '../../views/admin/useAdmin'

// Рейтинг пользователя в админ-панели: правила, ручное изменение с причиной, срок заморозки и история
const props = defineProps({
  user: { type: Object, required: true } // AdminUser
})
const emit = defineEmits(['changed']) // пользователь изменился (рейтинг, заморозка) — карточку надо перечитать

const PAGE = 10

const info = ref(null)
const history = ref([])
const loader = useLoader((params) => adminApi.userRating(props.user.id, params))
const adjust = useAction()
const term = useAction()
const delta = ref('')
const reason = ref('')
const termDays = ref('7')
const done = ref('')

async function load(more = false) {
  const data = await loader.run({ limit: PAGE, offset: more ? history.value.length : 0 })
  if (!data) return
  info.value = data
  history.value = more ? [...history.value, ...data.history.filter((c) => !history.value.some((h) => h.id === c.id))] : data.history
}
onMounted(load)
watch(() => [props.user.rating, props.user.frozen, props.user.frozenUntil], () => load())

async function submitAdjust() {
  done.value = ''
  const d = Number(delta.value)
  if (!Number.isInteger(d) || d === 0) {
    adjust.error.value = 'Изменение — целое число, не ноль (например, 3 или −2)'
    return
  }
  if (!reason.value.trim()) {
    adjust.error.value = 'Укажите причину'
    return
  }
  const updated = await adjust.exec(() => adminApi.adjustRating(props.user.id, d, reason.value.trim()))
  if (updated) {
    delta.value = ''
    reason.value = ''
    done.value = 'Рейтинг изменён'
    emit('changed')
  }
}

async function submitTerm() {
  done.value = ''
  const body = termDays.value ? { days: Number(termDays.value) } : {}
  const updated = await term.exec(() => adminApi.freezeTerm(props.user.id, body))
  if (updated) {
    done.value = 'Срок заморозки сохранён'
    emit('changed')
  }
}
</script>

<template>
  <div class="admin-card">
    <h2>Рейтинг</h2>
    <div v-if="loader.error.value" class="error">{{ loader.error.value }}</div>
    <template v-if="info">
      <dl class="kv">
        <dt>Текущий рейтинг</dt>
        <dd>
          <b>{{ info.rating }}</b>
          <span class="muted"> · порог заморозки: ниже {{ info.freezeBelow }} (запас {{ ratingReserve(info.rating, info.freezeBelow) }})</span>
        </dd>
        <template v-if="info.frozen">
          <dt>Заморозка</dt>
          <dd>
            {{ info.frozenAuto ? 'автоматически из-за рейтинга' : 'администратором' }}, {{ freezeTermText(info.frozenUntil) }}
          </dd>
        </template>
      </dl>

      <form v-if="info.frozen" class="admin-inline-form" @submit.prevent="submitTerm">
        <label class="field">
          Срок заморозки
          <select v-model="termDays">
            <option v-for="t in TERMS" :key="t.days" :value="String(t.days)">{{ t.name }} от текущего момента</option>
            <option value="">Бессрочно (до решения администратора)</option>
          </select>
        </label>
        <button class="button" type="submit" :disabled="term.busy.value">Назначить срок</button>
        <div v-if="term.error.value" class="error">{{ term.error.value }}</div>
      </form>

      <form v-if="user.role !== 'admin'" class="admin-inline-form" @submit.prevent="submitAdjust">
        <label class="field narrow-field">
          Изменить на
          <input v-model="delta" type="number" step="1" placeholder="+3 или −2" />
        </label>
        <label class="field grow-field">
          Причина
          <input v-model="reason" type="text" maxlength="1000" placeholder="Например: подтверждённое нарушение правил" />
        </label>
        <button class="button" type="submit" :disabled="adjust.busy.value">Изменить рейтинг</button>
        <div v-if="adjust.error.value" class="error">{{ adjust.error.value }}</div>
      </form>
      <div v-if="done" class="success">{{ done }}</div>

      <h3 class="chart-heading">История изменений</h3>
      <div v-if="history.length === 0" class="muted">Изменений пока не было.</div>
      <RatingHistory v-else :history="history" admin />
      <button v-if="history.length < info.total" class="link" type="button" :disabled="loader.loading.value" @click="load(true)">
        Показать ещё
      </button>
    </template>
  </div>
</template>
