<script setup>
import { formatDate } from '../../store'
import { formatDelta } from '../../rating'

// Список изменений рейтинга (RatingChange[]); общий для профиля и админ-панели
defineProps({
  history: { type: Array, required: true },
  admin: { type: Boolean, default: false } // ссылки лотов ведут в админку
})
</script>

<template>
  <ul class="rating-history">
    <li v-for="c in history" :key="c.id" class="rating-row">
      <span class="rating-delta" :class="c.delta > 0 ? 'up' : 'down'">{{ formatDelta(c.delta) }}</span>
      <span class="rating-what">
        <b>{{ c.kindLabel }}</b>
        <span class="muted">{{ c.reason }}</span>
        <span class="rating-links">
          <router-link v-if="c.lotId" :to="(admin ? '/admin/lots/' : '/lots/') + c.lotId" class="link small">лот</router-link>
          <router-link v-if="c.complaintId" :to="(admin ? '/admin/complaints/' : '/complaints/') + c.complaintId" class="link small">жалоба</router-link>
        </span>
      </span>
      <span class="rating-after">
        <b>{{ c.ratingAfter }}</b>
        <span class="muted small">{{ formatDate(c.createdAt) }}</span>
      </span>
    </li>
  </ul>
</template>
