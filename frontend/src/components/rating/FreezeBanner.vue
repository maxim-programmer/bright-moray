<script setup>
import { state } from '../../store'
import { freezeTermText } from '../../rating'
</script>

<template>
  <div v-if="state.user && state.user.frozen" class="freeze-banner" role="status">
    <div class="freeze-inner">
      <b>Аккаунт заморожен {{ freezeTermText(state.user.frozenUntil) }}.</b>
      Ставки, создание лотов и сообщения в чате недоступны.
      <span v-if="state.user.frozenReason">Причина: {{ state.user.frozenReason }}</span>
      <router-link to="/profile#rating" class="link">Мой рейтинг</router-link>
    </div>
  </div>
</template>
