<script setup>
import { ref, computed, watch } from 'vue'
import { api } from '../../api'
import { state, handleApiError } from '../../store'
import { checkFile, PHOTO_ACCEPT } from '../../photos'
import {
  complaintTargets, complaintTypesFor, checkDescription, COMPLAINT_DESC_MAX, COMPLAINT_MAX_IMAGES
} from '../../complaints'

// Жалоба на участника торгов со страницы завершённого (или отменённого) лота. Одна на лот от одного автора:
// после подачи показывается ссылка на неё.
const props = defineProps({
  lot: { type: Object, required: true },
  bids: { type: Array, required: true }
})
const emit = defineEmits(['created'])

const me = computed(() => state.user?.id || 0)
const targets = computed(() => complaintTargets(props.lot, props.bids, me.value))

const open = ref(false)
const targetId = ref(0)
const type = ref('')
const description = ref('')
const shots = ref([]) // [{ url, thumb }] — уже загруженные на сервер
const attachChat = ref(true)
const uploading = ref(false)
const busy = ref(false)
const error = ref('')

const types = computed(() => complaintTypesFor(props.lot, props.bids, me.value, targetId.value))
const target = computed(() => targets.value.find((t) => t.id === targetId.value))
const descLength = computed(() => [...description.value.trim()].length)

// при смене пользователя тип мог стать недопустимым
watch(types, (list) => {
  if (!list.some((t) => t.type === type.value)) type.value = list[0]?.type || ''
})

function start() {
  open.value = true
  error.value = ''
  if (!targets.value.some((t) => t.id === targetId.value)) {
    // по умолчанию — вторая сторона сделки, иначе продавец
    const peer = props.lot.contact?.userId
    targetId.value = (targets.value.find((t) => t.id === peer) || targets.value[0]).id
  }
}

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

function removeShot(i) {
  shots.value.splice(i, 1)
}

async function submit() {
  if (busy.value || uploading.value) return
  error.value = checkDescription(description.value) || (type.value ? '' : 'Выберите причину жалобы')
  if (error.value) return
  busy.value = true
  try {
    const c = await api.createComplaint({
      lotId: props.lot.id,
      targetId: targetId.value,
      type: type.value,
      description: description.value.trim(),
      images: shots.value.map((s) => s.url),
      attachChat: attachChat.value
    })
    open.value = false
    description.value = ''
    shots.value = []
    emit('created', c)
  } catch (e) {
    error.value = handleApiError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="lot.myComplaintId" class="complaint-box muted small">
    Вы подали жалобу по этому лоту.
    <router-link :to="'/complaints/' + lot.myComplaintId" class="link">Открыть жалобу</router-link>
  </div>
  <div v-else-if="targets.length" class="complaint-box">
    <button v-if="!open" class="link small" type="button" @click="start">Пожаловаться на участника торгов</button>

    <form v-else class="complaint-form" @submit.prevent="submit">
      <h3>Жалоба</h3>
      <p class="muted small">
        По одному лоту можно подать одну жалобу. Её рассмотрит администратор; решение придёт уведомлением
        вам и тому, на кого вы жалуетесь.
      </p>
      <label class="field">
        На кого
        <select v-model.number="targetId">
          <option v-for="t in targets" :key="t.id" :value="t.id">{{ t.username }} · {{ t.role }}</option>
        </select>
      </label>
      <label class="field">
        Причина
        <select v-model="type">
          <option v-for="t in types" :key="t.type" :value="t.type">{{ t.label }}</option>
        </select>
      </label>
      <label class="field">
        Что произошло
        <textarea v-model="description" rows="4" :maxlength="COMPLAINT_DESC_MAX"
          placeholder="Опишите ситуацию: когда договаривались, что пошло не так"></textarea>
        <span class="muted small">{{ descLength }} / {{ COMPLAINT_DESC_MAX }}</span>
      </label>

      <div class="field">
        Скриншоты<span class="muted"> (необязательно, до {{ COMPLAINT_MAX_IMAGES }})</span>
        <div class="complaint-shots">
          <div v-for="(s, i) in shots" :key="s.url" class="complaint-shot">
            <img :src="s.thumb || s.url" alt="Скриншот" />
            <button type="button" class="complaint-shot-remove" title="Убрать" @click="removeShot(i)">×</button>
          </div>
          <label v-if="shots.length < COMPLAINT_MAX_IMAGES" class="complaint-shot add" :class="{ busy: uploading }">
            <input type="file" :accept="PHOTO_ACCEPT" multiple hidden :disabled="uploading" @change="addFiles" />
            {{ uploading ? 'Загрузка…' : '+ Добавить' }}
          </label>
        </div>
      </div>

      <label class="radio-row complaint-check">
        <input v-model="attachChat" type="checkbox" />
        <span>Приложить переписку с {{ target?.username || 'пользователем' }} (последние 30 сообщений)</span>
      </label>

      <div v-if="error" class="error">{{ error }}</div>
      <div class="complaint-actions">
        <button class="button small danger" type="submit" :disabled="busy || uploading">
          {{ busy ? 'Отправляем…' : 'Отправить жалобу' }}
        </button>
        <button class="button small light" type="button" :disabled="busy" @click="open = false">Отмена</button>
      </div>
    </form>
  </div>
</template>
