<script setup>
import { ref, computed, onMounted } from 'vue'
import RecoveryCodes from './RecoveryCodes.vue'
import { api } from '../api'
import { state, handleApiError } from '../store'
import { recoveryStatusView } from '../recovery'

// Карточка настроек: сколько кодов восстановления осталось и выпуск нового набора (нужен текущий пароль).
const status = ref(null)
const loadError = ref('')
const password = ref('')
const codes = ref([])
const error = ref('')
const busy = ref(false)

const view = computed(() => (status.value ? recoveryStatusView(status.value) : null))

onMounted(async () => {
  try {
    status.value = await api.recoveryStatus()
  } catch (e) {
    loadError.value = handleApiError(e)
  }
})

async function regenerate() {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try {
    const res = await api.regenerateRecoveryCodes(password.value)
    codes.value = res.codes
    status.value = res.status
    password.value = ''
  } catch (e) {
    error.value = handleApiError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="form settings-card">
    <h2>Коды восстановления</h2>
    <p class="muted">
      Одноразовые коды, по которым можно задать новый пароль, если старый забыт. Новый набор заменяет прежний —
      старые коды перестают действовать.
    </p>
    <div v-if="loadError" class="error">{{ loadError }}</div>
    <div v-else-if="view" :class="view.low ? 'recovery-warning' : 'muted'">{{ view.text }}</div>

    <RecoveryCodes v-if="codes.length" :codes="codes" :username="state.user.username" done-label="Скрыть коды" @done="codes = []" />
    <form v-else class="recovery-regenerate" @submit.prevent="regenerate">
      <label class="field">
        Текущий пароль
        <input v-model="password" type="password" autocomplete="current-password" />
      </label>
      <div v-if="error" class="error">{{ error }}</div>
      <button class="button" type="submit" :disabled="busy || !password">Выпустить новые коды</button>
    </form>
  </div>
</template>
