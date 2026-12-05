<script setup>
import { ref, onMounted } from 'vue'
import Pagination from '../components/Pagination.vue'
import { api } from '../api'
import { state, handleApiError, formatDate } from '../store'
import { complaintStatusText, complaintStatusClass, complaintOutcome } from '../complaints'

// Мои жалобы: поданные мной и поданные на меня. Подать жалобу можно со страницы завершённого лота.
const complaints = ref([])
const page = ref(1)
const totalPages = ref(1)
const loading = ref(true)
const error = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    const data = await api.myComplaints({ page: page.value })
    complaints.value = data.complaints
    totalPages.value = data.totalPages
  } catch (e) {
    error.value = handleApiError(e)
  } finally {
    loading.value = false
  }
}

function goTo(p) {
  page.value = p
  load()
}

onMounted(load)
</script>

<template>
  <div class="narrow-page">
    <h1>Жалобы</h1>
    <p class="muted">
      Пожаловаться на продавца или участника торгов можно на странице лота после окончания аукциона —
      одна жалоба на лот. Здесь — ваши жалобы и жалобы на вас с решениями администратора.
    </p>
    <div v-if="error" class="error">{{ error }}</div>
    <div v-else-if="loading && !complaints.length" class="muted">Загрузка…</div>
    <div v-else-if="!complaints.length" class="muted">Жалоб нет.</div>
    <div v-else class="complaint-list">
      <router-link v-for="c in complaints" :key="c.id" :to="'/complaints/' + c.id" class="complaint-row">
        <span class="title">
          {{ c.author.id === state.user.id ? 'Ваша жалоба на ' + c.target.username : 'Жалоба на вас' }}
          · {{ c.typeLabel }}
        </span>
        <span class="pill" :class="complaintStatusClass(c.status)">{{ complaintStatusText(c.status) }}</span>
        <span class="sub muted small">
          Лот «{{ c.lotTitle }}» · {{ formatDate(c.createdAt) }}
          <template v-if="c.status !== 'open'"> · {{ complaintOutcome(c, formatDate) }}</template>
        </span>
      </router-link>
    </div>
    <Pagination :page="page" :total-pages="totalPages" @change="goTo" />
  </div>
</template>
