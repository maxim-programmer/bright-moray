<script setup>
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import LotCard from '../components/LotCard.vue'
import ComplaintForm from '../components/complaints/ComplaintForm.vue'
import { api } from '../api'
import { chat, openDialog, setPeerBlocked } from '../chat'
import { state, handleApiError } from '../store'

// Публичный профиль: то, что видят о пользователе другие. Сервер отдаёт только публичные поля
// (без пароля, ID аккаунта, роли и сведений о блокировке) — здесь ничего сверх них не показываем.
// ID пользователя есть только в адресе страницы: его берут из лота, ставки или чата.

const route = useRoute()
const router = useRouter()
const profile = ref(null)
const loading = ref(true)
const notFound = ref(false)
const error = ref('')
let alive = true

const userId = computed(() => Number(route.params.id))
const isMe = computed(() => !!state.user && state.user.id === userId.value)

async function load() {
  loading.value = true
  notFound.value = false
  error.value = ''
  try {
    const data = await api.userProfile(route.params.id)
    if (!alive) return
    profile.value = data
  } catch (e) {
    if (!alive) return
    if (e.status === 404) notFound.value = true
    else error.value = handleApiError(e)
  } finally {
    if (alive) loading.value = false
  }
}

function write() {
  openDialog({ userId: userId.value })
}

/* --- жалоба и запрет писать --- */

const options = ref(null) // что доступно в форме жалобы; там же — запретил ли я пользователю писать мне
const complaining = ref(false)
const sent = ref(null) // только что поданная жалоба
const actionError = ref('')
const actionBusy = ref(false)

async function loadOptions() {
  if (!state.user || isMe.value) return
  try {
    const data = await api.complaintOptions(userId.value)
    if (alive) options.value = data
  } catch (e) {
    if (alive && e.status !== 404) actionError.value = handleApiError(e)
  }
}

async function complain() {
  sent.value = null
  actionError.value = ''
  await loadOptions() // торги могли закончиться, переписка — начаться
  if (alive && options.value) complaining.value = true
}

function closeForm() {
  complaining.value = false
  if (route.query.complaint) router.replace({ path: route.path })
}

function complaintCreated(c) {
  sent.value = c
  closeForm()
}

async function toggleBlock() {
  actionBusy.value = true
  actionError.value = ''
  try {
    const dialog = await setPeerBlocked(userId.value, !options.value.chatBlocked)
    options.value = { ...options.value, chatBlocked: dialog.blockedByMe }
  } catch (e) {
    actionError.value = handleApiError(e)
  } finally {
    actionBusy.value = false
  }
}

// блокировку могли снять в открытом окне чата
watch(
  () => (chat.active?.peer.id === userId.value ? chat.active.blockedByMe : null),
  (blocked) => {
    if (blocked !== null && options.value) options.value = { ...options.value, chatBlocked: blocked }
  }
)

onMounted(async () => {
  await Promise.all([load(), loadOptions()])
  // ссылка «Пожаловаться» со страницы лота: /users/5?complaint=auction&lot=12
  if (alive && route.query.complaint && options.value) complaining.value = true
})
onUnmounted(() => (alive = false))
</script>

<template>
  <div v-if="loading" class="muted">Загрузка…</div>

  <div v-else-if="notFound">
    <h1>Пользователь не найден</h1>
    <router-link to="/lots" class="button">К списку лотов</router-link>
  </div>

  <div v-else-if="error" class="error">
    {{ error }}
    <button class="link small" type="button" @click="load">Повторить</button>
  </div>

  <div v-else-if="profile" class="profile">
    <section class="profile-card">
      <div class="avatar" aria-hidden="true">{{ profile.username[0] }}</div>
      <div class="profile-info">
        <h1>{{ profile.username }}</h1>
        <div class="profile-meta">
          <span>{{ profile.dorm || 'Общежитие не указано' }}</span>
        </div>
      </div>
      <div class="profile-actions">
        <router-link v-if="isMe" to="/profile" class="button small light">Мой профиль</router-link>
        <template v-else-if="state.user">
          <button class="button small" type="button" @click="write">Написать</button>
          <button class="button small light" type="button" @click="complain">Пожаловаться</button>
          <button v-if="options" class="button small light" type="button" :disabled="actionBusy" @click="toggleBlock">
            {{ options.chatBlocked ? 'Разблокировать в чате' : 'Заблокировать в чате' }}
          </button>
        </template>
        <router-link v-else :to="{ path: '/login', query: { redirect: route.fullPath } }" class="button small light">
          Войти, чтобы написать
        </router-link>
      </div>
      <div class="profile-stats">
        <div class="stat"><b>{{ profile.stats.rating }}</b><span>рейтинг</span></div>
        <div class="stat"><b>{{ profile.stats.deals ?? 0 }}</b><span>сделок</span></div>
        <div class="stat"><b>{{ profile.stats.participated }}</b><span>участий в торгах</span></div>
        <div class="stat"><b>{{ profile.stats.lots }}</b><span>создано лотов</span></div>
        <div class="stat"><b>{{ profile.stats.won }}</b><span>побед</span></div>
        <div class="stat"><b>{{ profile.stats.complaints }}</b><span>подтверждённых жалоб</span></div>
      </div>
    </section>

    <div v-if="actionError" class="error">{{ actionError }}</div>
    <p v-if="options?.chatBlocked" class="form-notice info profile-notice">
      Вы заблокировали {{ profile.username }} в чате: писать друг другу нельзя, пока вы не снимете блокировку.
    </p>
    <p v-if="sent" class="form-notice info profile-notice">
      Жалоба отправлена, решение придёт уведомлением.
      <router-link :to="'/complaints/' + sent.id" class="link">Открыть жалобу</router-link>
    </p>
    <ComplaintForm
      v-if="complaining"
      :user="{ id: userId, username: profile.username }"
      :options="options"
      :initial-category="String(route.query.complaint || '')"
      :initial-lot="Number(route.query.lot) || 0"
      @created="complaintCreated"
      @cancel="closeForm"
    />

    <section class="public-lots">
      <div class="home-block-head">
        <h2>Активные лоты <span class="count">{{ profile.activeLots.length }}</span></h2>
      </div>
      <div v-if="profile.activeLots.length === 0" class="empty">
        <p>{{ isMe ? 'Сейчас у вас нет активных лотов' : 'Сейчас у пользователя нет активных лотов' }}</p>
        <router-link to="/lots" class="link">Смотреть другие лоты</router-link>
      </div>
      <div v-else class="grid grid-4">
        <LotCard v-for="lot in profile.activeLots" :key="lot.id" :lot="lot" />
      </div>
    </section>
  </div>
</template>
