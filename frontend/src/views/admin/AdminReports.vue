<script setup>
import { ref, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Pagination from '../../components/Pagination.vue'
import UserPicker from '../../components/admin/UserPicker.vue'
import { vStack } from '../../components/admin/stackTable'
import { adminApi } from '../../api'
import { formatDate } from '../../store'
import { REPORT_STATUSES, reportStatusText, reportStatusClass } from './reports'
import { useLoader } from './useAdmin'

// Жалобы на переписку в чате. Список и карточка жалобы текста переписки не содержат и в журнал не пишутся.

const route = useRoute()
const router = useRouter()
const validStatus = (v) => REPORT_STATUSES.some((s) => s.id === v)
const status = ref(validStatus(route.query.status) ? route.query.status : 'open')
const userId = ref(/^\d+$/.test(String(route.query.userId || '')) ? String(route.query.userId) : '')
const page = ref(1)
const reports = ref([])
const total = ref(0)
const totalPages = ref(1)

const loader = useLoader(() => adminApi.chatReports({ status: status.value, userId: userId.value, page: page.value }))

async function load() {
  const data = await loader.run()
  if (!data) return
  reports.value = data.reports
  total.value = data.total
  totalPages.value = data.totalPages
}

// Фильтры — в адресе, чтобы ссылку «Жалобы на пользователя» можно было открыть из его карточки
function syncQuery() {
  const query = {}
  if (status.value !== 'open') query.status = status.value
  if (userId.value) query.userId = userId.value
  router.replace({ query })
}

function reload() {
  page.value = 1
  syncQuery()
  load()
}

function pick(id) {
  status.value = id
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

const short = (s) => (s.length > 120 ? s.slice(0, 117) + '…' : s)

onMounted(load)
</script>

<template>
  <div class="sub-tabs">
    <button v-for="s in REPORT_STATUSES" :key="s.id" type="button" :class="{ active: status === s.id }" @click="pick(s.id)">
      {{ s.name }}
    </button>
  </div>

  <div class="admin-bar">
    <UserPicker :model-value="userId" label="Жалобы на пользователя" @update:model-value="pickUser" />
  </div>

  <p class="muted small">
    Переписку можно прочитать только из карточки жалобы. Каждое чтение записывается в журнал событий.
  </p>

  <div v-if="loader.error.value" class="error">{{ loader.error.value }}</div>
  <p class="muted small">Найдено: {{ total }}</p>

  <div class="admin-table-wrap">
    <div v-if="!reports.length && !loader.loading.value" class="admin-empty">Жалоб нет.</div>
    <table v-else v-stack class="admin-table">
      <thead>
        <tr>
          <th>№</th><th>Подана</th><th>Кто пожаловался</th><th>На кого</th><th>Причина</th>
          <th class="num">Сообщений</th><th>Статус</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="r in reports" :key="r.id">
          <td><router-link :to="'/admin/reports/' + r.id" class="admin-link">{{ r.id }}</router-link></td>
          <td class="nowrap">{{ formatDate(r.createdAt) }}</td>
          <td><router-link :to="'/admin/users/' + r.reporter.id" class="admin-link">{{ r.reporter.username }}</router-link></td>
          <td><router-link :to="'/admin/users/' + r.reported.id" class="admin-link">{{ r.reported.username }}</router-link></td>
          <td class="details">
            <router-link :to="'/admin/reports/' + r.id" class="admin-link">{{ short(r.reason) }}</router-link>
          </td>
          <td class="num">{{ r.attached }}</td>
          <td><span class="pill" :class="reportStatusClass(r.status)">{{ reportStatusText(r.status) }}</span></td>
        </tr>
      </tbody>
    </table>
  </div>
  <Pagination :page="page" :total-pages="totalPages" @change="goTo" />
</template>
