<template>
  <div :class="resolvedTheme === 'light' ? 'light-theme' : 'dark-theme'">
    <!-- 全局顶栏 -->
    <header class="cyber-header">
      <div class="header-content">
        <div class="brand">
          <span class="pulse-icon">⚡</span>
          <span class="brand-title">XRAY <span class="highlight">REALITY</span></span>
        </div>
        <div class="header-right-group">
          <div v-if="currentUser.username" class="user-status">
            <span class="role-badge" :class="currentUser.role">{{ currentUser.role === 'admin' ? 'SYSTEM ADMIN' : 'USER CLIENT' }}</span>
            <span class="user-id">{{ currentUser.username }}</span>
            <button class="btn-logout" @click="logout">退出</button>
          </div>
          <button
            type="button"
            class="theme-toggle-btn"
            :title="themeTitle"
            :aria-label="themeTitle"
            @click="cycleTheme"
          >
            <!-- 跟随系统 -->
            <svg v-if="themeMode === 'system'" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <rect x="2" y="3" width="20" height="14" rx="2" ry="2"></rect>
              <line x1="8" y1="21" x2="16" y2="21"></line>
              <line x1="12" y1="17" x2="12" y2="21"></line>
            </svg>
            <!-- 浅色模式 -->
            <svg v-else-if="themeMode === 'light'" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <circle cx="12" cy="12" r="5"></circle>
              <line x1="12" y1="1" x2="12" y2="3"></line>
              <line x1="12" y1="21" x2="12" y2="23"></line>
              <line x1="4.22" y1="4.22" x2="5.64" y2="5.64"></line>
              <line x1="18.36" y1="18.36" x2="19.78" y2="19.78"></line>
              <line x1="1" y1="12" x2="3" y2="12"></line>
              <line x1="21" y1="12" x2="23" y2="12"></line>
              <line x1="4.22" y1="19.78" x2="5.64" y2="18.36"></line>
              <line x1="18.36" y1="5.64" x2="19.78" y2="4.22"></line>
            </svg>
            <!-- 深色模式 -->
            <svg v-else viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"></path>
            </svg>
          </button>
        </div>
      </div>
    </header>

    <main class="main-body">
      <!-- 加载态 -->
      <div v-if="systemLoading" class="boot-loading-panel">
        ⚡ 正在初始化控制台环境...
      </div>

      <!-- 0. 首次运行安装向导 -->
      <SetupWizard
        v-else-if="setupRequired"
        @completed="onSetupCompleted"
      />

      <!-- 1. 未登录：认证模块 -->
      <AuthView
        v-else-if="!currentUser.username"
        :systemNotice="systemNotice"
        :isPureAdmin="isPureAdmin"
        :initialCaptcha="prefetchedCaptcha"
        @login-success="onLoginSuccess"
      />

      <!-- 2. 普通用户端：用户仪表盘 -->
      <UserDashboard
        v-else-if="currentUser.role === 'user'"
        :currentUser="currentUser"
        :userToken="userToken"
        :userPassword="adminPassword"
        @copy="copyText"
        @open-qr="openQrModalFromChild"
        @refresh-user="refreshUserInfo"
        @logout="logout"
      />

      <!-- 3. 管理员端：多选项卡调度 -->
      <div v-else-if="currentUser.role === 'admin'" class="admin-wrapper">
        <div class="card-tabs-nav">
          <button class="tab-card-btn tab-card-users" :class="{ active: activeTab === 'users' }" @click="activeTab = 'users'">
            <span class="tab-icon">👥</span>
            <div class="tab-text">
              <div class="tab-title">全站用户生命周期管理</div>
              <div class="tab-sub">配额/时效治理、重置UUID与密码、凭证二维码</div>
            </div>
            <span class="count-tag tag-users">{{ !adminDataLoaded && adminDataLoading && adminUsers.length === 0 ? '加载中...' : `${adminUsers.length} 位用户` }}</span>
          </button>

          <button class="tab-card-btn tab-card-nodes" :class="{ active: activeTab === 'nodes' }" @click="openNodesTab">
            <span class="tab-icon">🌐</span>
            <div class="tab-text">
              <div class="tab-title">远程节点 (xray_core) 集群</div>
              <div class="tab-sub">多节点公钥监管、在线状态、配置修改与接入</div>
            </div>
            <span class="count-tag tag-nodes">{{ !adminDataLoaded && adminDataLoading && adminNodes.length === 0 ? '加载中...' : `${adminNodes.length} 个节点` }}</span>
          </button>

          <button class="tab-card-btn tab-card-cards" :class="{ active: activeTab === 'cards' }" @click="activeTab = 'cards'">
            <span class="tab-icon">🎟️</span>
            <div class="tab-text">
              <div class="tab-title">卡密生成与发卡中心</div>
              <div class="tab-sub">批量制卡、库存导出、范围清理、对接 API</div>
            </div>
            <span class="count-tag tag-cards">{{ !adminDataLoaded && adminDataLoading && adminCards.length === 0 ? '加载中...' : `${adminCards.length} 张卡密` }}</span>
          </button>

          <button class="tab-card-btn tab-card-settings" :class="{ active: activeTab === 'settings' }" @click="openSettingsTab">
            <span class="tab-icon">🗄️</span>
            <div class="tab-text">
              <div class="tab-title">数据库自动备份与全局配置</div>
              <div class="tab-sub">定期自动热备份与还原、系统公告、SMTP、HTTPS凭据</div>
            </div>
            <span class="count-tag tag-settings">备份与配置</span>
          </button>
        </div>

        <div v-if="adminDataLoading && !adminDataLoaded && adminUsers.length === 0" class="admin-sync-hint">
          ⏳ 正在同步全站用户、节点与卡密数据...
        </div>

        <keep-alive>
          <component
            :is="currentAdminComponent"
            :adminUsers="adminUsers"
            :adminNodes="adminNodes"
            :adminCards="adminCards"
            :adminDataLoading="adminDataLoading"
            :adminDataLoaded="adminDataLoaded"
            :currentUser="currentUser"
            :adminPassword="adminPassword"
            @copy="copyText"
            @open-qr="openQrModalFromChild"
            @reload-all="reloadAllAdminData"
          />
        </keep-alive>
      </div>
    </main>

    <!-- 全局二维码弹窗 -->
    <QrModal
      v-if="showQrModal"
      :visible="showQrModal"
      :title="targetModalUser"
      :link="targetModalLink"
      @close="showQrModal = false"
      @copy="copyText"
    />
  </div>
