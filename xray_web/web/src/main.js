import { createApp } from 'vue'
import 'element-plus/es/components/message/style/css'
import 'element-plus/es/components/message-box/style/css'
import './styles/theme.css'
import App from './App.vue'

const app = createApp(App)
app.mount('#app')
window.__xrayAppMounted = true