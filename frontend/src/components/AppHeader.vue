<script setup>
import { state } from '../store'
import NotificationBell from './notifications/NotificationBell.vue'
</script>

<template>
  <header class="header">
    <div class="header-inner">
      <router-link to="/" class="logo" aria-label="MorayBite — на главную">
        <!-- знак: круг с откушенным краем — «укус мурены», лот забран -->
        <svg class="logo-mark" viewBox="0 0 24 24" aria-hidden="true">
          <defs>
            <mask id="logo-bite">
              <rect width="24" height="24" fill="#fff" />
              <circle cx="20.5" cy="5.5" r="3.5" fill="#000" />
              <circle cx="22" cy="11.5" r="3" fill="#000" />
            </mask>
          </defs>
          <circle cx="11" cy="13" r="10" fill="currentColor" mask="url(#logo-bite)" />
        </svg>
        <span>MorayBite</span>
      </router-link>
      <nav class="nav">
        <router-link to="/" class="nav-link" exact-active-class="active">Главная</router-link>
        <router-link to="/lots" class="nav-link" exact-active-class="active">Лоты</router-link>
        <router-link to="/create" class="nav-link" active-class="active">Создать лот</router-link>
        <router-link
          v-if="state.user"
          to="/profile"
          class="nav-link"
          :class="{ active: $route.path === '/profile' || $route.path === '/settings' }"
        >
          Профиль<span class="nav-user">· {{ state.user.username }}</span>
        </router-link>
      </nav>
      <div class="nav-auth">
        <NotificationBell v-if="state.user" />
        <router-link v-if="state.user && state.user.role === 'admin'" to="/admin" class="button small outline-white admin-button">
          Панель администратора
        </router-link>
        <template v-if="!state.user">
          <router-link to="/login" class="nav-link">Вход</router-link>
          <router-link to="/register" class="button small outline-white">Регистрация</router-link>
        </template>
      </div>
    </div>
  </header>
</template>
