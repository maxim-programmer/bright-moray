<script setup>
import { computed } from 'vue'
import { formatDate } from '../../store'
import { complaintStatusText, complaintStatusClass, complaintOutcome } from '../../complaints'

// Жалоба: стороны, описание, скриншоты, приложенная переписка и решение. Общая для пользователя и
// администратора (admin — ссылки ведут в панель). Тот, на кого пожаловались, получает жалобу без
// описания и доказательств — эти блоки тогда не показываются.
const props = defineProps({
  complaint: { type: Object, required: true },
  admin: { type: Boolean, default: false }
})

const c = computed(() => props.complaint)
const userLink = (id) => (props.admin ? '/admin/users/' : '/users/') + id
const lotLink = computed(() => (props.admin ? '/admin/auctions/' : '/lots/') + c.value.lotId)
const outcome = computed(() => complaintOutcome(c.value, formatDate))

function sender(m) {
  if (m.senderId == null) return 'Система'
  if (m.senderId === c.value.author.id) return c.value.author.username
  if (m.senderId === c.value.target.id) return c.value.target.username
  return '№' + m.senderId
}

function side(m) {
  if (m.senderId == null) return 'system'
  return m.senderId === c.value.author.id ? 'author' : 'target'
}
</script>

<template>
  <div class="complaint-card">
    <h2>
      Жалоба №{{ c.id }}
      <span class="pill" :class="complaintStatusClass(c.status)">{{ complaintStatusText(c.status) }}</span>
    </h2>
    <dl class="kv">
      <dt>Лот</dt>
      <dd><router-link :to="lotLink" class="link">{{ c.lotTitle }}</router-link></dd>
      <dt>Причина</dt><dd>{{ c.typeLabel }}</dd>
      <dt>Подал</dt>
      <dd><router-link :to="userLink(c.author.id)" class="link">{{ c.author.username }}</router-link> · {{ c.author.name }}</dd>
      <dt>На кого</dt>
      <dd><router-link :to="userLink(c.target.id)" class="link">{{ c.target.username }}</router-link> · {{ c.target.name }}</dd>
      <dt>Подана</dt><dd>{{ formatDate(c.createdAt) }}</dd>
      <template v-if="c.status !== 'open'">
        <dt>Рассмотрена</dt><dd>{{ c.resolvedAt ? formatDate(c.resolvedAt) : '—' }}</dd>
        <dt>Решение</dt><dd class="complaint-outcome">{{ outcome }}</dd>
        <dt>Комментарий</dt><dd class="complaint-text">{{ c.resolution || '—' }}</dd>
      </template>
    </dl>
    <p v-if="!c.mine" class="muted small">
      Описание и доказательства видят только автор жалобы и администратор.
    </p>
  </div>

  <template v-if="c.mine">
    <div class="complaint-card">
      <h3>Описание</h3>
      <p class="complaint-text">{{ c.description }}</p>
      <template v-if="c.images && c.images.length">
        <h3>Скриншоты</h3>
        <div class="complaint-gallery">
          <a v-for="im in c.images" :key="im.url" :href="im.url" target="_blank" rel="noopener">
            <img :src="im.thumb || im.url" alt="Скриншот" />
          </a>
        </div>
      </template>
    </div>

    <div v-if="c.messages && c.messages.length" class="complaint-card">
      <h3>Переписка сторон</h3>
      <p class="muted small">Копия последних сообщений на момент подачи жалобы.</p>
      <ol class="complaint-chat">
        <li v-for="m in c.messages" :key="m.id" :class="side(m)">
          <div class="meta">
            <b v-if="m.senderId != null">{{ sender(m) }}</b>
            <span class="muted">{{ formatDate(m.createdAt) }}</span>
          </div>
          <div class="complaint-text">{{ m.body }}</div>
        </li>
      </ol>
    </div>
  </template>
</template>
