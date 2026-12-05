<script setup>
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { useRoute } from 'vue-router'
import LotCard from '../components/LotCard.vue'
import { api } from '../api'
import { openDialog } from '../chat'
import { state, handleApiError } from '../store'

// Публичный профиль: то, что видят о пользователе другие. Сервер отдаёт только публичные поля
// (без пароля, ID аккаунта, роли и сведений о блокировке) — здесь ничего сверх них не показываем.
// ID пользователя есть только в адресе страницы: его берут из лота, ставки или чата.

const route = useRoute()
const profile = ref(null)
const loading = ref(true)
const notFound = ref(false)
const error = ref('')
let alive = true

const userId = computed(() => Number(route.params.id))
const isMe = computed(() => !!state.user && state.user.id === userId.value)
const displayName = computed(() => (profile.value ? profile.value.name || profile.value.username : ''))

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

onMounted(load)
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
      <div class="avatar" aria-hidden="true">{{ displayName[0] }}</div>
      <div class="profile-info">
        <h1>{{ displayName }}</h1>
        <div class="profile-meta">
          <span>@{{ profile.username }}</span>
          <span>{{ profile.dorm || 'Общежитие не указано' }}</span>
        </div>
      </div>
      <div class="profile-actions">
        <router-link v-if="isMe" to="/profile" class="button small light">Мой профиль</router-link>
        <button v-else-if="state.user" class="button small" type="button" @click="write">Написать</button>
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

    <section class="public-lots">
      <div class="home-block-head">
        <h2>Активные лоты <span class="count">{{ profile.activeLots.length }}</span></h2>
      </div>
      <div v-if="profile.activeLots.length === 0" class="empty">
        <p>{{ isMe ? 'Сейчас у вас нет активных лотов.' : 'Сейчас у пользователя нет активных лотов.' }}</p>
        <router-link to="/lots" class="link">Смотреть другие аукционы →</router-link>
      </div>
      <div v-else class="grid grid-4">
        <LotCard v-for="lot in profile.activeLots" :key="lot.id" :lot="lot" />
      </div>
    </section>
  </div>
</template>