</template>

<script setup>
import { ref, reactive, computed, defineAsyncComponent, h, onMounted, onUnmounted } from 'vue'
import axios from 'axios'
import { ElMessage } from 'element-plus'

import AuthView from './components/AuthView.vue'

const AsyncLoadingFallback = {
  render: () => h('div', { class: 'boot-loading-panel' }, '⏳ 正在加载功能模块...')
}

const lazyView = (loader) => defineAsyncComponent({
  loader,
  loadingComponent: AsyncLoadingFallback,
  delay: 120
})

const SetupWizard = lazyView(() => import('./components/SetupWizard.vue'))
const UserDashboard = lazyView(() => import('./components/UserDashboard.vue'))
const QrModal = defineAsyncComponent(() => import('./components/common/QrModal.vue'))
const AdminUsers = lazyView(() => import('./components/admin/AdminUsers.vue'))
const AdminNodes = lazyView(() => import('./components/admin/AdminNodes.vue'))
const AdminCards = lazyView(() => import('./components/admin/AdminCards.vue'))
const AdminSettings = lazyView(() => import('./components/admin/AdminSettings.vue'))

const setupRequired = ref(false)
const systemLoading = ref(true)
const adminDataLoading = ref(false)
const adminDataLoaded = ref(false)
const isPureAdmin = ref(false)
const systemNotice = ref('')
const prefetchedCaptcha = ref(null)
const activeTab = ref('users')
const adminPassword = ref('')
const userToken = ref('')

const showQrModal = ref(false)
const targetModalUser = ref('')
const targetModalLink = ref('')

const currentUser = reactive({
  username: '', email: '', role: '', uuid: '',
  used_mb: 0, limit_mb: 0, expire_date: '',
  is_monthly: 0, reset_day: 1, sub_url: '', nodes: []
})

const adminCards = ref([])
const adminUsers = ref([])
const adminNodes = ref([])

// 主题模式：system（默认跟随系统） / light / dark
const THEME_STORAGE_KEY = 'xray_theme_mode'
const getInitialThemeMode = () => {
  try {
    const saved = localStorage.getItem(THEME_STORAGE_KEY)
    if (saved === 'light' || saved === 'dark' || saved === 'system') return saved
  } catch (_) {}
  return 'system'
}
const themeMode = ref(getInitialThemeMode())
const systemPrefersDark = ref(
  typeof window !== 'undefined' && window.matchMedia
    ? window.matchMedia('(prefers-color-scheme: dark)').matches
    : true
)
const resolvedTheme = computed(() => {
  if (themeMode.value === 'system') return systemPrefersDark.value ? 'dark' : 'light'
  return themeMode.value
})
const themeTitle = computed(() => {
  if (themeMode.value === 'system') return '主题：跟随系统（点击切换为浅色）'
  if (themeMode.value === 'light') return '主题：浅色模式（点击切换为深色）'
  return '主题：深色模式（点击切换为跟随系统）'
})
const applyThemeToDocument = () => {
  if (typeof document === 'undefined') return
  const t = resolvedTheme.value
  document.documentElement.setAttribute('data-theme', t)
  document.documentElement.classList.toggle('dark', t === 'dark')
  document.documentElement.style.colorScheme = t
}
const cycleTheme = () => {
  const order = ['system', 'light', 'dark']
  const next = order[(order.indexOf(themeMode.value) + 1) % order.length]
  themeMode.value = next
  try {
    localStorage.setItem(THEME_STORAGE_KEY, next)
  } catch (_) {}
  applyThemeToDocument()
}
let mediaQueryList = null
const onSystemThemeChange = (e) => {
  systemPrefersDark.value = e.matches
  if (themeMode.value === 'system') applyThemeToDocument()
}

const fetchSystemInfo = async () => {
  try {
    const res = await axios.get('/api/system/info', { timeout: 15000 })
    const d = res.data?.data || {}
    setupRequired.value = Boolean(d.setup_required)
    isPureAdmin.value = d.mode === 'admin'
    systemNotice.value = d.system_notice || ''
  } catch (_) {}
}

const onSetupCompleted = async () => {
  systemLoading.value = true
  prefetchedCaptcha.value = null
  localStorage.removeItem('xray_auth_session')
  Object.assign(currentUser, { username: '', role: '' })
  adminPassword.value = ''
  userToken.value = ''
  try {
    const [, cap] = await Promise.all([
      fetchSystemInfo(),
      axios.get('/api/auth/captcha', { timeout: 15000 })
        .then((res) => (res.data?.code === 200 ? res.data.data : null))
        .catch(() => null)
    ])
    prefetchedCaptcha.value = cap
  } finally {
    setupRequired.value = false
    systemLoading.value = false
  }
}

