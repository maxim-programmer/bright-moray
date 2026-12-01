<script setup>
// Продление аукциона при поздних ставках: «ставка в последние …» (окно), «продлить на …»
// и галочка «не продлевать». Значения — секунды, как в DurationInput.
import DurationInput from './DurationInput.vue'
import { ANTI_SNIPE_UNITS } from '../auctionParams'

defineProps({
  defaultWindow: { type: Number, default: null }, // серые подсказки в пустых полях
  defaultExtend: { type: Number, default: null },
  disabled: { type: Boolean, default: false }
})

const windowSec = defineModel('window', { default: null })
const extendSec = defineModel('extend', { default: null })
const off = defineModel('off', { default: false })
</script>

<template>
  <div class="anti-snipe-fields">
    <label class="check">
      <input v-model="off" type="checkbox" :disabled="disabled" />
      Не продлевать аукцион
    </label>
    <template v-if="!off">
      <div class="field">
        Ставка в последние
        <DurationInput v-model="windowSec" :units="ANTI_SNIPE_UNITS" :placeholder="defaultWindow" label="Ставка в последние" :disabled="disabled" />
      </div>
      <div class="field">
        Продлить на
        <DurationInput v-model="extendSec" :units="ANTI_SNIPE_UNITS" :placeholder="defaultExtend" label="Продлить на" :disabled="disabled" />
      </div>
    </template>
  </div>
</template>
