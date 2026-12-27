<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import ComplaintDetails from '../../components/complaints/ComplaintDetails.vue'
import ComplaintMessages from '../../components/complaints/ComplaintMessages.vue'
import { adminApi } from '../../api'
import { FREEZE_TERMS } from '../../rating'
import { useLoader, useAction } from './useAdmin'

// Карточка жалобы с доказательствами и решением. Последствия принятой жалобы применяет сервер в той же
// транзакции: «не вышел на связь» срывает сделку (минус за срыв), остальные — минус за подтверждённую жалобу;
// по выбору — заморозка или блокировка. Обе стороны получают уведомление с комментарием.
const route = useRoute()
const id = computed(() => Number(route.params.id))

const complaint = ref(null)
const notFound = ref(false)
const loader = useLoader(() => adminApi.complaint(id.value))

async function refresh() {
  const data = await loader.run()
  if (data) complaint.value = data
  else if (loader.status.value === 404) notFound.value = true
}

const isOpen = computed(() => complaint.value?.status === 'open')

/* --- переписка по жалобе на общение: открывается осознанно, каждое чтение сервер пишет в журнал --- */

const PAGE = 50
const evidence = ref(null) // прикреплённые сообщения после загрузки
const dialog = ref(null) // { messages, hasMore } — вся переписка до жалобы, пока та не рассмотрена
const loadEvidence = useLoader(() => adminApi.complaintEvidence(id.value))
const loadDialog = useLoader((before) => adminApi.complaintDialog(id.value, { before, limit: PAGE }))

async function showEvidence() {
  const data = await loadEvidence.run()
  if (data) evidence.value = data.messages
}

async function showDialog(older = false) {
  const data = await loadDialog.run(older ? dialog.value.messages[0]?.id : undefined)
  if (!data) {
    if (loadDialog.status.value === 409) refresh() // жалобу успели рассмотреть
    return
  }
  dialog.value = older ? { messages: [...data.messages, ...dialog.value.messages], hasMore: data.hasMore } : data
}

/* --- решение --- */

const decision = ref('accept')
const comment = ref('')
const penalty = ref(true)
const sanction = ref('')
const freezeDays = ref(7) // 0 — бессрочно
const action = useAction()

const penaltyHint = computed(() =>
  complaint.value?.type === 'no_contact'
    ? 'Сделка по лоту будет признана сорванной: минус за срыв сделки (если она ещё не закрыта), иначе — за подтверждённую жалобу.'
    : 'Минус за подтверждённую жалобу — по настройкам рейтинга.'
)

const submitText = computed(() => {
  if (action.busy.value) return 'Подождите…'
  if (decision.value === 'reject') return 'Отклонить жалобу'
  return sanction.value === 'block' ? 'Принять и заблокировать' : 'Принять жалобу'
})

async function resolve() {
  const data = { decision: decision.value, comment: comment.value.trim() }
  if (decision.value === 'accept') {
    data.penalty = penalty.value
    data.sanction = sanction.value
    if (sanction.value === 'freeze' && freezeDays.value > 0) data.freezeDays = freezeDays.value
  }
  const res = await action.exec(() => adminApi.resolveComplaint(id.value, data))
  if (!res) {
    refresh() // 409 already_resolved: жалобу рассмотрел другой администратор — показываем его решение
    return
  }
  complaint.value = res
  dialog.value = null // вся переписка рассмотренной жалобы недоступна
  comment.value = ''
}

onMounted(refresh)
</script>

<template>
  <router-link to="/admin/complaints" class="admin-link">← К списку жалоб</router-link>

  <div v-if="notFound" class="admin-card"><h2>Жалоба не найдена</h2></div>
  <div v-else-if="loader.error.value && !complaint" class="error">{{ loader.error.value }}</div>
  <div v-else-if="!complaint" class="muted">Загрузка…</div>

  <template v-else>
    <ComplaintDetails :complaint="complaint" admin />
    <p class="muted small">
      <router-link :to="{ path: '/admin/complaints', query: { userId: complaint.target.id, status: '' } }" class="admin-link">
        Все жалобы {{ complaint.target.username }}
      </router-link>
      ·
      <router-link :to="'/admin/users/' + complaint.target.id" class="admin-link">карточка пользователя (рейтинг, заморозка)</router-link>
    </p>

    <div v-if="complaint.category === 'chat'" class="admin-card">
      <h2>Переписка</h2>
      <p class="muted small">
        Каждый просмотр записывается в журнал событий: кто читал, по какой жалобе и сколько сообщений.
      </p>
      <div class="admin-actions">
        <button class="button small" type="button" :disabled="loadEvidence.loading.value" @click="showEvidence">
          Показать приложенные сообщения ({{ complaint.messagesCount }})
        </button>
        <button v-if="isOpen" class="button small light" type="button" :disabled="loadDialog.loading.value" @click="showDialog(false)">
          Открыть всю переписку до жалобы
        </button>
      </div>
      <div v-if="loadEvidence.error.value" class="error">{{ loadEvidence.error.value }}</div>
      <div v-if="loadDialog.error.value" class="error">{{ loadDialog.error.value }}</div>
      <template v-if="evidence">
        <h3 class="chart-heading">Приложено к жалобе</h3>
        <ComplaintMessages :messages="evidence" :complaint="complaint" admin />
      </template>
      <template v-if="dialog">
        <h3 class="chart-heading">Вся переписка до жалобы</h3>
        <button v-if="dialog.hasMore" class="button small light" type="button" :disabled="loadDialog.loading.value" @click="showDialog(true)">
          Показать более ранние
        </button>
        <ComplaintMessages :messages="dialog.messages" :complaint="complaint" admin />
      </template>
    </div>

    <form v-if="isOpen" class="admin-card" @submit.prevent="resolve">
      <h2>Решение</h2>
      <label class="radio-row"><input v-model="decision" type="radio" value="accept" /> Принять: нарушение подтверждено</label>
      <label class="radio-row"><input v-model="decision" type="radio" value="reject" /> Отклонить жалобу</label>

      <template v-if="decision === 'accept'">
        <label class="radio-row">
          <input v-model="penalty" type="checkbox" /> Списать рейтинг у {{ complaint.target.username }}
        </label>
        <p class="muted small">{{ penaltyHint }}</p>
        <label class="field">
          Дополнительно
          <select v-model="sanction">
            <option value="">Без санкций</option>
            <option value="freeze">Заморозить аккаунт</option>
            <option value="block">Заблокировать аккаунт</option>
          </select>
        </label>
        <label v-if="sanction === 'freeze'" class="field">
          Срок заморозки
          <select v-model.number="freezeDays">
            <option v-for="t in FREEZE_TERMS" :key="t.days" :value="t.days">{{ t.name }}</option>
            <option :value="0">Бессрочно</option>
          </select>
        </label>
      </template>

      <label class="field">
        Комментарий
        <textarea v-model="comment" rows="3" maxlength="1000" required
          placeholder="Его увидят обе стороны в уведомлении и на странице жалобы"></textarea>
      </label>
      <div v-if="action.error.value" class="error">{{ action.error.value }}</div>
      <div class="admin-actions">
        <button class="button" :class="{ danger: decision === 'accept' }" type="submit" :disabled="action.busy.value || !comment.trim()">
          {{ submitText }}
        </button>
      </div>
    </form>
  </template>
</template>
