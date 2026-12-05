<script setup>
// Форма лота — общая для создания и редактирования. Сама на сервер ничего не отправляет:
// проверяет поля и отдаёт родителю готовые данные (событие submit), а фото — списком для photos.js.
import { ref, computed, watch, onUnmounted } from 'vue'
import PhotoEditor from './PhotoEditor.vue'
import DurationInput from './DurationInput.vue'
import AntiSnipeFields from './AntiSnipeFields.vue'
import { ANTI_SNIPE, DURATION, DURATION_UNITS, STEP, resolveParams } from '../auctionParams'
import { state, getCategory } from '../store'
import { fromImages, releasePreviews } from '../photos'

const props = defineProps({
  lot: { type: Object, default: null }, // редактируемый лот; null — новый
  busy: { type: Boolean, default: false },
  submitLabel: { type: String, required: true },
  error: { type: String, default: '' } // ошибка сервера от родителя
})
const emit = defineEmits(['submit'])

const l = props.lot
const title = ref(l?.title || '')
const description = ref(l?.description || '')
const photos = ref(l ? fromImages(l.images?.length ? l.images : [{ url: l.image, thumb: l.thumb }]) : [])
const startPrice = ref(l ? String(l.startPrice) : '')
// Параметры аукциона. Пустые поля — значения по умолчанию (они показаны в полях серым)
const step = ref(l ? String(l.step) : '')
const duration = ref(l ? l.durationSec : null) // секунды: null — не задано, NaN — некорректный ввод
const antiSnipeOff = ref(Boolean(l) && !(l.antiSnipeWindowSec > 0 && l.antiSnipeExtendSec > 0))
const antiSnipeWindow = ref(l && !antiSnipeOff.value ? l.antiSnipeWindowSec : null)
const antiSnipeExtend = ref(l && !antiSnipeOff.value ? l.antiSnipeExtendSec : null)
const category = ref(l?.category || '')
const subcategory = ref(l?.subcategory || '')
const subs = computed(() => getCategory(category.value)?.subs || [])
watch(category, (next, prev) => {
  if (prev !== undefined && next !== prev) subcategory.value = ''
})
const localError = ref('')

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
const shownError = computed(() => localError.value || props.error)

function submit() {
  if (props.busy) return
  localError.value = ''
  const price = Number(startPrice.value)
  if (!title.value.trim() || !description.value.trim() || !category.value || !subcategory.value || !startPrice.value) {
    localError.value = 'Заполните все поля'
    return
  }
  if (!photos.value.length) {
    localError.value = 'Добавьте хотя бы одно фото'
    return
  }
  if (!Number.isInteger(price) || price <= 0) {
    localError.value = 'Цена должна быть целым числом больше нуля'
    return
  }
  if (paramsError.value) {
    localError.value = paramsError.value
    return
  }
  emit('submit', {
    fields: {
      title: title.value,
      description: description.value,
      category: category.value,
      subcategory: subcategory.value,
      startPrice: price,
      // уходят уже подставленные значения, чтобы сохранилось ровно то, что пользователь видел в форме
      ...resolved.value.params
    },
    photos: photos.value // файлы грузит родитель (uploadAll), уже загруженные повторно не отправляются
  })
}
</script>

<template>
  <form class="form" @submit.prevent="submit">
    <slot name="top" />
    <label class="field">
      Название
      <input v-model="title" type="text" maxlength="300" />
    </label>
    <label class="field">
      Описание
      <textarea v-model="description" maxlength="5000"></textarea>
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
    <p v-if="!state.categories.length" class="muted small">Категорий пока нет.</p>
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
      </label>
      <div class="field">
        Длительность
        <DurationInput v-model="duration" :units="DURATION_UNITS" :placeholder="DURATION.def" label="Длительность" :disabled="busy" />
      </div>
      <AntiSnipeFields
        v-model:window="antiSnipeWindow"
        v-model:extend="antiSnipeExtend"
        v-model:off="antiSnipeOff"
        :default-window="defaultWindow"
        :default-extend="ANTI_SNIPE.def"
        :disabled="busy"
      />
      <div v-if="paramsError && shownError !== paramsError" class="error">{{ paramsError }}</div>
    </div>
    <div v-if="shownError" class="error">{{ shownError }}</div>
    <div class="form-actions">
      <button class="button" type="submit" :disabled="busy">{{ busy ? 'Загрузка…' : submitLabel }}</button>
      <slot name="actions" />
    </div>
  </form>
</template>
