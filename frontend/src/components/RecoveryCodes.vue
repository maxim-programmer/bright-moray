<script setup>
import { ref } from 'vue'
import { codesFileText, codesFileName } from '../recovery'

// Коды восстановления, показанные один раз: скопировать, скачать файлом, распечатать.
// confirm — нужна отметка «Я сохранил коды» перед кнопкой «Продолжить» (после регистрации).
const props = defineProps({
  codes: { type: Array, required: true },
  username: { type: String, required: true },
  confirm: { type: Boolean, default: false },
  doneLabel: { type: String, default: 'Продолжить' }
})
const emit = defineEmits(['done'])

const saved = ref(false)
const copied = ref('')

async function copy() {
  try {
    await navigator.clipboard.writeText(props.codes.join('\n'))
    copied.value = 'Коды скопированы'
  } catch {
    copied.value = 'Не удалось скопировать — выделите коды вручную'
  }
}

function download() {
  const blob = new Blob([codesFileText(props.username, props.codes)], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = codesFileName(props.username)
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
</script>

<template>
  <div class="recovery-codes">
    <p class="recovery-warning">
      Сохраните эти коды: они показываются <b>только один раз</b>. Если вы забудете пароль, любой код
      позволит задать новый. Каждый код одноразовый.
    </p>
    <ol class="recovery-list">
      <li v-for="c in codes" :key="c"><code>{{ c }}</code></li>
    </ol>
    <div class="recovery-actions">
      <button class="button small light" type="button" @click="copy">Скопировать</button>
      <button class="button small light" type="button" @click="download">Скачать .txt</button>
    </div>
    <div v-if="copied" class="muted small" role="status">{{ copied }}</div>
    <label v-if="confirm" class="radio-row recovery-check">
      <input v-model="saved" type="checkbox" /> Я сохранил коды в надёжном месте
    </label>
    <button class="button" type="button" :disabled="confirm && !saved" @click="emit('done')">{{ doneLabel }}</button>
  </div>
</template>
