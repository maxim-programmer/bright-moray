<script setup>
import { state } from '../store'
import NotificationBell from './notifications/NotificationBell.vue'
</script>

<template>
  <header class="header">
    <div class="header-inner">
      <router-link to="/" class="logo">Аукционы общежития</router-link>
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
