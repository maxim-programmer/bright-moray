<script setup>
import { ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import ComplaintDetails from '../components/complaints/ComplaintDetails.vue'
import { api } from '../api'
import { handleApiError } from '../store'

// Жалоба глазами автора (всё, включая доказательства) или того, на кого пожаловались (без описания).
const route = useRoute()
const complaint = ref(null)
const error = ref('')
const loading = ref(true)

async function load() {
  loading.value = true
  error.value = ''
  try {
    complaint.value = await api.complaint(route.params.id)
  } catch (e) {
    complaint.value = null
    error.value = e.status === 404 ? 'Жалоба не найдена' : handleApiError(e)
  } finally {
    loading.value = false
  }
}

// переход по уведомлению с одной жалобы на другую не пересоздаёт компонент
watch(() => route.params.id, (id) => id && load(), { immediate: true })
</script>

<template>
  <div class="narrow-page">
    <router-link to="/complaints" class="link">← Все жалобы</router-link>
    <div v-if="loading && !complaint" class="muted">Загрузка…</div>
    <div v-else-if="error"><h1>{{ error }}</h1></div>
    <ComplaintDetails v-else-if="complaint" :complaint="complaint" />
  </div>
</template>
