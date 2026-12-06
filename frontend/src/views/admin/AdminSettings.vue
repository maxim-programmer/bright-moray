<script setup>
import { ref, onMounted } from 'vue'
import { adminApi } from '../../api'
import { state, reloadReferences, handleApiError } from '../../store'
import ConfirmDialog from '../../components/admin/ConfirmDialog.vue'
import { useLoader, useAction } from './useAdmin'

/* ---------- модерация новых лотов ----------
   Шаг ставки, длительность и антиснайп здесь не настраиваются: их задаёт автор лота при создании. */

const form = ref(null) // поля формы — строки, как в <input>
const defaults = ref(null)
const saved = ref('')

const FIELDS = [
  {
    key: 'moderationMinAuctions',
    group: 'moderation',
    label: 'Новичок: завершённых аукционов меньше',
    unit: 'шт',
    hint: 'Лоты таких авторов уходят на модерацию. 0 — новичков не проверять'
  },
  {
    key: 'moderationLotsPerHour',
    group: 'moderation',
    label: 'Лотов за час, начиная с',
    unit: 'шт',
    hint: 'Этот и следующие лоты автора за час (считая новый) уходят на модерацию. 0 — без ограничения'
  },
  {
    key: 'ratingStart',
    group: 'rating',
    label: 'Стартовый рейтинг',
    hint: 'Запас, чтобы одна сорванная сделка не замораживала новичка. Действует для новых регистраций'
  },
  {
    key: 'ratingDealReward',
    group: 'rating',
    label: 'За состоявшуюся сделку',
    hint: 'Начисляется обеим сторонам, когда сделку подтвердили или вторая сторона молчала 7 дней'
  },
  {
    key: 'ratingDealPenalty',
    group: 'rating',
    label: 'За сорванную сделку',
    hint: 'Списывается с того, кто сорвал сделку, по жалобе «не вышел на связь»'
  },
  {
    key: 'ratingComplaintPenalty',
    group: 'rating',
    label: 'За подтверждённую жалобу',
    hint: 'Списывается с того, на кого пожаловались, когда администратор принял жалобу'
  },
  {
    key: 'ratingFreezeBelow',
    group: 'rating',
    min: -1000,
    label: 'Автозаморозка, если рейтинг ниже',
    hint: 'Аккаунт замораживается сам, срок назначает администратор. Не выше стартового рейтинга'
  }
]
const GROUPS = [
  { id: 'moderation', title: 'Модерация новых лотов' },
  { id: 'rating', title: 'Рейтинг и автозаморозка' }
]

const loadSettings = useLoader(() => adminApi.settings())
const settingsAction = useAction()

function fill(settings) {
  form.value = Object.fromEntries(FIELDS.map((f) => [f.key, String(settings[f.key])]))
}

async function loadAll() {
  const data = await loadSettings.run()
  if (!data) return
  defaults.value = data.defaults
  fill(data.settings)
}

async function saveSettings() {
  saved.value = ''
  const body = {}
  for (const f of FIELDS) {
    const raw = String(form.value[f.key]).trim()
    if (raw === '' || !Number.isInteger(Number(raw))) {
      settingsAction.error.value = `«${f.label}»: введите целое число`
      return
    }
    body[f.key] = Number(raw)
  }
  const result = await settingsAction.exec(() => adminApi.saveSettings(body))
  if (result && result !== true) {
    fill(result.settings)
    saved.value = 'Настройки сохранены'
  }
}

/* ---------- справочники ---------- */

const refError = ref('')
const refBusy = ref(false)
const newCategory = ref('')
const newDorm = ref('')
const newSub = ref({}) // categoryId → название

// Выполняет изменение справочника и обновляет списки в приложении
async function refAction(fn) {
  if (refBusy.value) return false
  refBusy.value = true
  refError.value = ''
  try {
    await fn()
    await reloadReferences()
    return true
  } catch (e) {
    refError.value = handleApiError(e)
    return false
  } finally {
    refBusy.value = false
  }
}

// Удаление — только после подтверждения
const removal = ref(null) // { title, run }

function askRemove(title, run) {
  refError.value = ''
  removal.value = { title, run }
}

async function confirmRemove() {
  if (await refAction(removal.value.run)) removal.value = null
}

async function addCategory() {
  const name = newCategory.value.trim()
  if (!name) return
  if (await refAction(() => adminApi.createCategory({ name }))) newCategory.value = ''
}

async function renameCategory(c) {
  const name = window.prompt('Новое название категории', c.name)
  if (name === null || !name.trim() || name.trim() === c.name) return
  await refAction(() => adminApi.updateCategory(c.id, { name: name.trim(), description: c.description || '' }))
}

function removeCategory(c) {
  askRemove(`Удалить категорию «${c.name}» вместе с подкатегориями?`, () => adminApi.deleteCategory(c.id))
}

async function addSub(c) {
  const name = (newSub.value[c.id] || '').trim()
  if (!name) return
  if (await refAction(() => adminApi.createSub(c.id, { name }))) newSub.value[c.id] = ''
}

async function renameSub(c, s) {
  const name = window.prompt('Новое название подкатегории', s.name)
  if (name === null || !name.trim() || name.trim() === s.name) return
  await refAction(() => adminApi.updateSub(c.id, s.id, { name: name.trim() }))
}

function removeSub(c, s) {
  askRemove(`Удалить подкатегорию «${s.name}»?`, () => adminApi.deleteSub(c.id, s.id))
}

async function addDorm() {
  const name = newDorm.value.trim()
  if (!name) return
  if (await refAction(() => adminApi.createDorm({ name }))) newDorm.value = ''
}

