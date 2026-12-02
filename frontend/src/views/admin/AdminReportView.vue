<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { adminApi } from '../../api'
import { formatDate } from '../../store'
import { reportStatusText, reportStatusClass } from './reports'
import { useLoader, useAction } from './useAdmin'

// Карточка жалобы на переписку. Сама переписка не грузится автоматически: администратор открывает её
// осознанно, и каждое чтение (прикреплённые сообщения или страница всей переписки) сервер пишет в журнал.

const route = useRoute()
const id = computed(() => Number(route.params.id))

const report = ref(null)
const notFound = ref(false)
const loadReport = useLoader(() => adminApi.chatReport(id.value))

async function refresh() {
  const data = await loadReport.run()
  if (data) report.value = data.report
  else if (loadReport.status.value === 404) notFound.value = true
}

const isOpen = computed(() => report.value?.status === 'open')

/* --- прикреплённые сообщения --- */

const evidence = ref(null) // [Message] после загрузки
const loadEvidence = useLoader(() => adminApi.chatEvidence(id.value))

async function showEvidence() {
  const data = await loadEvidence.run()
  if (!data) return
  evidence.value = data.messages
  report.value = data.report
}

/* --- вся переписка до подачи жалобы (только нерассмотренная жалоба) --- */

const PAGE = 50
const dialogMessages = ref(null) // [Message] от старых к новым
const dialogHasMore = ref(false)
const loadDialog = useLoader((before) => adminApi.chatReportMessages(id.value, { before, limit: PAGE }))

async function showDialog(older = false) {
  const before = older && dialogMessages.value?.length ? dialogMessages.value[0].id : undefined
  const data = await loadDialog.run(before)
  if (!data) {
    if (loadDialog.status.value === 409) refresh() // жалобу успели рассмотреть
    return
  }
  report.value = data.report
  dialogMessages.value = older ? [...data.messages, ...dialogMessages.value] : data.messages
  dialogHasMore.value = data.hasMore
}

/* --- решение --- */

const decision = ref('resolved')
const resolution = ref('')
const action = useAction()

async function resolve() {
  const data = await action.exec(() =>
    adminApi.resolveChatReport(id.value, { status: decision.value, resolution: resolution.value.trim() })
  )
  if (!data) {
    refresh() // 409 already_resolved: жалобу рассмотрел другой администратор — показываем его решение
    return
  }
  report.value = data.report
  dialogMessages.value = null // вся переписка закрытой жалобы недоступна
  resolution.value = ''
}

/* --- отображение --- */

function author(m) {
  const r = report.value
  if (m.senderId == null) return 'Система'
  if (m.senderId === r.reporter.id) return r.reporter.username
  if (m.senderId === r.reported.id) return r.reported.username
  return '№' + m.senderId
}

function side(m) {
  const r = report.value
  if (m.senderId == null) return 'system'
  return m.senderId === r.reported.id ? 'reported' : 'reporter'
}

onMounted(refresh)
</script>

