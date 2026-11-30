<script setup>
// Ввод длительности по частям: отдельное поле на каждую единицу (сутки, часы, минуты или секунды).
// Значение — секунды: null, пока все поля пусты (тогда в полях серым показано значение по умолчанию),
// NaN, если в каком-то поле не целое неотрицательное число.
import { computed, reactive, watch } from 'vue'
import { UNIT_LABELS, partsToSeconds, secondsToParts } from '../auctionParams'

const props = defineProps({
  modelValue: { type: Number, default: null },
  units: { type: Array, required: true }, // например ['d', 'h', 'm']
  placeholder: { type: Number, default: null }, // секунды, которые будут применены, если поля пусты
  label: { type: String, default: '' }, // для скринридеров
  disabled: { type: Boolean, default: false }
})
const emit = defineEmits(['update:modelValue'])

const parts = reactive({})

function fill(seconds) {
  const next = secondsToParts(seconds, props.units)
  for (const unit of props.units) parts[unit] = next[unit]
}
fill(props.modelValue)

function current() {
  return partsToSeconds(Object.fromEntries(props.units.map((u) => [u, parts[u]])))
}

// Значение изменили снаружи (например, форму заполнили заново) — обновляем поля.
// Если оно совпадает с тем, что и так введено, поля не трогаем: иначе стёрся бы незаконченный ввод.
watch(
  () => props.modelValue,
  (value) => {
    if (!Object.is(value ?? null, current())) fill(value)
  }
)

const hints = computed(() => secondsToParts(props.placeholder, props.units))
const invalid = computed(() => Number.isNaN(props.modelValue))

function onInput(unit, event) {
  parts[unit] = event.target.value
  emit('update:modelValue', current())
}

// В поле типа number браузер пропускает «e», «+», «-», «.» — а нам нужны только целые числа
function blockKeys(event) {
  if (['e', 'E', '+', '-', '.', ','].includes(event.key)) event.preventDefault()
}
</script>

<template>
  <div class="duration-input" :class="{ invalid }">
    <label v-for="unit in units" :key="unit" class="duration-part">
      <input
        type="number"
        inputmode="numeric"
        min="0"
        step="1"
        :value="parts[unit]"
        :placeholder="hints[unit]"
        :disabled="disabled"
        :aria-label="label ? `${label}: ${UNIT_LABELS[unit]}` : UNIT_LABELS[unit]"
        @input="onInput(unit, $event)"
        @keydown="blockKeys"
      />
      <span>{{ UNIT_LABELS[unit] }}</span>
    </label>
  </div>
</template>
