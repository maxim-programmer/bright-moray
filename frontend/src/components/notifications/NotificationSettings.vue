<script setup>
import { ref, onMounted, nextTick, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../../api'
import { handleApiError } from '../../store'

const route = useRoute()
const root = ref(null)
const types = ref([])
const disabled = ref(new Set())
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const done = ref('')

function apply(data) {
  types.value = data.types
  disabled.value = new Set(data.disabled)
}

onMounted(async () => {
  try {
    apply(await api.notificationSettings())
  } catch (e) {
    error.value = handleApiError(e)
  } finally {
    loading.value = false
  }
  scrollToSelf()
})

// переход из панели уведомлений: «Настроить уведомления» ведёт сюда (и когда настройки уже открыты)
async function scrollToSelf() {
  if (route.hash !== '#notifications') return
  await nextTick()
  root.value?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
watch(() => route.hash, scrollToSelf)

// Сохраняем сразу при переключении; при ошибке возвращаем прежнее состояние
async function toggle(type, on) {
  const before = new Set(disabled.value)
  const next = new Set(before)
  if (on) next.delete(type)
  else next.add(type)
  disabled.value = next
  error.value = done.value = ''
  busy.value = true
  try {
    apply(await api.saveNotificationSettings([...next]))
    done.value = 'Сохранено'
  } catch (e) {
    disabled.value = before
    error.value = handleApiError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div id="notifications" ref="root" class="form settings-card wide-card">
    <h2>Уведомления</h2>
    <p class="muted">
      Какие события показывать в колокольчике. Уведомления о заморозке аккаунта приходят всегда.
    </p>
    <div v-if="loading" class="muted">Загрузка…</div>
    <div v-else class="notif-settings">
      <label v-for="t in types" :key="t.type" class="notif-option" :class="{ locked: t.mandatory }">
        <input
          type="checkbox"
          :checked="t.mandatory || !disabled.has(t.type)"
          :disabled="t.mandatory || busy"
          @change="toggle(t.type, $event.target.checked)"
        />
        {{ t.label }}
      </label>
    </div>
    <div v-if="error" class="error">{{ error }}</div>
    <div v-else-if="done" class="success">{{ done }}</div>
  </div>
</template>
