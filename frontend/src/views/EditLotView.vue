<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import LotForm from '../components/LotForm.vue'
import { api } from '../api'
import { state, handleApiError } from '../store'
import { canAuthorEdit, editNotice } from '../status'
import { uploadAll, releasePreviews } from '../photos'

const route = useRoute()
const router = useRouter()
const lot = ref(null)
const loading = ref(true)
const loadError = ref('')
const error = ref('')
const busy = ref(false)

const isOwner = computed(() => lot.value && state.user && lot.value.authorId === state.user.id)
const editable = computed(() => isOwner.value && canAuthorEdit(lot.value, state.now))
const notice = computed(() => (lot.value ? editNotice(lot.value.status) : ''))

onMounted(async () => {
  try {
    lot.value = await api.lot(route.params.id)
  } catch (e) {
    loadError.value = e.status === 404 ? 'Лот не найден' : handleApiError(e)
  } finally {
    loading.value = false
  }
})

async function submit({ fields, photos }) {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try {
    // новые файлы грузим сейчас; уже загруженные при повторной попытке заново не отправляются
    const images = await uploadAll(photos, api.uploadImage)
    const res = await api.editLot(lot.value.id, { ...fields, images })
    releasePreviews(photos)
    router.push({
      path: '/lots/' + lot.value.id,
      query: res.changed ? { edited: res.resubmitted ? 'moderation' : '1' } : {}
    })
  } catch (e) {
    error.value = e.status === 413 && e.code === 'error' ? 'Картинка больше 5 МБ' : handleApiError(e)
    if (e.status === 409) {
      // пока открыта форма, лот изменился (ставка, старт, модерация): показываем актуальное состояние
      api.lot(lot.value.id).then((fresh) => (lot.value = fresh), () => {})
    }
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="loading" class="muted">Загрузка…</div>
  <div v-else-if="loadError">
    <h1>{{ loadError }}</h1>
    <router-link to="/lots" class="button">К списку лотов</router-link>
  </div>
  <div v-else-if="!editable" class="form narrow">
    <h1>Редактирование недоступно</h1>
    <p class="muted">
      {{ isOwner ? 'Лот можно редактировать на модерации, после отклонения, до начала аукциона и пока на него нет ставок.' : 'Редактировать лот может только его автор.' }}
    </p>
    <div v-if="error" class="error">{{ error }}</div>
    <router-link :to="'/lots/' + lot.id" class="button">К лоту</router-link>
  </div>
  <template v-else>
    <h1>Редактирование лота</h1>
    <LotForm :lot="lot" submit-label="Сохранить изменения" :busy="busy" :error="error" @submit="submit">
      <template #top>
        <p v-if="notice" class="form-notice" :class="{ info: lot.status === 'pending' }">{{ notice }}</p>
      </template>
      <template #actions>
        <router-link :to="'/lots/' + lot.id" class="button light">Отмена</router-link>
      </template>
    </LotForm>
  </template>
</template>
