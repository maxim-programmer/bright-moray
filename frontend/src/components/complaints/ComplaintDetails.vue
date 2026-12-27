<script setup>
import { computed } from 'vue'
import { formatDate } from '../../store'
import { complaintStatusText, complaintStatusClass, complaintOutcome, categoryLabel } from '../../complaints'
import ComplaintMessages from './ComplaintMessages.vue'

// Жалоба: стороны, описание, скриншоты, приложенная переписка и решение. Общая для пользователя и
// администратора (admin — ссылки ведут в панель). Тот, на кого пожаловались, получает жалобу без
// описания и доказательств — эти блоки тогда не показываются. Переписку по жалобе на общение администратор
// открывает отдельно (AdminComplaintView): каждое чтение пишется в журнал.
const props = defineProps({
  complaint: { type: Object, required: true },
  admin: { type: Boolean, default: false }
})

const c = computed(() => props.complaint)
const userLink = (id) => (props.admin ? '/admin/users/' : '/users/') + id
const lotLink = computed(() => (props.admin ? '/admin/auctions/' : '/lots/') + c.value.lotId)
const outcome = computed(() => complaintOutcome(c.value, formatDate))
</script>

<template>
  <div class="complaint-card">
    <h2>
      Жалоба №{{ c.id }}
      <span class="pill" :class="complaintStatusClass(c.status)">{{ complaintStatusText(c.status) }}</span>
    </h2>
    <dl class="kv">
      <dt>Категория</dt><dd>{{ categoryLabel(c.category) }}</dd>
      <template v-if="c.category !== 'other'"><dt>Причина</dt><dd>{{ c.typeLabel }}</dd></template>
      <template v-if="c.lotId">
        <dt>Лот</dt>
        <dd><router-link :to="lotLink" class="link">{{ c.lotTitle }}</router-link></dd>
      </template>
      <template v-if="c.author.id">
        <dt>Подал</dt>
        <dd><router-link :to="userLink(c.author.id)" class="link">{{ c.author.username }}</router-link></dd>
      </template>
      <dt>На кого</dt>
      <dd>
        <router-link :to="userLink(c.target.id)" class="link">{{ c.target.username }}</router-link>
        <span v-if="c.targetWas" class="muted"> (на момент жалобы — {{ c.targetWas }})</span>
      </dd>
      <dt>Подана</dt><dd>{{ formatDate(c.createdAt) }}</dd>
      <template v-if="c.status !== 'open'">
        <dt>Рассмотрена</dt><dd>{{ c.resolvedAt ? formatDate(c.resolvedAt) : '—' }}</dd>
        <dt>Решение</dt><dd class="complaint-outcome">{{ outcome }}</dd>
        <dt>Комментарий</dt><dd class="complaint-text">{{ c.resolution || '—' }}</dd>
      </template>
    </dl>
    <p v-if="!c.mine" class="muted small">
      {{ c.author.id ? 'Описание и доказательства видят' : 'Описание, доказательства и имя заявителя видят' }} только автор жалобы и администратор.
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
      <ComplaintMessages :messages="c.messages" :complaint="c" :admin="admin" />
    </div>
  </template>
</template>