onMounted(async () => {
  applyThemeToDocument()
  if (typeof window !== 'undefined' && window.matchMedia) {
    mediaQueryList = window.matchMedia('(prefers-color-scheme: dark)')
    systemPrefersDark.value = mediaQueryList.matches
    if (mediaQueryList.addEventListener) {
      mediaQueryList.addEventListener('change', onSystemThemeChange)
    } else if (mediaQueryList.addListener) {
      mediaQueryList.addListener(onSystemThemeChange)
    }
  }
  const savedSession = localStorage.getItem('xray_auth_session')
  const captchaTask = !savedSession
    ? axios.get('/api/auth/captcha', { timeout: 15000 })
        .then((res) => (res.data?.code === 200 ? res.data.data : null))
        .catch(() => null)
    : Promise.resolve(null)

  const [, prefetchedCap] = await Promise.all([fetchSystemInfo(), captchaTask])
  prefetchedCaptcha.value = prefetchedCap

  if (setupRequired.value) {
    prefetchedCaptcha.value = null
    localStorage.removeItem('xray_auth_session')
    Object.assign(currentUser, { username: '', role: '' })
    adminPassword.value = ''
    userToken.value = ''
    systemLoading.value = false
    return
  }

  if (savedSession) {
    try {
      const parsed = JSON.parse(savedSession)
      if (parsed.user && parsed.user.username) {
        Object.assign(currentUser, parsed.user)
        adminPassword.value = parsed.password || ''
        userToken.value = parsed.user_token || ''
        systemLoading.value = false

        // 后台静默同步最新数据库状态，不阻塞首屏渲染（管理员只请求单次 admin/data，避免双并发）
        if (currentUser.role === 'admin') {
          loadAdminData()
        } else {
          refreshUserInfo()
        }
        return
      }
    } catch (_) {
      localStorage.removeItem('xray_auth_session')
    }
  }
  systemLoading.value = false
})

const currentAdminComponent = computed(() => {
  if (activeTab.value === 'users') return AdminUsers
  if (activeTab.value === 'nodes') return AdminNodes
  if (activeTab.value === 'cards') return AdminCards
  return AdminSettings
})

const onLoginSuccess = ({ user, password, userToken: tok }) => {
  Object.assign(currentUser, user)
  userToken.value = tok || ''
  if (user?.role === 'admin') {
    adminPassword.value = password
    localStorage.setItem('xray_auth_session', JSON.stringify({ user, password, user_token: userToken.value }))
  } else {
    // 普通用户改用签名会话令牌，不再明文保存登录密码
    adminPassword.value = userToken.value ? '' : (password || '')
    localStorage.setItem('xray_auth_session', JSON.stringify({
      user,
      user_token: userToken.value,
      ...(userToken.value ? {} : { password })
    }))
  }

  // /api/login 已返回完整最新用户信息与节点列表：
  // 管理员只需单次拉取集群数据，普通用户无需重复请求 refresh_info
  if (currentUser.role === 'admin') {
    loadAdminData()
  }
}

// 核心修复：更新内存同时同步覆写 localStorage，杜绝 F5 还原，并自动升级旧版会话为签名令牌
const refreshUserInfo = async () => {
  if (!currentUser.username) return
  try {
    const payload = { username: currentUser.username }
    const headers = {}
    if (userToken.value) {
      headers['X-User-Token'] = userToken.value
      payload.user_token = userToken.value
    } else if (adminPassword.value) {
      payload.password = adminPassword.value
    }
    const res = await axios.post('/api/user/refresh_info', payload, { headers, timeout: 15000 })
    if (res.data.code === 200) {
      Object.assign(currentUser, res.data.data)
      if (res.data.user_token) {
        userToken.value = res.data.user_token
        if (currentUser.role !== 'admin') {
          adminPassword.value = ''
        }
      }
      const session = JSON.parse(localStorage.getItem('xray_auth_session') || '{}')
      const nextSession = {
        user: { ...(session.user || {}), ...res.data.data },
        user_token: userToken.value
      }
      if (currentUser.role === 'admin' && (adminPassword.value || session.password)) {
        nextSession.password = adminPassword.value || session.password
      }
      localStorage.setItem('xray_auth_session', JSON.stringify(nextSession))
    } else if (res.data.code === 401 || res.data.code === 403) {
      ElMessage.warning(res.data.msg || '登录状态已失效，请重新登录')
      logout()
    }
  } catch (err) {
    const st = err?.response?.status
    if (st === 401 || st === 403) {
      ElMessage.warning(err?.response?.data?.msg || '登录状态已失效，请重新登录')
      logout()
    }
  }
}

const reloadAllAdminData = async () => {
  await loadAdminData()
}

const loadAdminData = async () => {
  adminDataLoading.value = true
  try {
    const res = await axios.post('/api/admin/data', {
      admin_user: currentUser.username,
      admin_pwd: adminPassword.value
    }, { timeout: 20000 })
    if (res.data.code === 200) {
      adminCards.value = res.data.cards || []
      adminUsers.value = res.data.users || []
      adminNodes.value = res.data.nodes || []
    } else if (res.data.code === 403) {
      ElMessage.error(res.data.msg || '管理员凭证已失效，请重新登录')
      logout()
    }
  } catch (err) {
    if (err?.response?.status === 403 || err?.response?.status === 401) {
      ElMessage.error('管理员凭证已失效，请重新登录')
      logout()
    }
  }
  finally {
    adminDataLoading.value = false
    adminDataLoaded.value = true
  }
}

const openNodesTab = () => {
  activeTab.value = 'nodes'
}

