import { createApp } from 'vue'
import App from './App.vue'
import router from './router'
import './style.css'
import './admin.css'
import './chat.css'
import './notifications.css'
import './complaints.css'

createApp(App).use(router).mount('#app')
