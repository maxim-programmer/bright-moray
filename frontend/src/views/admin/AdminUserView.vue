<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { useRoute } from 'vue-router'
import Pagination from '../../components/Pagination.vue'
import ActivityCharts from '../../components/admin/ActivityCharts.vue'
import ConfirmDialog from '../../components/admin/ConfirmDialog.vue'
import ReasonDialog from '../../components/admin/ReasonDialog.vue'
import AdminRatingCard from '../../components/admin/AdminRatingCard.vue'
import { FREEZE_TERMS, freezeTermText } from '../../rating'
import { vStack } from '../../components/admin/stackTable'
import { adminApi } from '../../api'
import { state, formatDate, formatMoney, getDormLabel } from '../../store'
import { adminStatusText, statusClass } from '../../status'
import EventDetails from '../../components/admin/EventDetails.vue'
import { dayStart, dayEnd } from './format'
import { PRESETS, presetPeriod, periodError } from './period'
import { useLoader, useAction } from './useAdmin'

const route = useRoute()
const id = computed(() => Number(route.params.id))

const user = ref(null)
const stats = ref(null)
const notFound = ref(false)
const isDate = (v) => typeof v === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(v)
const from = ref(isDate(route.query.from) ? route.query.from : '')
const to = ref(isDate(route.query.to) ? route.query.to : '')
const applied = ref({ from: from.value, to: to.value }) // период, который прошёл проверку
const badPeriod = ref('')
const tab = ref('activity')

const loadUser = useLoader(() => adminApi.user(id.value))
const loadStats = useLoader(() => adminApi.userStats(id.value, { from: dayStart(from.value), to: dayEnd(to.value) }))

async function refreshUser() {
  const data = await loadUser.run()
  if (data) {
    user.value = data.user
    if (!applied.value.from && !applied.value.to) stats.value = data.stats
    else refreshStats() // карточка отдаёт статистику за всё время, а выбран период
  } else if (loadUser.status.value === 404) {
    notFound.value = true
  }
}

async function refreshStats() {
  const data = await loadStats.run()
  if (data) stats.value = data
}

/* --- вкладки: активность, лоты, ставки --- */

const eventType = ref('')
const eventTypes = ref({ types: [], groups: [] })
const events = ref([])
const lots = ref([])
const bids = ref([])
const pages = ref({ activity: [1, 1], lots: [1, 1], bids: [1, 1] }) // [страница, всего страниц]

const loadTab = useLoader(async () => {
  const [page] = pages.value[tab.value]
  if (tab.value === 'activity') {
    return adminApi.userActivity(id.value, { type: eventType.value, from: dayStart(from.value), to: dayEnd(to.value), page })
  }
  if (tab.value === 'lots') return adminApi.userLots(id.value, { page })
  return adminApi.userBids(id.value, { page })
})

async function refreshTab() {
  const data = await loadTab.run()
  if (!data) return
  if (tab.value === 'activity') events.value = data.events
  else if (tab.value === 'lots') lots.value = data.lots
  else bids.value = data.bids
  pages.value[tab.value] = [data.page, data.totalPages]
}

function setTab(name) {
  tab.value = name
  refreshTab()
}

function goTo(p) {
  pages.value[tab.value][0] = p
  refreshTab()
}

const METRICS = [
  { key: 'events', name: 'События' },
  { key: 'bidsPlaced', name: 'Ставки' },
  { key: 'lotsCreated', name: 'Созданные лоты' }
]
const fetchStats = (period) => adminApi.userStats(id.value, period)

function setPeriod(p) {
  from.value = p.from
  to.value = p.to
  applyPeriod()
}

function applyPeriod() {
  badPeriod.value = periodError(from.value, to.value)
  if (badPeriod.value) return
  applied.value = { from: from.value, to: to.value }
  pages.value.activity[0] = 1
  refreshStats()
  if (tab.value === 'activity') refreshTab()
}

/* --- блокировка --- */

const dialog = ref('') // '' | 'block' | 'unblock' | 'freeze' | 'unfreeze'
const action = useAction()

function open(kind) {
  action.error.value = ''
  dialog.value = kind
}

async function block(reason) {
  const updated = await action.exec(() => adminApi.blockUser(id.value, reason))
  if (updated) {
    dialog.value = ''
    await refreshUser()
    if (tab.value === 'activity') refreshTab()
  }
}

