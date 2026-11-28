<script setup>
import { ref, computed } from 'vue'
import { MAX_PHOTOS, PHOTO_ACCEPT, checkFile, fromFile, makeMain, moveItem, shownSrc, releasePreviews } from '../photos'

// Редактор набора фото: добавить, убрать, переставить, выбрать главное (первое).
// Список — v-model: элементы описаны в photos.js. Файлы на сервер не уходят: это делает родитель при сохранении.
const props = defineProps({
  modelValue: { type: Array, required: true },
  disabled: { type: Boolean, default: false }
})
const emit = defineEmits(['update:modelValue'])

const problems = ref([])
const canAdd = computed(() => !props.disabled && props.modelValue.length < MAX_PHOTOS)

function onPick(event) {
  const picked = Array.from(event.target.files || [])
  event.target.value = '' // чтобы тот же файл можно было выбрать снова
  const next = props.modelValue.slice()
  const errors = []
  for (const file of picked) {
    const why = checkFile(file)
    if (why) {
      errors.push(`«${file.name}»: ${why}`)
    } else if (next.length >= MAX_PHOTOS) {
      errors.push(`Можно не больше ${MAX_PHOTOS} фото, «${file.name}» не добавлено`)
    } else {
      next.push(fromFile(file))
    }
  }
  problems.value = errors
  if (next.length !== props.modelValue.length) emit('update:modelValue', next)
}

function remove(index) {
  const gone = props.modelValue[index]
  if (gone) releasePreviews([gone])
  problems.value = []
  emit('update:modelValue', props.modelValue.filter((_, i) => i !== index))
}

const move = (from, to) => emit('update:modelValue', moveItem(props.modelValue, from, to))
const setMain = (index) => emit('update:modelValue', makeMain(props.modelValue, index))
</script>

<template>
  <div class="photo-editor">
    <div class="photo-grid">
      <div v-for="(item, i) in modelValue" :key="item.key" class="photo-tile" :class="{ main: i === 0 }">
        <img :src="shownSrc(item)" :alt="'Фото ' + (i + 1)" />
        <span v-if="i === 0" class="photo-badge">Главное</span>
        <div v-if="!disabled" class="photo-controls">
          <button type="button" class="photo-btn" title="Левее" aria-label="Переместить левее" :disabled="i === 0" @click="move(i, i - 1)">←</button>
          <button type="button" class="photo-btn" title="Правее" aria-label="Переместить правее" :disabled="i === modelValue.length - 1" @click="move(i, i + 1)">→</button>
          <button type="button" class="photo-btn" title="Сделать главным" aria-label="Сделать главным" :disabled="i === 0" @click="setMain(i)">★</button>
          <button type="button" class="photo-btn danger" title="Убрать" aria-label="Убрать фото" @click="remove(i)">✕</button>
        </div>
      </div>
      <label v-if="canAdd" class="photo-add">
        <input type="file" :accept="PHOTO_ACCEPT" multiple @change="onPick" />
        <span class="file-hint">+ Добавить фото</span>
        <span class="muted small">{{ modelValue.length }} из {{ MAX_PHOTOS }}</span>
      </label>
    </div>
    <p class="muted small photo-note">
      JPEG, PNG, GIF или WebP, до 5 МБ каждое. Первое фото — главное, оно показывается в каталоге.
    </p>
    <ul v-if="problems.length" class="photo-problems">
      <li v-for="p in problems" :key="p" class="error small">{{ p }}</li>
    </ul>
  </div>
</template>
