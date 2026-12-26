import { createApp } from 'vue'
import App from './App.vue'
import router from './router'
import Icon from './components/Icon.vue'
import './styles/main.css'

createApp(App).component('Icon', Icon).use(router).mount('#app')
