<script setup>
import AppHeader from './components/AppHeader.vue'
import ChatWidget from './components/chat/ChatWidget.vue'
import NotificationToasts from './components/notifications/NotificationToasts.vue'
import FreezeBanner from './components/rating/FreezeBanner.vue'
import { state } from './store'
</script>

<template>
  <AppHeader />
  <FreezeBanner />
  <main class="container" :class="{ wide: $route.path === '/lots' || $route.path === '/' || $route.path.startsWith('/admin') }">
    <div v-if="state.initError" class="error">{{ state.initError }}</div>
    <!-- ключ по path, а не fullPath: смена фильтров (query) не пересоздаёт страницу -->
    <router-view :key="$route.path" />
  </main>
  <!-- плавающая кнопка чата: видна только вошедшему пользователю -->
  <ChatWidget />
  <NotificationToasts v-if="state.user" />
</template>
