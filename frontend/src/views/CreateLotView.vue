<script setup>
import { ref, computed, watch, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import PhotoEditor from '../components/PhotoEditor.vue'
import { api } from '../api'
import { state, getCategory, handleApiError } from '../store'
import { uploadAll, releasePreviews } from '../photos'

const router = useRouter()
const title = ref('')
const description = ref('')
const photos = ref([]) // выбранные файлы; на сервер они уходят только при отправке формы
const startPrice = ref('')
const step = ref('')
const hours = ref('')
const category = ref('')
const subcategory = ref('')
const subs = computed(() => getCategory(category.value)?.subs || [])
watch(category, () => (subcategory.value = ''))
const error = ref('')
const busy = ref(false)

onUnmounted(() => releasePreviews(photos.value))

async function submit() {
  if (busy.value) return
  error.value = ''
  const price = Number(startPrice.value)
  const stepValue = Number(step.value)
  const hoursValue = Number(hours.value)

  if (!title.value || !description.value || !category.value || !subcategory.value || !startPrice.value || !step.value || !hours.value) {
    error.value = 'Заполните все поля'
    return
  }
  if (!photos.value.length) {
    error.value = 'Добавьте хотя бы одно фото'
    return
  }
  if (price <= 0 || stepValue <= 0) {
    error.value = 'Цена и шаг ставки должны быть больше нуля'
    return
  }
  if (hoursValue <= 0) {
    error.value = 'Длительность должна быть больше нуля'
    return
  }

  busy.value = true
  try {
    // файлы грузим только сейчас, чтобы на сервере не копились неиспользованные картинки;
    // уже загруженные не отправляются повторно, если создание лота не удалось и форму отправляют снова
    const images = await uploadAll(photos.value, api.uploadImage)
    const lot = await api.createLot({
      title: title.value,
      description: description.value,
      images,
      category: category.value,
      subcategory: subcategory.value,
      startPrice: price,
      step: stepValue,
      hours: hoursValue
    })
    releasePreviews(photos.value)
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
  <form class="form" @submit.prevent="submit">
    <label class="field">
      Название
      <input v-model="title" type="text" />
    </label>
    <label class="field">
      Описание
      <textarea v-model="description"></textarea>
    </label>
    <div class="field-row">
      <label class="field">
        Категория
        <select v-model="category">
          <option value="" disabled>Выберите</option>
          <option v-for="cat in state.categories" :key="cat.id" :value="cat.id">{{ cat.name }}</option>
        </select>
      </label>
      <label class="field">
        Подкатегория
        <select v-model="subcategory" :disabled="!category">
          <option value="" disabled>{{ category ? 'Выберите' : 'Сначала категорию' }}</option>
          <option v-for="sub in subs" :key="sub.id" :value="sub.id">{{ sub.name }}</option>
        </select>
      </label>
    </div>
    <p v-if="!state.categories.length" class="muted small">Категории пока не добавлены — их заполняет администратор.</p>
    <div class="field">
      Фотографии
      <PhotoEditor v-model="photos" :disabled="busy" />
    </div>
    <div class="field-row">
      <label class="field">
        Начальная цена, ₽
        <input v-model="startPrice" type="number" min="1" />
      </label>
      <label class="field">
        Шаг ставки, ₽
        <input v-model="step" type="number" min="1" />
      </label>
    </div>
    <label class="field">
      Длительность аукциона, часов
      <input v-model="hours" type="number" min="1" />
    </label>
    <p class="muted small">
      Лоты новых пользователей и при слишком частом создании сначала проверяет администратор: аукцион начнётся после
      одобрения. Остальные лоты публикуются сразу.
    </p>
    <div v-if="error" class="error">{{ error }}</div>
    <button class="button" type="submit" :disabled="busy">{{ busy ? 'Загрузка…' : 'Создать лот' }}</button>
  </form>
</template>
