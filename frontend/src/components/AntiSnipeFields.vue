<script setup>
// Поля антиснайпа: окно (за сколько до конца ставка продлевает аукцион), продление (на сколько)
// и галочка «не продлять». Значения — секунды, как в DurationInput.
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
      Не продлять аукцион
    </label>
    <template v-if="!off">
      <div class="field">
        Антиснайп начинает действовать за
        <DurationInput v-model="windowSec" :units="ANTI_SNIPE_UNITS" :placeholder="defaultWindow" label="Окно антиснайпа" :disabled="disabled" />
        <small class="hint">Ставка в последние минуты до конца аукциона продлит его.</small>
      </div>
      <div class="field">
        Аукцион продлевается на
        <DurationInput v-model="extendSec" :units="ANTI_SNIPE_UNITS" :placeholder="defaultExtend" label="Продление антиснайпа" :disabled="disabled" />
      </div>
    </template>
  </div>
</template>