async function renameDorm(d) {
  const name = window.prompt('Новое название общежития', d.name)
  if (name === null || !name.trim() || name.trim() === d.name) return
  await refAction(() => adminApi.updateDorm(d.id, { name: name.trim() }))
}

function removeDorm(d) {
  askRemove(`Удалить общежитие «${d.name}»?`, () => adminApi.deleteDorm(d.id))
}

onMounted(loadAll)
</script>

<template>
  <section class="admin-section">
    <h2>Системные настройки</h2>
    <div v-if="loadSettings.error.value" class="error">{{ loadSettings.error.value }}</div>
    <form v-if="form" class="admin-card" @submit.prevent="saveSettings">
      <template v-for="g in GROUPS" :key="g.id">
        <h3 class="settings-group-title">{{ g.title }}</h3>
        <div class="setting-list">
          <label v-for="f in FIELDS.filter((x) => x.group === g.id)" :key="f.key" class="setting-row">
            <span class="setting-text">
              <span class="setting-label">{{ f.label }}</span>
              <span class="setting-hint">{{ f.hint }}</span>
            </span>
            <span class="setting-control">
              <span class="setting-input">
                <input v-model="form[f.key]" type="number" :min="f.min ?? 0" step="1" />
                <span v-if="f.unit" class="setting-unit">{{ f.unit }}</span>
              </span>
              <span v-if="defaults" class="setting-default">по умолчанию {{ defaults[f.key] }}</span>
            </span>
          </label>
        </div>
        <p v-if="g.id === 'moderation'" class="muted small">
          Если оба значения 0, лоты не проверяются; чтобы проверять все, поставьте лимит в час 1. Лоты администраторов
          не проверяются. Проведённым считается завершённый аукцион, не снятый с публикации.
        </p>
        <p v-else class="muted small">
          Все изменения рейтинга записываются в историю пользователя и журнал событий. Новые значения действуют
          для следующих изменений; уже начисленное не пересчитывается.
        </p>
      </template>
      <div v-if="settingsAction.error.value" class="error">{{ settingsAction.error.value }}</div>
      <div v-if="saved" class="success">{{ saved }}</div>
      <div class="admin-actions">
        <button class="button" type="submit" :disabled="settingsAction.busy.value">Сохранить</button>
      </div>
    </form>
  </section>

  <div v-if="refError && !removal" class="error">{{ refError }}</div>

  <section class="admin-section">
    <h2>Категории и подкатегории</h2>
    <div class="admin-card">
      <p v-if="!state.categories.length" class="muted">Категорий пока нет. Пока их нет, создать лот нельзя.</p>
      <ul class="ref-list">
        <li v-for="c in state.categories" :key="c.id" class="ref-group">
          <div class="ref-row">
            <span class="ref-name">{{ c.name }} <span class="ref-id">{{ c.id }}</span></span>
            <span class="ref-actions">
              <button class="link" type="button" :disabled="refBusy" @click="renameCategory(c)">Переименовать</button>
              <button class="link danger-link" type="button" :disabled="refBusy" @click="removeCategory(c)">Удалить</button>
            </span>
          </div>
          <ul class="ref-subs">
            <li v-for="s in c.subs" :key="s.id" class="ref-row">
              <span class="ref-name">{{ s.name }} <span class="ref-id">{{ s.id }}</span></span>
              <span class="ref-actions">
                <button class="link" type="button" :disabled="refBusy" @click="renameSub(c, s)">Переименовать</button>
                <button class="link danger-link" type="button" :disabled="refBusy" @click="removeSub(c, s)">Удалить</button>
              </span>
            </li>
            <li>
              <form class="ref-add" @submit.prevent="addSub(c)">
                <input v-model="newSub[c.id]" type="text" maxlength="200" :placeholder="'Подкатегория в «' + c.name + '»'" />
                <button class="button small light" type="submit" :disabled="refBusy">Добавить</button>
              </form>
            </li>
          </ul>
        </li>
      </ul>
      <form class="ref-add" @submit.prevent="addCategory">
        <input v-model="newCategory" type="text" maxlength="200" placeholder="Новая категория" />
        <button class="button" type="submit" :disabled="refBusy">Добавить категорию</button>
      </form>
      <p class="muted small">Категорию или подкатегорию, в которой есть лоты, удалить нельзя.</p>
    </div>
  </section>

  <section class="admin-section">
    <h2>Общежития</h2>
    <div class="admin-card">
      <p v-if="!state.dorms.length" class="muted">Общежитий пока нет. Без них никто не сможет зарегистрироваться.</p>
      <ul class="ref-list">
        <li v-for="d in state.dorms" :key="d.id" class="ref-row">
          <span class="ref-name">{{ d.name }} <span class="ref-id">№{{ d.id }}</span></span>
          <span class="ref-actions">
            <button class="link" type="button" :disabled="refBusy" @click="renameDorm(d)">Переименовать</button>
            <button class="link danger-link" type="button" :disabled="refBusy" @click="removeDorm(d)">Удалить</button>
          </span>
        </li>
      </ul>
      <form class="ref-add" @submit.prevent="addDorm">
        <input v-model="newDorm" type="text" maxlength="100" placeholder="Название общежития" />
        <button class="button" type="submit" :disabled="refBusy">Добавить общежитие</button>
      </form>
      <p class="muted small">Общежитие, в котором есть пользователи, удалить нельзя.</p>
    </div>
  </section>
  <ConfirmDialog
    v-if="removal"
    :title="removal.title"
    hint="Отменить удаление нельзя."
    confirm-text="Удалить"
    danger
    :busy="refBusy"
    :error="refError"
    @confirm="confirmRemove"
    @cancel="removal = null"
  />
</template>
