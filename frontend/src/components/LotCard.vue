<script setup>
import {
  getPriceText,
  formatTimeShort,
  getStatus,
  getStatusText,
  getCategory,
  getSubcategory,
  isEndingSoon,
  bidsText
} from '../store'

defineProps({
  lot: { type: Object, required: true }
})
</script>

<template>
  <router-link :to="'/lots/' + lot.id" class="card">
    <div class="card-image">
      <img :src="lot.thumb || lot.image" :alt="lot.title" loading="lazy" />
      <span v-if="getStatus(lot) !== 'active'" class="badge" :class="getStatus(lot)">
        {{ getStatusText(lot) }}
      </span>
    </div>
    <div class="card-body">
      <div class="card-category">
        {{ getCategory(lot.category)?.name }}<template v-if="getSubcategory(lot.category, lot.subcategory)">
          · {{ getSubcategory(lot.category, lot.subcategory).name }}</template>
      </div>
      <div class="card-title">{{ lot.title }}</div>
      <div class="card-price">{{ getPriceText(lot) }}</div>
      <div class="card-meta">
        <span>{{ lot.bidsCount ? bidsText(lot.bidsCount) : 'без ставок' }}</span>
        <span v-if="getStatus(lot) === 'active'" :class="{ soon: isEndingSoon(lot) }">ещё {{ formatTimeShort(lot.endsAt) }}</span>
      </div>
    </div>
  </router-link>
</template>
