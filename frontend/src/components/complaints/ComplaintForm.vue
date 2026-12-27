<script setup>
import { ref, computed, watch, onMounted } from 'vue'
import { api } from '../../api'
import { handleApiError } from '../../store'
import { checkFile, PHOTO_ACCEPT } from '../../photos'
import {
  COMPLAINT_CATEGORIES, COMPLAINT_DESC_MAX, COMPLAINT_MAX_IMAGES, categoryUnavailable, checkDescription, typesFor
} from '../../complaints'

// Жалоба на пользователя: единственная форма на сайте, открывается в его публичном профиле. От категории
// зависят поля: у аукциона — лот, скриншоты и переписка, у общения — причина и описание (переписку
// прикладывает сервер), у профиля — причина и описание, у прочего — описание и скриншоты.
const props = defineProps({
  user: { type: Object, required: true }, // { id, username }
  options: { type: Object, required: true }, // GET /api/users/{id}/complaint-options
  initialCategory: { type: String, default: '' },
  initialLot: { type: Number, default: 0 }
})
const emit = defineEmits(['created', 'cancel'])

const category = ref(COMPLAINT_CATEGORIES.some((c) => c.id === props.initialCategory) ? props.initialCategory : '')
const lotId = ref(props.options.lots.some((l) => l.id === props.initialLot) ? props.initialLot : props.options.lots[0]?.id || 0)
const type = ref('')
const description = ref('')
const shots = ref([]) // [{ url, thumb }] — уже загруженные на сервер
const attachChat = ref(true)
const uploading = ref(false)
const busy = ref(false)
const error = ref('')
const root = ref(null)

const current = computed(() => COMPLAINT_CATEGORIES.find((c) => c.id === category.value))
const unavailable = computed(() => categoryUnavailable(category.value, props.options))
const lot = computed(() => props.options.lots.find((l) => l.id === lotId.value))
const types = computed(() => typesFor(category.value, lot.value))
const descLength = computed(() => [...description.value.trim()].length)
const withShots = computed(() => category.value === 'auction' || category.value === 'other')

// при смене категории или лота причина могла стать недопустимой
watch(types, (list) => {
  if (!list.some((t) => t.type === type.value)) type.value = list[0]?.type || ''
}, { immediate: true })
watch(category, () => (error.value = ''))

async function addFiles(event) {
  const files = [...event.target.files]
  event.target.value = ''
  error.value = ''
  const room = COMPLAINT_MAX_IMAGES - shots.value.length
  if (files.length > room) error.value = `Не больше ${COMPLAINT_MAX_IMAGES} скриншотов`
  uploading.value = true
  try {
    for (const file of files.slice(0, Math.max(room, 0))) {
      const bad = checkFile(file)
      if (bad) {
        error.value = `«${file.name}»: ${bad}`
        continue
      }
      shots.value.push(await api.uploadImage(file))
    }
  } catch (e) {
    error.value = e.status === 413 ? 'Картинка больше 5 МБ' : handleApiError(e)
  } finally {
    uploading.value = false
  }
}

async function submit() {
  if (busy.value || uploading.value) return
  error.value = checkDescription(description.value)
  if (error.value) return
  const data = {
    category: category.value,
    targetId: props.user.id,
    type: type.value,
    description: description.value.trim()
  }
  if (category.value === 'auction') {
    data.lotId = lotId.value
    data.attachChat = props.options.hasChat && attachChat.value
  }
  if (withShots.value) data.images = shots.value.map((s) => s.url)
  busy.value = true
  try {
    emit('created', await api.createComplaint(data))
  } catch (e) {
    error.value = handleApiError(e)
  } finally {
    busy.value = false
  }
}

onMounted(() => root.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' }))
</script>

<template>
  <section ref="root" class="complaint-card">
    <form class="complaint-form" @submit.prevent="submit">
      <div>
        <h2>Жалоба на {{ user.username }}</h2>
        <p class="muted small">Жалобу рассмотрит администратор. Решение придёт вам уведомлением.</p>
      </div>

      <fieldset class="complaint-categories">
        <legend>На что жалуетесь</legend>
        <label v-for="c in COMPLAINT_CATEGORIES" :key="c.id" class="complaint-category" :class="{ selected: category === c.id }">
          <input v-model="category" type="radio" name="complaint-category" :value="c.id" />
          <span>
            {{ c.label }}
            <span class="muted small">{{ c.hint }}</span>
          </span>
        </label>
      </fieldset>

      <p v-if="unavailable" class="form-notice info">{{ unavailable }}</p>

      <template v-else-if="current">
        <label v-if="category === 'auction'" class="field">
          Лот
          <select v-model.number="lotId">
            <option v-for="l in options.lots" :key="l.id" :value="l.id">{{ l.title }}</option>
          </select>
        </label>
        <label v-if="types.length > 1" class="field">
          Причина
          <select v-model="type">
            <option v-for="t in types" :key="t.type" :value="t.type">{{ t.label }}</option>
          </select>
        </label>
        <label class="field">
          Что произошло
          <textarea v-model="description" rows="4" :maxlength="COMPLAINT_DESC_MAX" :placeholder="current.placeholder"></textarea>
          <span class="muted small">{{ descLength }} / {{ COMPLAINT_DESC_MAX }}</span>
        </label>

        <div v-if="withShots" class="field">
          <span>Скриншоты<span class="muted"> (необязательно, до {{ COMPLAINT_MAX_IMAGES }})</span></span>
          <div class="complaint-shots">
            <div v-for="(s, i) in shots" :key="s.url" class="complaint-shot">
              <img :src="s.thumb || s.url" alt="Скриншот" />
              <button type="button" class="complaint-shot-remove" title="Убрать" aria-label="Убрать скриншот" @click="shots.splice(i, 1)">×</button>
            </div>
            <label v-if="shots.length < COMPLAINT_MAX_IMAGES" class="complaint-shot add" :class="{ busy: uploading }">
              <input type="file" :accept="PHOTO_ACCEPT" multiple hidden :disabled="uploading" @change="addFiles" />
              {{ uploading ? 'Загрузка…' : 'Добавить' }}
            </label>
          </div>
        </div>

        <label v-if="category === 'auction' && options.hasChat" class="radio-row complaint-check">
          <input v-model="attachChat" type="checkbox" />
          <span>Приложить переписку с {{ user.username }} (последние 30 сообщений)</span>
        </label>
        <p v-if="category === 'chat'" class="muted small">
          К жалобе приложатся последние 30 сообщений переписки. Пока жалоба не рассмотрена, администратор
          может прочитать и более ранние.
        </p>
        <p v-if="category === 'profile'" class="muted small">
          В жалобе сохранится текущий никнейм, даже если его потом сменят.
        </p>
      </template>

      <div v-if="error" class="error">{{ error }}</div>
      <div class="complaint-actions">
        <button v-if="current && !unavailable" class="button small danger" type="submit" :disabled="busy || uploading">
          {{ busy ? 'Отправляем…' : 'Отправить жалобу' }}
        </button>
        <button class="button small light" type="button" :disabled="busy" @click="emit('cancel')">Отмена</button>
      </div>
    </form>
  </section>
</template>
