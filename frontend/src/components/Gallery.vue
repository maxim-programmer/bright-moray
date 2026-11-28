<script setup>
import { ref, computed, watch } from 'vue'

// Галерея лота: большое фото, стрелки и полоска миниатюр (если фото больше одного).
const props = defineProps({
  images: { type: Array, required: true }, // [{ url, thumb }], первое — главное
  alt: { type: String, default: '' }
})

const index = ref(0)
const count = computed(() => props.images.length)
const current = computed(() => props.images[index.value] || props.images[0])

// после изменения набора (например, автор убрал фото) не оставляем индекс за границей
watch(count, (n) => {
  if (index.value >= n) index.value = 0
})

function go(step) {
  index.value = (index.value + step + count.value) % count.value
}
</script>

<template>
  <div v-if="current" class="gallery">
    <div class="gallery-main">
      <img class="lot-image" :src="current.url" :alt="alt" />
      <template v-if="count > 1">
        <button type="button" class="gallery-nav prev" aria-label="Предыдущее фото" @click="go(-1)">‹</button>
        <button type="button" class="gallery-nav next" aria-label="Следующее фото" @click="go(1)">›</button>
        <span class="gallery-count">{{ index + 1 }} / {{ count }}</span>
      </template>
    </div>
    <div v-if="count > 1" class="gallery-thumbs">
      <button
        v-for="(img, i) in images"
        :key="img.url"
        type="button"
        class="gallery-thumb"
        :class="{ active: i === index }"
        :aria-label="'Фото ' + (i + 1)"
        @click="index = i"
      >
        <img :src="img.thumb || img.url" alt="" loading="lazy" />
      </button>
    </div>
  </div>
</template>
