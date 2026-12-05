<script setup>
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import RecoveryCodes from '../components/RecoveryCodes.vue'
import { state, register, handleApiError } from '../store'

const router = useRouter()
const form = reactive({
  name: '',
  username: '',
  dormId: '',
  password: '',
  confirm: ''
})
const error = ref('')
const busy = ref(false)
// коды восстановления из ответа на регистрацию: показываем, пока пользователь их не сохранит
const codes = ref([])

async function submit() {
  if (busy.value) return
  error.value = ''
  busy.value = true
  let issued = []
  try {
    issued = await register({ ...form, username: form.username.trim() })
  } catch (e) {
    error.value = handleApiError(e)
    return
  } finally {
    busy.value = false
  }
  if (issued.length) codes.value = issued
  else router.push('/')
}
</script>

<template>
  <div v-if="codes.length" class="form narrow">
    <h1>Коды восстановления</h1>
    <p class="muted">Аккаунт создан. Последний шаг — сохраните коды, по которым можно восстановить доступ без пароля.</p>
    <RecoveryCodes :codes="codes" :username="state.user ? state.user.username : form.username" confirm done-label="Готово" @done="router.push('/')" />
  </div>
  <form v-else class="form narrow" @submit.prevent="submit">
    <h1>Регистрация</h1>
    <label class="field">
      Имя
      <input v-model="form.name" type="text" autocomplete="name" />
    </label>
    <label class="field">
      Никнейм
      <input v-model="form.username" type="text" autocomplete="username" />
    </label>
    <label class="field">
      Общежитие
      <select v-model="form.dormId">
        <option value="" disabled>Выберите общежитие</option>
        <option v-for="dorm in state.dorms" :key="dorm.id" :value="dorm.id">
          {{ dorm.name }}
        </option>
      </select>
      <span v-if="!state.dorms.length" class="muted small">Список общежитий пока пуст — его заполняет администратор.</span>
    </label>
    <label class="field">
      Пароль
      <input v-model="form.password" type="password" autocomplete="new-password" />
    </label>
    <label class="field">
      Подтверждение пароля
      <input v-model="form.confirm" type="password" autocomplete="new-password" />
    </label>
    <div v-if="error" class="error">{{ error }}</div>
    <button class="button" type="submit" :disabled="busy">Зарегистрироваться</button>
    <div class="muted">
      Уже есть аккаунт? <router-link to="/login"><b>Войти</b></router-link>
    </div>
  </form>
</template>
