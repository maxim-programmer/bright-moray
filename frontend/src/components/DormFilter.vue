<script setup>
import { ref, computed } from 'vue'

// Фильтр каталога по общежитию: список строк, как дерево категорий слева.
// Общежитий может быть много, поэтому сначала видны первые несколько (и выбранное),
// остальные — по «Показать все»; при длинном списке появляется поиск по названию.
const props = defineProps({
  dorms: { type: Array, required: true }, // [{ id, name }]
  modelValue: { type: [String, Number], default: '' } // id выбранного или '' — все
})
const emit = defineEmits(['update:modelValue'])

const COLLAPSED = 5 // столько строк видно, пока список свёрнут
const SEARCH_FROM = 8 // с какого количества общежитий показывать поиск

const query = ref('')
const expanded = ref(false)

const selectedId = computed(() => String(props.modelValue || ''))
const needle = computed(() => query.value.trim().toLocaleLowerCase('ru'))

const visible = computed(() => {
  if (needle.value) return props.dorms.filter((d) => d.name.toLocaleLowerCase('ru').includes(needle.value))
  if (expanded.value || props.dorms.length <= COLLAPSED + 1) return props.dorms
  const head = props.dorms.slice(0, COLLAPSED)
  // выбранное общежитие видно всегда, даже если оно дальше по списку
  const picked = props.dorms.find((d) => String(d.id) === selectedId.value)
  return picked && !head.includes(picked) ? [...head, picked] : head
})
const hiddenCount = computed(() => (needle.value ? 0 : props.dorms.length - visible.value.length))

function pick(id) {
  emit('update:modelValue', id === '' ? '' : String(id))
}
</script>

<template>
  <div class="field dorm-filter">
    <span class="dorm-title">Общежитие</span>
    <input
      v-if="dorms.length >= SEARCH_FROM"
      v-model="query"
      type="search"
      class="dorm-search"
      placeholder="Найти общежитие"
      aria-label="Найти общежитие"
    />
    <ul class="option-list" role="radiogroup" aria-label="Общежитие">
      <li v-if="!needle">
        <button
          type="button"
          class="option"
          role="radio"
          :aria-checked="!selectedId"
          :class="{ selected: !selectedId }"
          @click="pick('')"
        >
          Все общежития
        </button>
      </li>
      <li v-for="dorm in visible" :key="dorm.id">
        <button
          type="button"
          class="option"
          role="radio"
          :aria-checked="selectedId === String(dorm.id)"
          :class="{ selected: selectedId === String(dorm.id) }"
          @click="pick(dorm.id)"
        >
          {{ dorm.name }}
        </button>
      </li>
      <li v-if="needle && !visible.length" class="option-empty">Ничего не нашлось</li>
    </ul>
    <button v-if="hiddenCount > 0" type="button" class="link small option-more" @click="expanded = true">
      Показать все · {{ dorms.length }}
    </button>
    <button
      v-else-if="expanded && !needle && dorms.length > COLLAPSED + 1"
      type="button"
      class="link small option-more"
      @click="expanded = false"
    >
      Свернуть
    </button>
  </div>
</template>
