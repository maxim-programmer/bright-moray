<script setup>
import { reactive, ref, computed } from 'vue'
import { recoverAccess, handleApiError } from '../store'
import { RECOVERY_CODES_LOW } from '../recovery'

// Восстановление доступа: никнейм, один из кодов восстановления (выданы при регистрации) и новый пароль.
// После сброса сервер завершает все прежние сессии; это устройство обычно сразу входит в аккаунт.
const form = reactive({ username: '', code: '', newPassword: '', confirm: '' })
const error = ref('')
const busy = ref(false)
const result = ref(null) // { remaining, signedIn }

const low = computed(() => result.value && result.value.remaining <= RECOVERY_CODES_LOW)

async function submit() {
  if (busy.value) return
  error.value = ''
  if (form.newPassword !== form.confirm) {
    error.value = 'Пароли не совпадают'
    return
  }
  busy.value = true
  try {
    result.value = await recoverAccess({ ...form, username: form.username.trim(), code: form.code.trim() })
    form.code = form.newPassword = form.confirm = ''
  } catch (e) {
    error.value = handleApiError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="result" class="form narrow">
    <h1>Пароль изменён</h1>
    <p>Все прежние сессии завершены: на других устройствах нужно будет войти с новым паролем.</p>
    <p v-if="result.remaining === 0" class="recovery-warning">
      Это был последний код восстановления. Выпустите новые в настройках — иначе при следующей потере пароля
      восстановить доступ будет нечем.
    </p>
    <p v-else-if="low" class="recovery-warning">
      Осталось кодов восстановления: {{ result.remaining }}. Выпустите новый набор в настройках.
    </p>
    <p v-else class="muted">Осталось кодов восстановления: {{ result.remaining }}.</p>
    <template v-if="result.signedIn">
      <router-link to="/settings" class="button">{{ low ? 'Выпустить новые коды' : 'К настройкам' }}</router-link>
      <router-link to="/" class="link">На главную</router-link>
    </template>
    <router-link v-else to="/login" class="button">Войти с новым паролем</router-link>
  </div>

  <form v-else class="form narrow" @submit.prevent="submit">
    <h1>Восстановление доступа</h1>
    <p class="muted">
      Введите никнейм и один из кодов восстановления, которые вы сохранили при регистрации (вида ABCD-EFGH-JKLM).
      Каждый код можно использовать один раз.
    </p>
    <label class="field">
      Никнейм
      <input v-model="form.username" type="text" autocomplete="username" />
    </label>
    <label class="field">
      Код восстановления
      <input v-model="form.code" type="text" autocomplete="one-time-code" spellcheck="false" placeholder="XXXX-XXXX-XXXX" />
    </label>
    <label class="field">
      Новый пароль
      <input v-model="form.newPassword" type="password" autocomplete="new-password" />
    </label>
    <label class="field">
      Повторите новый пароль
      <input v-model="form.confirm" type="password" autocomplete="new-password" />
    </label>
    <div v-if="error" class="error multiline">{{ error }}</div>
    <button class="button" type="submit" :disabled="busy">Сменить пароль</button>
    <div class="muted">
      Вспомнили пароль? <router-link to="/login"><b>Войти</b></router-link>
    </div>
  </form>
</template>
