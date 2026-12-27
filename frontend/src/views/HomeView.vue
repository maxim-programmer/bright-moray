<script setup>
import { ref, computed, onMounted } from 'vue'
import LotCard from '../components/LotCard.vue'
import { api } from '../api'
import {
  state,
  handleApiError,
  formatMoney,
  formatTimeLeft,
  getStatus,
  getCategory,
  bidsText,
  plural
} from '../store'

const activeTotal = ref(0)
const endingSoon = ref([])
const randomLot = ref(null)
const newest = ref([])
const loading = ref(true)
const error = ref('')

// Случайный активный лот для первого экрана; без него страница всё равно полезна, поэтому ошибку не показываем
async function loadRandom() {
  try {
    const { id } = await api.randomLot()
    return id ? await api.lot(id) : null
  } catch {
    return null
  }
}

onMounted(async () => {
  try {
    // по умолчанию сервер отдаёт активные лоты, отсортированные по близости окончания
    const [ending, fresh, random] = await Promise.all([api.lots(), api.lots({ sort: 'new' }), loadRandom()])
    activeTotal.value = ending.total
    endingSoon.value = ending.lots.slice(0, 5)
    randomLot.value = random
    newest.value = fresh.lots.slice(0, 4)
  } catch (e) {
    error.value = handleApiError(e)
  } finally {
    loading.value = false
  }
})

// В первом экране — случайный лот, пока идут торги; в ряду ниже он не повторяется
const spotlight = computed(() => (randomLot.value && getStatus(randomLot.value) === 'active' ? randomLot.value : null))
const endingRest = computed(() => endingSoon.value.filter((l) => l.id !== spotlight.value?.id).slice(0, 4))

const activeText = computed(() =>
  activeTotal.value
    ? `Сейчас ${plural(activeTotal.value, 'идёт', 'идут', 'идут')} ${activeTotal.value} ${plural(activeTotal.value, 'аукцион', 'аукциона', 'аукционов')}`
    : 'Сейчас аукционов нет — выставьте первую вещь'
)
</script>

<template>
  <section class="hero" :class="{ 'hero-single': !spotlight }">
    <div class="hero-text">
      <h1>Торги между соседями по общежитию</h1>
      <p>
        Выставляете вещь, соседи поднимают ставку, победитель забирает её у вас на этаже. Договориться о встрече
        можно в чате на сайте.
      </p>
      <div class="hero-actions">
        <router-link to="/lots" class="button">Смотреть лоты</router-link>
        <router-link to="/create" class="button light">Выставить вещь</router-link>
      </div>
      <p v-if="!loading && !error" class="hero-note">{{ activeText }}</p>
    </div>

    <!-- Живой лот: случайный, при каждом открытии страницы новый -->
    <router-link v-if="spotlight" :to="'/lots/' + spotlight.id" class="spotlight">
      <div class="spotlight-image">
        <img :src="spotlight.image || spotlight.thumb" :alt="spotlight.title" />
      </div>
      <div class="spotlight-body">
        <div class="spotlight-kicker">Случайный лот</div>
        <div class="spotlight-title">{{ spotlight.title }}</div>
        <div class="spotlight-row">
          <div>
            <div class="spotlight-label">Ставка сейчас</div>
            <div class="spotlight-price">{{ formatMoney(spotlight.currentPrice) }}</div>
          </div>
          <div class="spotlight-timer">
            <div class="spotlight-label">До конца</div>
            <div class="timer-value">{{ formatTimeLeft(spotlight.endsAt) }}</div>
          </div>
        </div>
        <div class="spotlight-meta">
          {{ getCategory(spotlight.category)?.name }} · {{ spotlight.bidsCount ? bidsText(spotlight.bidsCount) : 'ставок пока нет' }}
        </div>
      </div>
    </router-link>
  </section>

  <div v-if="error" class="error">{{ error }}</div>

  <section class="home-block">
    <div class="home-block-head">
      <h2>Категории</h2>
      <router-link to="/lots" class="link">Весь каталог</router-link>
    </div>
    <div class="cat-tiles">
      <div v-for="cat in state.categories" :key="cat.id" class="cat-tile">
        <router-link :to="{ path: '/lots', query: { cat: cat.id } }" class="cat-tile-head">
          <span class="cat-tile-name">{{ cat.name }}</span>
        </router-link>
        <ul class="cat-tile-subs">
          <li v-for="sub in cat.subs.slice(0, 4)" :key="sub.id">
            <router-link :to="{ path: '/lots', query: { cat: cat.id, sub: sub.id } }">
              {{ sub.name }}
            </router-link>
          </li>
        </ul>
        <router-link
          v-if="cat.subs.length > 4"
          :to="{ path: '/lots', query: { cat: cat.id } }"
          class="cat-tile-more"
        >
          Ещё {{ cat.subs.length - 4 }}
        </router-link>
      </div>
    </div>
  </section>

  <section v-if="loading || endingRest.length" class="home-block">
    <div class="home-block-head">
      <h2>Скоро завершатся</h2>
      <router-link to="/lots" class="link">Все</router-link>
    </div>
    <div v-if="loading" class="muted">Загрузка…</div>
    <div class="grid grid-4">
      <LotCard v-for="lot in endingRest" :key="lot.id" :lot="lot" />
    </div>
  </section>

  <section v-if="newest.length" class="home-block">
    <div class="home-block-head">
      <h2>Новые лоты</h2>
      <router-link :to="{ path: '/lots', query: { sort: 'new' } }" class="link">Все</router-link>
    </div>
    <div class="grid grid-4">
      <LotCard v-for="lot in newest" :key="lot.id" :lot="lot" />
    </div>
  </section>
</template>