const openSettingsTab = () => {
  activeTab.value = 'settings'
}

const openQrModalFromChild = ({ link, name }) => {
  targetModalUser.value = name
  targetModalLink.value = link
  showQrModal.value = true
}

const copyText = async (val) => {
  if (val === undefined || val === null) return
  if (val instanceof Event || (typeof val === 'object' && (val.type || val.target || val.clipboardData || val.srcElement))) {
    return
  }
  let text = typeof val === 'object' && val.value !== undefined ? val.value : val
  if (typeof text !== 'string' && typeof text !== 'number') return
  text = String(text).trim()
  if (!text || text === '[object ClipboardEvent]' || text === '[object Object]') return
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text)
      ElMessage.success('已复制到剪贴板！')
      return
    } catch (_) {}
  }
  const ta = document.createElement('textarea')
  ta.value = text
  ta.style.position = 'fixed'
  ta.style.left = '-9999px'
  ta.style.opacity = '0'
  document.body.appendChild(ta)
  ta.select()
  const stopBubble = (e) => {
    e.stopPropagation()
    if (e.clipboardData) {
      e.clipboardData.setData('text/plain', text)
    }
  }
  document.addEventListener('copy', stopBubble, true)
  try {
    const ok = document.execCommand('copy')
    if (ok) ElMessage.success('已复制到剪贴板！')
  } catch (_) {
    ElMessage.error('复制失败，请手动选择复制')
  }
  document.removeEventListener('copy', stopBubble, true)
  document.body.removeChild(ta)
}

onUnmounted(() => {
  if (mediaQueryList) {
    if (mediaQueryList.removeEventListener) {
      mediaQueryList.removeEventListener('change', onSystemThemeChange)
    } else if (mediaQueryList.removeListener) {
      mediaQueryList.removeListener(onSystemThemeChange)
    }
  }
})

const logout = () => {
  localStorage.removeItem('xray_auth_session')
  location.reload()
}
</script>

<style>
/* ==================== 双主题语义令牌体系（浅色明亮 + 黑色深色调） ==================== */
:root,
html[data-theme="light"] {
  --font-sans: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Helvetica Neue", Arial, sans-serif;
  --font-mono: "Cascadia Mono", "JetBrains Mono", Consolas, "SFMono-Regular", Menlo, Monaco, "Liberation Mono", ui-monospace, monospace;

  --bg-canvas: #f7f8fa;
  --bg-surface: #ffffff;
  --bg-surface-hover: #f4f4f5;
  --bg-subtle: #f4f4f5;
  --bg-input: #ffffff;
  --bg-code: #f4f4f5;
  --bg-header: rgba(255, 255, 255, 0.90);
  --bg-modal-backdrop: rgba(9, 9, 11, 0.45);
  --border-subtle: #e4e4e7;
  --border-strong: #d4d4d8;
  --text-primary: #09090b;
  --text-secondary: #3f3f46;
  --text-muted: #71717a;
  --accent: #0284c7;
  --accent-hover: #0369a1;
  --accent-soft: rgba(2, 132, 199, 0.10);
  --accent-border: rgba(2, 132, 199, 0.35);
  --shadow-card: 0 1px 3px rgba(9, 9, 11, 0.05), 0 4px 16px rgba(9, 9, 11, 0.03);
  --shadow-modal: 0 24px 48px rgba(9, 9, 11, 0.16);
  --track-bg: #e4e4e7;
  --badge-ready-bg: rgba(5, 150, 105, 0.12);
  --badge-ready-fg: #047857;
  --badge-used-bg: rgba(220, 38, 38, 0.12);
  --badge-used-fg: #b91c1c;
  --badge-warn-bg: rgba(217, 119, 6, 0.14);
  --badge-warn-fg: #b45309;
  --badge-expired-bg: rgba(202, 138, 4, 0.15);
  --badge-expired-fg: #a16207;
  --badge-purple-bg: rgba(147, 51, 234, 0.10);
  --badge-purple-fg: #7e22ce;
  --badge-purple-border: rgba(147, 51, 234, 0.28);
  --badge-pink-bg: rgba(219, 39, 119, 0.10);
  --badge-pink-fg: #be185d;
  --badge-pink-border: rgba(219, 39, 119, 0.28);
}

html[data-theme="dark"],
html.dark {
  --bg-canvas: #09090b;
  --bg-surface: #111114;
  --bg-surface-hover: #18181c;
  --bg-subtle: #18181b;
  --bg-input: #141417;
  --bg-code: #050507;
  --bg-header: rgba(9, 9, 11, 0.88);
  --bg-modal-backdrop: rgba(0, 0, 0, 0.78);
  --border-subtle: #232329;
  --border-strong: #32323a;
  --text-primary: #f4f4f5;
  --text-secondary: #d4d4d8;
  --text-muted: #a1a1aa;
  --accent: #38bdf8;
  --accent-hover: #7dd3fc;
  --accent-soft: rgba(56, 189, 248, 0.12);
  --accent-border: rgba(56, 189, 248, 0.35);
  --shadow-card: 0 4px 20px rgba(0, 0, 0, 0.45);
  --shadow-modal: 0 24px 60px rgba(0, 0, 0, 0.72);
  --track-bg: #27272a;
  --badge-ready-bg: rgba(16, 185, 129, 0.16);
  --badge-ready-fg: #34d399;
  --badge-used-bg: rgba(239, 68, 68, 0.16);
  --badge-used-fg: #f87171;
  --badge-warn-bg: rgba(249, 115, 22, 0.16);
  --badge-warn-fg: #fb923c;
  --badge-expired-bg: rgba(234, 179, 8, 0.18);
  --badge-expired-fg: #facc15;
  --badge-purple-bg: rgba(168, 85, 247, 0.16);
  --badge-purple-fg: #d8b4fe;
  --badge-purple-border: rgba(168, 85, 247, 0.35);
  --badge-pink-bg: rgba(236, 72, 153, 0.16);
  --badge-pink-fg: #f472b6;
  --badge-pink-border: rgba(236, 72, 153, 0.35);
}

