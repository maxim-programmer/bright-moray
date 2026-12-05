<script setup>
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import LotForm from '../components/LotForm.vue'
import { api } from '../api'
import { handleApiError } from '../store'
import { uploadAll, releasePreviews } from '../photos'

const router = useRouter()
const error = ref('')
const busy = ref(false)

async function submit({ fields, photos }) {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try {
    // файлы грузим только сейчас, чтобы на сервере не копились неиспользованные картинки;
    // уже загруженные не отправляются повторно, если создание лота не удалось и форму отправляют снова
    const images = await uploadAll(photos, api.uploadImage)
    const lot = await api.createLot({ ...fields, images })
    releasePreviews(photos)
    router.push('/lots/' + lot.id)
  } catch (e) {
    // слишком большой файл nginx может отклонить сам, без JSON-ответа от бэкенда
    error.value = e.status === 413 && e.code === 'error' ? 'Картинка больше 5 МБ' : handleApiError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <h1>Создание лота</h1>
  <LotForm submit-label="Создать лот" :busy="busy" :error="error" @submit="submit" />
</template>
