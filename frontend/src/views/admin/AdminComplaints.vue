<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Pagination from '../../components/Pagination.vue'
import UserPicker from '../../components/admin/UserPicker.vue'
import { vStack } from '../../components/admin/stackTable'
import { adminApi } from '../../api'
import { formatDate } from '../../store'
import { COMPLAINT_STATUSES, COMPLAINT_CATEGORIES, categoryLabel, complaintStatusText, complaintStatusClass } from '../../complaints'
import { useLoader } from './useAdmin'

// Очередь всех жалоб на пользователей. Нерассмотренные — по очереди (старые сверху).
const route = useRoute()
const router = useRouter()
const pickQuery = (v, ok) => (typeof v === 'string' && ok(v) ? v : '')
const status = ref(route.query.status === undefined ? 'open' : pickQuery(route.query.status, (v) => COMPLAINT_STATUSES.some((s) => s.id === v)))
const category = ref(pickQuery(route.query.category, (v) => COMPLAINT_CATEGORIES.some((c) => c.id === v)))
// причины свои у каждой категории; у «Прочего» выбирать не из чего
const types = computed(() => COMPLAINT_CATEGORIES.find((c) => c.id === category.value)?.types || [])
const type = ref(pickQuery(route.query.type, (v) => types.value.some((t) => t.type === v)))
const userId = ref(pickQuery(route.query.userId, (v) => /^\d+$/.test(v)))
const page = ref(1)
const complaints = ref([])
const total = ref(0)
const totalPages = ref(1)

const loader = useLoader(() =>
  adminApi.complaints({ status: status.value, category: category.value, type: type.value, userId: userId.value, page: page.value })
)

async function load() {
  const data = await loader.run()
  if (!data) return
  complaints.value = data.complaints
  total.value = data.total
  totalPages.value = data.totalPages
}

// фильтры — в адресе: ссылку «жалобы пользователя» можно открыть из его карточки
function reload() {
  page.value = 1
  const query = {}
  if (status.value !== 'open') query.status = status.value
  if (category.value) query.category = category.value
  if (type.value) query.type = type.value
  if (userId.value) query.userId = userId.value
  router.replace({ query })
  load()
}

function pick(id) {
  status.value = id
  reload()
}

function pickCategory() {
  type.value = ''
  reload()
}

function pickUser(id) {
  userId.value = id ? String(id) : ''
  reload()
}

function goTo(p) {
  page.value = p
  load()
}

onMounted(load)
</script>

<template>
  <div class="sub-tabs">
    <button v-for="s in COMPLAINT_STATUSES" :key="s.id" type="button" :class="{ active: status === s.id }" @click="pick(s.id)">
      {{ s.name }}
    </button>
  </div>

  <div class="admin-bar">
    <label class="field">
      Категория
      <select v-model="category" @change="pickCategory">
        <option value="">Все</option>
        <option v-for="c in COMPLAINT_CATEGORIES" :key="c.id" :value="c.id">{{ c.label }}</option>
      </select>
    </label>
    <label v-if="types.length > 1" class="field">
      Причина
      <select v-model="type" @change="reload">
        <option value="">Любая</option>
        <option v-for="t in types" :key="t.type" :value="t.type">{{ t.label }}</option>
      </select>
    </label>
    <UserPicker :model-value="userId" label="Жалобы пользователя или на него" @update:model-value="pickUser" />
  </div>

  <p class="muted small">
    Принятая жалоба списывает рейтинг нарушителя, если вы не снимете эту отметку в решении. Там же можно
    назначить заморозку или блокировку.
  </p>

  <div v-if="loader.error.value" class="error">{{ loader.error.value }}</div>
  <p class="muted small">Найдено: {{ total }}</p>

  <div class="admin-table-wrap">
    <div v-if="!complaints.length && !loader.loading.value" class="admin-empty">Жалоб нет.</div>
    <table v-else v-stack class="admin-table">
      <thead>
        <tr>
          <th>№</th><th>Подана</th><th>Категория</th><th>Причина</th><th>Кто</th><th>На кого</th><th>Лот</th>
          <th class="num">Доказательства</th><th>Статус</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="c in complaints" :key="c.id">
          <td><router-link :to="'/admin/complaints/' + c.id" class="admin-link">{{ c.id }}</router-link></td>
          <td class="nowrap">{{ formatDate(c.createdAt) }}</td>
          <td>{{ categoryLabel(c.category) }}</td>
          <td><router-link :to="'/admin/complaints/' + c.id" class="admin-link">{{ c.typeLabel }}</router-link></td>
          <td><router-link :to="'/admin/users/' + c.author.id" class="admin-link">{{ c.author.username }}</router-link></td>
          <td><router-link :to="'/admin/users/' + c.target.id" class="admin-link">{{ c.target.username }}</router-link></td>
          <td class="details">
            <router-link v-if="c.lotId" :to="'/admin/auctions/' + c.lotId" class="admin-link">{{ c.lotTitle }}</router-link>
            <template v-else>—</template>
          </td>
          <td class="num">{{ c.messagesCount ? c.messagesCount + ' сообщ.' : '—' }}</td>
          <td><span class="pill" :class="complaintStatusClass(c.status)">{{ complaintStatusText(c.status) }}</span></td>
        </tr>
      </tbody>
    </table>
  </div>
  <Pagination :page="page" :total-pages="totalPages" @change="goTo" />
</template>