html,
body {
  margin: 0;
  padding: 0;
  background-color: var(--bg-canvas);
  color: var(--text-primary);
  font-family: var(--font-sans);
  -webkit-font-smoothing: antialiased;
  -moz-osx-font-smoothing: grayscale;
}

.dark-theme,
.light-theme {
  min-height: 100vh;
  background-color: var(--bg-canvas);
  color: var(--text-primary);
  font-family: var(--font-sans);
  transition: background-color 0.2s ease, color 0.2s ease;
}

code, pre, kbd, samp, .font-mono {
  font-family: var(--font-mono);
  font-variant-ligatures: none;
  font-variant-numeric: tabular-nums;
}

button:focus-visible,
input:focus-visible,
select:focus-visible,
textarea:focus-visible,
a:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}

.cyber-header {
  position: sticky;
  top: 0;
  z-index: 40;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-header);
  backdrop-filter: blur(12px);
  padding: 12px 24px;
}
.header-content {
  width: 100%;
  max-width: 98%;
  margin: 0 auto;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
}
.brand { display: flex; align-items: center; gap: 8px; }
.brand-title { font-size: 17px; font-weight: 800; letter-spacing: 1px; color: var(--text-primary); }
.highlight { color: var(--accent); }
.user-status { display: flex; align-items: center; gap: 10px; }
.user-id { color: var(--text-primary); font-size: 13px; font-weight: 600; }

.main-body {
  width: 100%;
  max-width: 98%;
  margin: 20px auto;
  padding: 0 12px 32px;
  box-sizing: border-box;
}
.boot-loading-panel {
  min-height: 50vh;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--accent);
  font-size: 15px;
  font-weight: 700;
  letter-spacing: 0.5px;
}
.dashboard-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 20px; }
.col-span-2 { grid-column: span 2; }

.cyber-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  border-radius: 12px;
  padding: 24px;
  box-shadow: var(--shadow-card);
}
.card-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; gap: 12px; }
.card-header h3 { margin: 0; font-size: 16px; font-weight: 700; color: var(--text-primary); }
.card-desc { font-size: 12px; color: var(--text-muted); margin: 4px 0 14px 0; line-height: 1.5; }

.header-nowrap-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: nowrap;
  gap: 16px;
}
.header-title-text {
  margin: 0;
  font-size: 16px;
  font-weight: 700;
  color: var(--text-primary);
  white-space: nowrap;
}
.btn-header-action {
  width: auto;
  white-space: nowrap;
  flex-shrink: 0;
  padding: 7px 16px;
}

.cyber-input {
  width: 70%;
  min-width: 260px;
  max-width: 500px;
  background: var(--bg-input);
  border: 1px solid var(--border-strong);
  color: var(--text-primary);
  padding: 10px 14px;
  border-radius: 8px;
  outline: none;
  box-sizing: border-box;
  font-size: 13px;
  transition: border-color 0.2s, box-shadow 0.2s, background-color 0.2s;
}
.cyber-input::placeholder { color: var(--text-muted); }
.cyber-input:focus { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }

.cyber-textarea { resize: vertical; min-height: 70px; font-family: inherit; }
.auth-box .cyber-input, .modal-input { width: 100%; min-width: 0; max-width: 100%; }

.gen-form {
  display: grid;
  grid-template-columns: 1fr 1fr 1fr 1.2fr;
  gap: 12px;
  align-items: flex-end;
  margin-bottom: 24px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  padding: 16px 20px;
  border-radius: 10px;
}
.gen-form .cyber-input {
  width: 100%;
  min-width: 0;
  max-width: 100%;
}