async function unblock() {
  const updated = await action.exec(() => adminApi.unblockUser(id.value))
  if (updated) {
    dialog.value = ''
    await refreshUser()
    if (tab.value === 'activity') refreshTab()
  }
}

/* --- заморозка: вход и просмотр работают, ставки, новые лоты и чат — нет --- */

const freezeDays = ref('') // '' — бессрочно

async function freeze(reason) {
  const body = { reason }
  if (freezeDays.value) body.days = Number(freezeDays.value)
  const updated = await action.exec(() => adminApi.freezeUser(id.value, body))
  if (updated) {
    dialog.value = ''
    await refreshUser()
    if (tab.value === 'activity') refreshTab()
  }
}

async function unfreeze() {
  const updated = await action.exec(() => adminApi.unfreezeUser(id.value))
  if (updated) {
    dialog.value = ''
    await refreshUser()
    if (tab.value === 'activity') refreshTab()
  }
}

const isSelf = computed(() => state.user && user.value && state.user.id === user.value.id)

onMounted(async () => {
  adminApi.eventTypes().then((t) => (eventTypes.value = t), () => {})
  await refreshUser()
  if (user.value) refreshTab()
})
watch(eventType, () => {
  pages.value.activity[0] = 1
  refreshTab()
})
</script>

<template>
  <router-link to="/admin/users" class="admin-link">← К списку пользователей</router-link>

  <div v-if="notFound" class="admin-card"><h2>Пользователь не найден</h2></div>
  <div v-else-if="loadUser.error.value" class="error">{{ loadUser.error.value }}</div>
  <div v-else-if="!user" class="muted">Загрузка…</div>

  <template v-else>
    <div class="admin-card">
      <h2>
        {{ user.username }}
        <span class="pill" :class="user.role === 'admin' ? 'good' : 'neutral'">{{ user.role === 'admin' ? 'Администратор' : 'Пользователь' }}</span>
        <span v-if="user.blocked" class="pill cancelled">Заблокирован</span>
        <span v-if="user.frozen" class="pill bad">{{ user.frozenAuto ? 'Заморожен из-за рейтинга' : 'Заморожен' }}</span>
      </h2>
      <dl class="kv">
        <dt>ID</dt><dd>{{ user.id }}</dd>
        <dt>Имя</dt><dd>{{ user.name }}</dd>
        <dt>Общежитие</dt><dd>{{ user.dormId ? getDormLabel(user.dormId) : '—' }}</dd>
        <dt>Зарегистрирован</dt><dd>{{ formatDate(user.createdAt) }}</dd>
        <dt>Последняя активность</dt><dd>{{ user.lastActivity ? formatDate(user.lastActivity) : '—' }}</dd>
        <template v-if="user.blocked">
          <dt>Заблокирован</dt><dd>{{ formatDate(user.blockedAt) }}<template v-if="user.blockedBy"> · администратор №{{ user.blockedBy }}</template></dd>
          <dt>Причина блокировки</dt><dd>{{ user.blockedReason || 'не указана' }}</dd>
        </template>
        <template v-if="user.frozen">
          <dt>Заморожен</dt>
          <dd>
            {{ user.frozenAt ? formatDate(user.frozenAt) : '—' }}
            <template v-if="user.frozenBy"> · администратор №{{ user.frozenBy }}</template>
            <template v-else-if="user.frozenAuto"> · автоматически</template>
            · {{ freezeTermText(user.frozenUntil) }}
          </dd>
          <dt>Причина заморозки</dt><dd>{{ user.frozenReason || 'не указана' }}</dd>
        </template>
        <dt>Жалобы по сделкам</dt>
        <dd><router-link :to="{ path: '/admin/complaints', query: { userId: user.id, status: '' } }" class="admin-link">поданные пользователем и на него</router-link></dd>
        <dt>Жалобы на чат</dt>
        <dd><router-link :to="{ path: '/admin/reports', query: { userId: user.id, status: '' } }" class="admin-link">жалобы на пользователя</router-link></dd>
      </dl>
      <div v-if="action.error.value && !dialog" class="error">{{ action.error.value }}</div>
      <div class="admin-actions">
        <template v-if="user.role !== 'admin' && !isSelf">
          <button v-if="!user.blocked" class="button danger" type="button" @click="open('block')">Заблокировать</button>
          <button v-else class="button" type="button" @click="open('unblock')">Разблокировать</button>
          <button v-if="!user.frozen" class="button danger" type="button" @click="open('freeze')">Заморозить</button>
          <button v-else class="button light" type="button" @click="open('unfreeze')">Разморозить</button>
        </template>
        <span v-else class="muted small">Администратора заблокировать или заморозить нельзя.</span>
      </div>
    </div>

    <AdminRatingCard :user="user" @changed="refreshUser" />

    <div class="admin-card">
      <h2>Статистика</h2>
      <div class="sub-tabs">
        <button v-for="p in PRESETS" :key="p.days" type="button" @click="setPeriod(presetPeriod(p.days))">{{ p.name }}</button>
        <button type="button" @click="setPeriod({ from: '', to: '' })">Всё время</button>
      </div>
      <div class="admin-bar">
        <label class="field">С даты<input v-model="from" type="date" @change="applyPeriod" /></label>
        <label class="field">По дату<input v-model="to" type="date" @change="applyPeriod" /></label>
      </div>
      <div v-if="stats" class="stat-grid">
        <div class="stat-card"><div class="stat-value">{{ stats.lotsCreated }}</div><div class="stat-label">Создано лотов</div></div>
        <div class="stat-card"><div class="stat-value">{{ stats.bidsPlaced }}</div><div class="stat-label">Сделано ставок</div></div>
        <div class="stat-card"><div class="stat-value">{{ stats.participated }}</div><div class="stat-label">Аукционов с участием</div></div>
        <div class="stat-card"><div class="stat-value">{{ stats.won }}</div><div class="stat-label">Выиграно</div></div>
        <div class="stat-card"><div class="stat-value">{{ formatMoney(stats.spentTotal) }}</div><div class="stat-label">Потрачено</div></div>
        <div class="stat-card"><div class="stat-value">{{ stats.sold }}</div><div class="stat-label">Продано</div></div>
        <div class="stat-card"><div class="stat-value">{{ formatMoney(stats.earnedTotal) }}</div><div class="stat-label">Выручка</div></div>
        <div class="stat-card"><div class="stat-value">{{ stats.events }}</div><div class="stat-label">Событий в журнале</div></div>
      </div>
      <div v-if="badPeriod || loadStats.error.value" class="error">{{ badPeriod || loadStats.error.value }}</div>
      <h3 class="chart-heading">Активность по времени</h3>
      <ActivityCharts :from="applied.from" :to="applied.to" :fetch="fetchStats" :metrics="METRICS" />
    </div>

    <div class="sub-tabs">
      <button type="button" :class="{ active: tab === 'activity' }" @click="setTab('activity')">История активности</button>
      <button type="button" :class="{ active: tab === 'lots' }" @click="setTab('lots')">Лоты</button>
      <button type="button" :class="{ active: tab === 'bids' }" @click="setTab('bids')">Ставки</button>
    </div>
    <div v-if="loadTab.error.value" class="error">{{ loadTab.error.value }}</div>

    <template v-if="tab === 'activity'">
      <div class="admin-bar">
        <label class="field">
          Тип события
          <select v-model="eventType">
            <option value="">Все события</option>
            <optgroup label="Группы">
              <option v-for="g in eventTypes.groups" :key="g.type" :value="g.type">{{ g.label }}</option>
            </optgroup>
            <optgroup label="События">
              <option v-for="t in eventTypes.types" :key="t.type" :value="t.type">{{ t.label }}</option>
            </optgroup>
          </select>
        </label>
        <span class="muted small">Период — тот же, что у статистики выше.</span>
      </div>
      <div class="admin-table-wrap">
        <div v-if="!events.length && !loadTab.loading.value" class="admin-empty">Событий нет.</div>
        <table v-else v-stack class="admin-table">
          <thead><tr><th>Время</th><th>Событие</th><th>Исполнитель</th><th>Лот</th><th>Подробности</th></tr></thead>
          <tbody>
            <tr v-for="e in events" :key="e.id">
              <td class="nowrap">{{ formatDate(e.createdAt) }}</td>
              <td>{{ e.label }}</td>
              <td>
                <router-link v-if="e.actorId" :to="'/admin/users/' + e.actorId" class="admin-link">{{ e.actorUsername || '№' + e.actorId }}</router-link>
                <span v-else class="muted">{{ e.byAdmin ? 'терминал' : 'система' }}</span>
                <span v-if="e.byAdmin && e.actorId" class="pill good">админ</span>
              </td>
              <td><router-link v-if="e.lotId" :to="'/admin/lots/' + e.lotId" class="admin-link">№{{ e.lotId }}</router-link></td>
              <td class="details"><EventDetails :event="e" /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <div v-else-if="tab === 'lots'" class="admin-table-wrap">
      <div v-if="!lots.length && !loadTab.loading.value" class="admin-empty">Лотов нет.</div>
      <table v-else v-stack class="admin-table">
        <thead><tr><th>№</th><th>Название</th><th>Статус</th><th class="num">Цена</th><th class="num">Ставок</th><th>Создан</th></tr></thead>
        <tbody>
          <tr v-for="l in lots" :key="l.id">
            <td>{{ l.id }}</td>
            <td><router-link :to="'/admin/lots/' + l.id" class="admin-link">{{ l.title }}</router-link></td>
            <td><span class="pill" :class="statusClass(l)">{{ adminStatusText(l) }}</span></td>
            <td class="num">{{ formatMoney(l.currentPrice) }}</td>
            <td class="num">{{ l.bidsCount }}</td>
            <td class="nowrap">{{ formatDate(l.createdAt) }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-else class="admin-table-wrap">
      <div v-if="!bids.length && !loadTab.loading.value" class="admin-empty">Ставок нет.</div>
      <table v-else v-stack class="admin-table">
        <thead><tr><th>Время</th><th>Лот</th><th class="num">Ставка</th><th>Состояние</th></tr></thead>
        <tbody>
          <tr v-for="b in bids" :key="b.id">
            <td class="nowrap">{{ formatDate(b.createdAt) }}</td>
            <td><router-link :to="'/admin/auctions/' + b.lotId" class="admin-link">{{ b.lotTitle }}</router-link></td>
            <td class="num">{{ formatMoney(b.amount) }}</td>
            <td>
              <span v-if="b.lotStatus === 'cancelled'" class="pill cancelled">Аукцион отменён</span>
              <span v-else-if="b.leading" class="pill good">{{ b.lotStatus === 'finished' ? 'Выиграла' : 'Лидирует' }}</span>
              <span v-else class="pill neutral">Перебита</span>
              <span v-if="b.lotStatus !== 'cancelled'" class="muted small"> · {{ b.lotStatus === 'active' ? 'идёт' : 'завершён' }}</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <Pagination :page="pages[tab][0]" :total-pages="pages[tab][1]" @change="goTo" />
  </template>

  <ReasonDialog
    v-if="dialog === 'block'"
    title="Заблокировать пользователя"
    hint="Пользователь будет разлогинен и не сможет войти или делать ставки, пока вы его не разблокируете."
    confirm-text="Заблокировать"
    :required="false"
    danger
    :busy="action.busy.value"
    :error="action.error.value"
    @confirm="block"
    @cancel="dialog = ''"
  />
  <ReasonDialog
    v-if="dialog === 'freeze'"
    title="Заморозить пользователя"
    hint="Пользователь сможет входить, смотреть лоты и читать переписку, но не сможет делать ставки, создавать лоты и писать сообщения."
    confirm-text="Заморозить"
    :required="false"
    danger
    :busy="action.busy.value"
    :error="action.error.value"
    @confirm="freeze"
    @cancel="dialog = ''"
  >
    <label class="field">
      Срок
      <select v-model="freezeDays">
        <option value="">Бессрочно (до решения администратора)</option>
        <option v-for="t in FREEZE_TERMS" :key="t.days" :value="String(t.days)">{{ t.name }}</option>
      </select>
    </label>
  </ReasonDialog>
  <ConfirmDialog
    v-if="dialog === 'unfreeze'"
    title="Разморозить пользователя?"
    hint="Пользователь снова сможет делать ставки, создавать лоты и писать сообщения."
    confirm-text="Разморозить"
    :busy="action.busy.value"
    :error="action.error.value"
    @confirm="unfreeze"
    @cancel="dialog = ''"
  />
  <ConfirmDialog
    v-if="dialog === 'unblock'"
    title="Разблокировать пользователя?"
    hint="Пользователь снова сможет войти, создавать лоты и делать ставки."
    confirm-text="Разблокировать"
    :busy="action.busy.value"
    :error="action.error.value"
    @confirm="unblock"
    @cancel="dialog = ''"
  />
</template>