<script setup>
import { ref, computed, watch, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import PhotoEditor from '../components/PhotoEditor.vue'
import DurationInput from '../components/DurationInput.vue'
import AntiSnipeFields from '../components/AntiSnipeFields.vue'
import { ANTI_SNIPE, DURATION, DURATION_UNITS, STEP, formatDuration, resolveParams } from '../auctionParams'
import { api } from '../api'
import { state, getCategory, handleApiError } from '../store'
import { uploadAll, releasePreviews } from '../photos'

const router = useRouter()
const title = ref('')
const description = ref('')
const photos = ref([]) // выбранные файлы; на сервер они уходят только при отправке формы
const startPrice = ref('')
// Параметры аукциона. Пустые поля — значения по умолчанию (они показаны в полях серым)
const step = ref('')
const duration = ref(null) // секунды: null — не задано, NaN — некорректный ввод
const antiSnipeWindow = ref(null)
const antiSnipeExtend = ref(null)
const antiSnipeOff = ref(false)
const category = ref('')
const subcategory = ref('')
const subs = computed(() => getCategory(category.value)?.subs || [])
watch(category, () => (subcategory.value = ''))
const error = ref('')
const busy = ref(false)

onUnmounted(() => releasePreviews(photos.value))

// То же, что посчитает сервер: значения по умолчанию подставлены, правила проверены.
// Ошибка показывается сразу под полями, а не только после нажатия кнопки.
const resolved = computed(() =>
  resolveParams({
    step: step.value,
    durationSec: duration.value,
    windowSec: antiSnipeWindow.value,
    extendSec: antiSnipeExtend.value,
    antiSnipeOff: antiSnipeOff.value
  })
)
const paramsError = computed(() => resolved.value.error)
// Окно по умолчанию зависит от длительности: у короткого аукциона оно не больше самого аукциона
const defaultWindow = computed(() => {
  const d = resolved.value.params.durationSec
  return d > 0 ? Math.min(ANTI_SNIPE.def, d) : ANTI_SNIPE.def
})
const durationSummary = computed(() => {
  const sec = resolved.value.params.durationSec
  return duration.value == null || Number.isNaN(duration.value) || !(sec > 0) ? '' : 'Итого: ' + formatDuration(sec)
})
const antiSnipeSummary = computed(() => {
  if (paramsError.value) return ''
  const p = resolved.value.params
  if (!p.antiSnipeWindowSec) return 'Продление выключено: аукцион закончится ровно по истечении времени.'
  return `Ставка в последние ${formatDuration(p.antiSnipeWindowSec)} до конца продлит аукцион на ${formatDuration(p.antiSnipeExtendSec)}.`
})

async function submit() {
  if (busy.value) return
  error.value = ''
  const price = Number(startPrice.value)

  if (!title.value || !description.value || !category.value || !subcategory.value || !startPrice.value) {
    error.value = 'Заполните все поля'
    return
  }
  if (!photos.value.length) {
    error.value = 'Добавьте хотя бы одно фото'
    return
  }
  if (price <= 0) {
    error.value = 'Цена должна быть больше нуля'
    return
  }
  if (paramsError.value) {
    error.value = paramsError.value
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
      // уходят уже подставленные значения, чтобы сохранилось ровно то, что пользователь видел в форме
      ...resolved.value.params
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
    <label class="field">
      Начальная цена, ₽
      <input v-model="startPrice" type="number" min="1" />
    </label>

    <div class="params-group">
      <h2>Параметры аукциона</h2>
      <label class="field">
        Минимальный шаг ставки, ₽
        <input v-model="step" type="number" inputmode="numeric" :min="STEP.min" :max="STEP.max" step="1" :placeholder="String(STEP.def)" />
        <small class="hint">Если не заполнять — {{ STEP.def }} ₽.</small>
      </label>
      <div class="field">
        Длительность аукциона
        <DurationInput v-model="duration" :units="DURATION_UNITS" :placeholder="DURATION.def" label="Длительность аукциона" :disabled="busy" />
        <small class="hint">
          От {{ formatDuration(DURATION.min) }} до {{ formatDuration(DURATION.max) }}.
          {{ durationSummary || 'Если не заполнять — ' + formatDuration(DURATION.def) + '.' }}
        </small>
      </div>
      <AntiSnipeFields
        v-model:window="antiSnipeWindow"
        v-model:extend="antiSnipeExtend"
        v-model:off="antiSnipeOff"
        :default-window="defaultWindow"
        :default-extend="ANTI_SNIPE.def"
        :disabled="busy"
      />
      <small v-if="antiSnipeSummary" class="hint">{{ antiSnipeSummary }}</small>
      <div v-if="paramsError && error !== paramsError" class="error">{{ paramsError }}</div>
    </div>
    <p class="muted small">
      Лоты новых пользователей и при слишком частом создании сначала проверяет администратор: аукцион начнётся после
      одобрения. Остальные лоты публикуются сразу.
    </p>
    <div v-if="error" class="error">{{ error }}</div>
    <button class="button" type="submit" :disabled="busy">{{ busy ? 'Загрузка…' : 'Создать лот' }}</button>
  </form>
</template>