<template>
  <router-link to="/admin/reports" class="admin-link">← К списку жалоб</router-link>

  <div v-if="notFound" class="admin-card"><h2>Жалоба не найдена</h2></div>
  <div v-else-if="loadReport.error.value && !report" class="error">{{ loadReport.error.value }}</div>
  <div v-else-if="!report" class="muted">Загрузка…</div>

  <template v-else>
    <div class="admin-card">
      <h2>
        Жалоба №{{ report.id }}
        <span class="pill" :class="reportStatusClass(report.status)">{{ reportStatusText(report.status) }}</span>
      </h2>
      <dl class="kv">
        <dt>Подана</dt><dd>{{ formatDate(report.createdAt) }}</dd>
        <dt>Кто пожаловался</dt>
        <dd>
          <router-link :to="'/admin/users/' + report.reporter.id" class="admin-link">{{ report.reporter.username }}</router-link>
          · {{ report.reporter.name }}
        </dd>
        <dt>На кого</dt>
        <dd>
          <router-link :to="'/admin/users/' + report.reported.id" class="admin-link">{{ report.reported.username }}</router-link>
          · {{ report.reported.name }}
          · <router-link :to="{ path: '/admin/reports', query: { userId: report.reported.id, status: '' } }" class="admin-link">все жалобы на него</router-link>
        </dd>
        <dt>Причина</dt><dd class="report-reason">{{ report.reason }}</dd>
        <dt>Диалог</dt><dd>№{{ report.dialogId }}</dd>
        <dt>Прикреплено сообщений</dt><dd>{{ report.attached }}</dd>
        <template v-if="!isOpen">
          <dt>Рассмотрена</dt>
          <dd>
            {{ report.resolvedAt ? formatDate(report.resolvedAt) : '—' }}
            <template v-if="report.resolvedBy">
              · <router-link :to="'/admin/users/' + report.resolvedBy" class="admin-link">администратор №{{ report.resolvedBy }}</router-link>
            </template>
          </dd>
          <dt>Решение</dt><dd class="report-reason">{{ report.resolution || 'без комментария' }}</dd>
        </template>
      </dl>
    </div>

    <div class="admin-card">
      <h2>Переписка</h2>
      <p class="muted small">
        Переписку пользователей можно читать только по жалобе. Каждый просмотр записывается в журнал событий
        с вашим именем, номером жалобы и числом прочитанных сообщений.
      </p>
      <div class="admin-actions">
        <button class="button" type="button" :disabled="loadEvidence.loading.value" @click="showEvidence">
          {{ evidence ? 'Обновить' : 'Показать' }} прикреплённые сообщения ({{ report.attached }})
        </button>
        <button v-if="isOpen" class="button light" type="button" :disabled="loadDialog.loading.value" @click="showDialog(false)">
          {{ dialogMessages ? 'Обновить' : 'Открыть' }} всю переписку до жалобы
        </button>
      </div>
      <div v-if="loadEvidence.error.value" class="error">{{ loadEvidence.error.value }}</div>
      <div v-if="loadDialog.error.value" class="error">{{ loadDialog.error.value }}</div>

      <template v-if="evidence">
        <h3 class="chart-heading">Прикреплённые к жалобе (копии на момент подачи)</h3>
        <div v-if="!evidence.length" class="admin-empty">Сообщений нет.</div>
        <ol v-else class="report-messages">
          <li v-for="m in evidence" :key="'e' + m.id" :class="side(m)">
            <div class="report-meta">
              <b>{{ author(m) }}</b>
              <span class="muted small">{{ formatDate(m.createdAt) }}</span>
              <router-link v-if="m.lotId" :to="'/admin/lots/' + m.lotId" class="admin-link small">лот №{{ m.lotId }}</router-link>
            </div>
            <div class="report-body">{{ m.body }}</div>
          </li>
        </ol>
      </template>

      <template v-if="dialogMessages">
        <h3 class="chart-heading">Вся переписка до подачи жалобы</h3>
        <button v-if="dialogHasMore" class="button small light" type="button" :disabled="loadDialog.loading.value" @click="showDialog(true)">
          Загрузить более ранние (тоже запишется в журнал)
        </button>
        <div v-if="!dialogMessages.length" class="admin-empty">Сообщений нет.</div>
        <ol v-else class="report-messages">
          <li v-for="m in dialogMessages" :key="'d' + m.id" :class="side(m)">
            <div class="report-meta">
              <b>{{ author(m) }}</b>
              <span class="muted small">{{ formatDate(m.createdAt) }}</span>
              <router-link v-if="m.lotId" :to="'/admin/lots/' + m.lotId" class="admin-link small">лот №{{ m.lotId }}</router-link>
            </div>
            <div class="report-body">{{ m.body }}</div>
          </li>
        </ol>
      </template>
    </div>

    <form v-if="isOpen" class="admin-card" @submit.prevent="resolve">
      <h2>Решение</h2>
      <label class="radio-row"><input v-model="decision" type="radio" value="resolved" /> Нарушение подтверждено</label>
      <label class="radio-row"><input v-model="decision" type="radio" value="dismissed" /> Отклонить жалобу</label>
      <label class="field">
        Комментарий<span class="muted"> (необязательно)</span>
        <textarea v-model="resolution" rows="3" maxlength="1000"></textarea>
      </label>
      <p class="muted small">
        Решение не применяет мер к пользователю. Заморозить чат или заблокировать аккаунт можно в
        <router-link :to="'/admin/users/' + report.reported.id" class="admin-link">карточке {{ report.reported.username }}</router-link>.
      </p>
      <div v-if="action.error.value" class="error">{{ action.error.value }}</div>
      <div class="admin-actions">
        <button class="button" :class="{ danger: decision === 'resolved' }" type="submit" :disabled="action.busy.value">
          {{ action.busy.value ? 'Подождите…' : decision === 'resolved' ? 'Подтвердить нарушение' : 'Отклонить жалобу' }}
        </button>
      </div>
    </form>
  </template>
</template>