.btn-cyber-primary {
  background: linear-gradient(135deg, #0284c7, #2563eb);
  color: #ffffff;
  border: none;
  padding: 10px 20px;
  border-radius: 8px;
  font-weight: 700;
  cursor: pointer;
  transition: opacity 0.2s, transform 0.15s;
}
.btn-cyber-primary:hover:not(:disabled) { opacity: 0.92; }
.btn-cyber-primary:disabled { opacity: 0.5; cursor: not-allowed; }
.btn-cyber-success {
  background: #059669;
  color: #ffffff;
  border: none;
  padding: 10px 18px;
  border-radius: 8px;
  cursor: pointer;
  white-space: nowrap;
  font-weight: 600;
  transition: background-color 0.2s;
}
.btn-cyber-success:hover:not(:disabled) { background: #047857; }
.btn-cyber-action {
  background: var(--bg-subtle);
  color: var(--text-primary);
  border: 1px solid var(--border-strong);
  padding: 8px 16px;
  border-radius: 8px;
  cursor: pointer;
  white-space: nowrap;
  font-weight: 500;
  transition: background-color 0.2s, border-color 0.2s;
}
.btn-cyber-action:hover:not(:disabled) {
  background: var(--bg-surface-hover);
  border-color: var(--accent);
}
.btn-cyber-danger {
  background: #dc2626;
  color: #ffffff;
  border: none;
  border-radius: 6px;
  cursor: pointer;
  font-weight: 600;
  white-space: nowrap;
  padding: 6px 12px;
}
.btn-cyber-danger:hover:not(:disabled) { background: #b91c1c; }
.btn-cyber-refresh {
  background: transparent;
  border: 1px solid var(--accent-border);
  color: var(--accent);
  padding: 5px 12px;
  border-radius: 6px;
  cursor: pointer;
  font-size: 12px;
  font-weight: 600;
}
.btn-cyber-refresh:hover { background: var(--accent-soft); }

.btn-sm { padding: 4px 9px; font-size: 11px; border-radius: 5px; border: none; cursor: pointer; white-space: nowrap; font-weight: 600; }
.btn-action { background: #0284c7; color: #ffffff; }
.btn-reset { background: #d97706; color: #ffffff; }
.btn-edit { background: #4f46e5; color: #ffffff; }
.btn-unban { background: #059669; color: #ffffff; }
.btn-demote { background: #52525b; color: #ffffff; }
.btn-del { background: #b91c1c; color: #ffffff; }
.btn-del:disabled, .btn-demote:disabled { opacity: 0.35; cursor: not-allowed; }

.btn-link-action {
  background: transparent; border: none; color: var(--accent); font-size: 11px;
  cursor: pointer; text-decoration: underline; padding: 0; white-space: nowrap;
}
.btn-link-action:hover { color: var(--accent-hover); }

/* 备份表格操作按钮组 */
.backup-btn-group {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}
.btn-backup-action {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 5px 12px;
  font-size: 12px;
  font-weight: 600;
  border-radius: 6px;
  cursor: pointer;
  white-space: nowrap;
  line-height: 1.2;
  transition: all 0.2s ease;
  outline: none;
  border: 1px solid transparent;
}
.btn-backup-download {
  background: var(--accent-soft);
  border-color: var(--accent-border);
  color: var(--accent);
}
.btn-backup-download:hover {
  background: var(--accent);
  border-color: var(--accent);
  color: #ffffff;
}
.btn-backup-restore {
  background: linear-gradient(135deg, #0284c7 0%, #2563eb 100%);
  border-color: transparent;
  color: #ffffff;
}
.btn-backup-restore:hover { opacity: 0.92; }
.btn-backup-delete {
  background: var(--badge-used-bg);
  border-color: rgba(220, 38, 38, 0.35);
  color: var(--badge-used-fg);
}
.btn-backup-delete:hover {
  background: #dc2626;
  border-color: #dc2626;
  color: #ffffff;
}

/* 交互式心跳徽标 */
.clickable-heartbeat {
  cursor: pointer;
  user-select: none;
  transition: all 0.2s ease;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 11px;
  border-radius: 9999px;
  font-size: 12px;
  font-weight: 600;
  border: 1px solid transparent;
}
.clickable-heartbeat:hover:not(.badge-disabled) {
  border-color: var(--accent);
  transform: translateY(-1px);
}
.clickable-heartbeat.is-pinging { opacity: 0.75; cursor: wait; }

.table-container { overflow-x: auto; margin-top: 10px; }
.cyber-table { width: 100%; border-collapse: collapse; font-size: 13px; text-align: left; }
.cyber-table th, .cyber-table td { padding: 12px 10px; border-bottom: 1px solid var(--border-subtle); color: var(--text-primary); }
.cyber-table th { color: var(--text-muted); background: var(--bg-subtle); font-weight: 600; white-space: nowrap; }

.status-cell-nowrap { white-space: nowrap; }
.time-sub-text { font-size: 11px; color: var(--text-muted); margin-top: 3px; font-family: var(--font-mono); }

.badge { padding: 2px 8px; border-radius: 4px; font-size: 11px; white-space: nowrap; font-weight: 600; }
.badge-ready { background: var(--badge-ready-bg); color: var(--badge-ready-fg); }
.badge-used { background: var(--badge-used-bg); color: var(--badge-used-fg); }
.badge-warn { background: var(--badge-warn-bg); color: var(--badge-warn-fg); }
.badge-expired { background: var(--badge-expired-bg); color: var(--badge-expired-fg); }
.badge-monthly { background: var(--accent-soft); color: var(--accent); border: 1px solid var(--accent-border); }
.role-badge { padding: 3px 8px; border-radius: 5px; font-size: 11px; font-weight: 700; white-space: nowrap; }
.role-badge.admin { background: #dc2626; color: #ffffff; }
.role-badge.user { background: #2563eb; color: #ffffff; }
.btn-logout {
  background: var(--bg-surface);
  border: 1px solid var(--border-strong);
  color: var(--text-secondary);
  padding: 4px 10px;
  border-radius: 6px;
  cursor: pointer;
  font-size: 12px;
  white-space: nowrap;
}
.btn-logout:hover { border-color: var(--accent); color: var(--accent); }

.action-btn-row { display: flex; gap: 6px; align-items: center; white-space: nowrap; }

.form-item { margin-bottom: 16px; }
.form-item label { display: block; font-size: 12px; color: var(--text-secondary); font-weight: 600; margin-bottom: 6px; }
.radio-group { display: flex; flex-direction: column; gap: 10px; margin-top: 6px; }
.radio-label { font-size: 13px; color: var(--text-secondary); cursor: pointer; display: flex; align-items: center; gap: 8px; }
.input-hint { font-size: 11px; color: var(--text-muted); margin-top: 6px; line-height: 1.5; display: block; }

.node-field { margin-bottom: 14px; }
.node-field label { display: block; font-size: 12px; color: var(--text-secondary); font-weight: 600; margin-bottom: 6px; }
.code-display {
  background: var(--bg-code);
  border: 1px dashed var(--border-strong);
  color: var(--text-primary);
  padding: 12px;
  border-radius: 8px;
  font-size: 13px;
  word-break: break-all;
  font-family: var(--font-mono);
}
.text-green { color: var(--badge-ready-fg); font-weight: 700; }
.text-cyan { color: var(--accent); }
.btn-group { display: flex; gap: 12px; margin-top: 16px; flex-wrap: wrap; }

.modal-backdrop {
  position: fixed;
  inset: 0;
  background: var(--bg-modal-backdrop);
  backdrop-filter: blur(4px);
  display: flex;
  justify-content: center;
  align-items: center;
  z-index: 1000;
}
.cyber-modal {
  background: var(--bg-surface);
  border: 1px solid var(--border-strong);
  color: var(--text-primary);
  border-radius: 14px;
  padding: 24px;
  max-width: 480px;
  width: 92%;
  box-shadow: var(--shadow-modal);
}
.qr-box { background: #ffffff; padding: 12px; border-radius: 8px; display: inline-block; margin: 10px 0; text-align: center; }
.modal-tip { font-size: 12px; color: var(--text-muted); margin: 4px 0 10px 0; }

.admin-wrapper { width: 100%; }
.admin-sync-hint {
  margin-bottom: 14px;
  padding: 10px 16px;
  border-radius: 8px;
  background: var(--accent-soft);
  border: 1px solid var(--accent-border);
  color: var(--accent);
  font-size: 13px;
  font-weight: 600;
}
.card-tabs-nav { display: flex; gap: 14px; margin-bottom: 20px; }
.tab-card-btn {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 14px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  border-radius: 12px;
  padding: 16px 20px;
  cursor: pointer;
  text-align: left;
  color: var(--text-secondary);
  position: relative;
  min-width: 0;
  transition: border-color 0.2s, background-color 0.2s, transform 0.15s;
}
.tab-card-btn:hover { background: var(--bg-surface-hover); border-color: var(--accent-border); transform: translateY(-1px); }
.tab-card-btn.active {
  background: var(--bg-surface);
  border-color: var(--accent);
  box-shadow: 0 0 0 1px var(--accent-border), var(--shadow-card);
  color: var(--text-primary);
}
.tab-icon { font-size: 22px; flex-shrink: 0; }
.tab-text { flex: 1; min-width: 0; }
.tab-title { font-size: 14px; font-weight: 700; color: var(--text-primary); margin-bottom: 2px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.tab-sub { font-size: 11px; color: var(--text-muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.count-tag {
  margin-left: auto;
  font-size: 11px;
  font-weight: 600;
  background: var(--accent-soft);
  color: var(--accent);
  padding: 3px 10px;
  border-radius: 9999px;
  border: 1px solid var(--accent-border);
  white-space: nowrap;
  flex-shrink: 0;
}
.count-tag.tag-users { background: var(--badge-purple-bg); color: var(--badge-purple-fg); border-color: var(--badge-purple-border); }
.count-tag.tag-nodes { background: var(--accent-soft); color: var(--accent); border-color: var(--accent-border); }
.count-tag.tag-cards { background: var(--badge-pink-bg); color: var(--badge-pink-fg); border-color: var(--badge-pink-border); }
.count-tag.tag-settings { background: var(--badge-ready-bg); color: var(--badge-ready-fg); border-color: rgba(16, 185, 129, 0.35); }

.sub-tab-nav, .sub-nav-tabs {
  display: flex;
  gap: 8px;
  margin-bottom: 20px;
  padding: 6px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  flex-wrap: wrap;
  align-items: center;
}
.sub-tab-btn,
.filter-tab-btn {
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  color: var(--text-secondary);
  padding: 8px 16px;
  border-radius: 8px;
  cursor: pointer;
  font-size: 13px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  transition: all 0.2s ease;
  line-height: 1.2;
}
.sub-tab-btn:hover,
.filter-tab-btn:hover {
  border-color: var(--accent-border);
  color: var(--accent);
}
.sub-tab-btn.active,
.filter-tab-btn.active {
  background: var(--accent);
  border-color: var(--accent);
  color: #ffffff;
  font-weight: 700;
}
html[data-theme="dark"] .sub-tab-btn.active,
html[data-theme="dark"] .filter-tab-btn.active {
  color: #09090b;
}

.settings-2col-layout { display: grid; grid-template-columns: 1fr 1fr; gap: 20px; align-items: start; }
.column-stack { display: flex; flex-direction: column; gap: 20px; }
.panel-card { background: var(--bg-subtle); border: 1px solid var(--border-subtle); border-radius: 10px; padding: 20px; }
.panel-card-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; border-bottom: 1px solid var(--border-subtle); padding-bottom: 10px; }
.panel-title-wrap { display: flex; align-items: center; gap: 10px; }
.panel-icon { font-size: 20px; flex-shrink: 0; }
.panel-title { font-size: 14px; color: var(--text-primary); font-weight: 700; }
.panel-sub { font-size: 11px; color: var(--text-muted); margin-top: 2px; }

.inner-divider { border-top: 1px dashed var(--border-strong); margin-top: 16px; padding-top: 14px; }
.inner-divider-title { font-size: 13px; font-weight: 700; color: var(--text-primary); margin-bottom: 10px; }
.form-row-2 { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }

.auth-center { max-width: 440px; margin: 30px auto; }
.auth-box { padding: 30px; }
.auth-nav-links { display: flex; justify-content: space-between; margin-top: 16px; font-size: 13px; }
.auth-nav-links a { color: var(--accent); text-decoration: none; }
.auth-nav-links a:hover { text-decoration: underline; }
.auth-nav-links a.text-warning { color: #d97706; }

.code-send-group { display: flex; gap: 8px; }
.code-send-group .cyber-input { flex: 1; }
.btn-cyber-code {
  background: var(--accent-soft);
  border: 1px solid var(--accent-border);
  color: var(--accent);
  border-radius: 8px;
  padding: 0 14px;
  white-space: nowrap;
  cursor: pointer;
  font-size: 12px;
  font-weight: 600;
}
.btn-cyber-code:disabled { opacity: 0.5; cursor: not-allowed; }

.captcha-group { display: flex; align-items: center; gap: 10px; }
.captcha-input { width: 140px; min-width: 120px; font-family: var(--font-mono); font-weight: 700; text-align: center; }
.captcha-svg-box {
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #09090b;
  border: 1px solid var(--border-strong);
  border-radius: 8px;
  padding: 2px;
}

.redeem-box { display: flex; gap: 10px; align-items: stretch; }
.redeem-textarea { flex: 1; height: 68px; min-height: 50px; font-family: var(--font-mono); }

.traffic-meter { margin: 15px 0; }
.meter-info { display: flex; justify-content: space-between; margin-bottom: 8px; }
.data-val { font-size: 22px; font-weight: 700; color: var(--accent); font-variant-numeric: tabular-nums; }
.data-unit { font-size: 12px; color: var(--text-muted); margin-left: 4px; }
.progress-track,
.table-progress { background: var(--track-bg); height: 10px; border-radius: 5px; overflow: hidden; margin: 10px 0; }
.progress-glow { background: linear-gradient(90deg, #0284c7, #38bdf8); height: 100%; }
.expiry-notice { font-size: 13px; color: var(--text-secondary); display: flex; align-items: center; gap: 6px; }
.highlight-date { color: #d97706; font-weight: 600; }
.monthly-tag { background: var(--accent-soft); color: var(--accent); font-size: 11px; padding: 2px 8px; border-radius: 4px; border: 1px solid var(--accent-border); }

.node-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 1fr)); gap: 16px; margin-top: 15px; }
.node-card { background: var(--bg-subtle); border: 1px solid var(--border-subtle); border-radius: 10px; padding: 16px; transition: border-color 0.2s, box-shadow 0.2s; }
.node-card:hover { border-color: var(--accent-border); box-shadow: var(--shadow-card); }
.node-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 8px; }
.node-title { font-weight: 700; font-size: 14px; color: var(--text-primary); }
.node-detail { font-size: 12px; color: var(--text-muted); font-family: var(--font-mono); }
.sni-select-wrap { display: flex; align-items: center; gap: 6px; margin-top: 6px; font-size: 12px; color: var(--text-secondary); }
.cyber-select {
  background: var(--bg-input);
  border: 1px solid var(--border-strong);
  color: var(--text-primary);
  padding: 4px 8px;
  border-radius: 6px;
  font-size: 12px;
  outline: none;
  cursor: pointer;
  max-width: 190px;
}
.cyber-select:focus { border-color: var(--accent); }
.empty-node-tip { grid-column: 1 / -1; text-align: center; padding: 30px; color: var(--text-muted); font-size: 13px; }

.export-toolbar {
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  padding: 12px 16px;
  margin-bottom: 14px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}
.date-filter-group { display: flex; align-items: center; gap: 8px; font-size: 13px; }
.filter-label { color: var(--text-secondary); font-weight: 600; white-space: nowrap; }
.date-input { width: 140px; padding: 6px 10px; font-size: 12px; }
.export-actions-group, .delete-actions-group { display: flex; gap: 8px; align-items: center; }

.header-right-group { display: flex; align-items: center; gap: 10px; }
.theme-toggle-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  padding: 0;
  border-radius: 8px;
  border: 1px solid var(--border-strong);
  background: var(--bg-surface);
  color: var(--text-secondary);
  cursor: pointer;
  transition: all 0.2s ease;
  flex-shrink: 0;
}
.theme-toggle-btn:hover {
  border-color: var(--accent);
  color: var(--accent);
  background: var(--accent-soft);
}

.btn-preset-traffic {
  background: var(--bg-surface);
  border: 1px solid var(--border-strong);
  color: var(--text-secondary);
}
.btn-preset-traffic:hover,
.btn-preset-traffic.active {
  background: var(--badge-ready-bg);
  border-color: var(--badge-ready-fg);
  color: var(--badge-ready-fg);
}

.dashboard-grid > *,
.cyber-card,
.panel-card,
.node-card {
  min-width: 0;
}

@media (max-width: 1024px) {
  .settings-2col-layout { grid-template-columns: 1fr; }
  .dashboard-grid { grid-template-columns: 1fr; }
  .col-span-2 { grid-column: span 1; }
  .gen-form { grid-template-columns: 1fr 1fr; }
}
@media (max-width: 640px) {
  .cyber-header { padding: 10px 12px; }
  .header-content, .main-body { max-width: 100%; }
  .main-body { padding: 0 10px 24px; margin: 14px auto; }
  .cyber-card { padding: 16px; }
  .card-header, .meter-info, .expiry-notice { flex-wrap: wrap; gap: 8px; }
  .data-val { font-size: 18px; }
  .redeem-box { flex-direction: column; }
  .node-grid { grid-template-columns: 1fr; }
  .cyber-input { width: 100%; min-width: 0; max-width: 100%; }
  .header-nowrap-row { flex-wrap: wrap; }
  .form-row-2 { grid-template-columns: 1fr; }
  .card-tabs-nav { flex-direction: column; }
  .gen-form { grid-template-columns: 1fr; }
}
</style>