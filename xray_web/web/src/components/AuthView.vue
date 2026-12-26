<template>
  <div class="auth-wrapper" :class="{ 'has-notice': hasNoticeContent }">
    <!-- 沉浸式登录大容器 (无公告时居中单一卡片；有公告时并排双列) -->
    <div class="auth-unified-card">
      <!-- 左侧：系统公告栏 (当且仅当存在真实内容时才渲染) -->
      <div v-if="hasNoticeContent" class="notice-side-panel">
        <div class="notice-top-tag">
          <span class="pulse-dot"></span>
          <span>SYSTEM BROADCAST</span>
        </div>
        <h3 class="notice-side-title">📢 全局服务运行通告</h3>
        <div class="notice-side-content">{{ cleanSystemNotice }}</div>
        <div class="notice-bottom-hint">
          ⚡ 节点由自动化集群全天候巡检，若遇连接波动请关注此栏。
        </div>
      </div>

      <!-- 右侧：核心认证表单 -->
      <div class="form-side-panel">
        <h2 class="card-title">{{ authCardTitle }}</h2>

        <!-- A. 登录模式 -->
        <template v-if="authMode === 'login'">
          <div class="form-item">
            <label>ACCOUNT / 用户名 或 注册邮箱</label>
            <input v-model="authForm.username" type="text" class="cyber-input modal-input" placeholder="输入用户名或注册邮箱" />
          </div>
          <div class="form-item">
            <label>ACCESS KEY / 登录密码</label>
            <!-- 蜜罐陷阱 (Honeypot Trap) - 爬虫自动填入即刻封锁 -->
            <input type="text" v-model="botHoneyToken" class="honey-trap-input" tabindex="-1" autocomplete="off" />
            <input v-model="authForm.password" type="password" class="cyber-input modal-input" placeholder="请输入密码" />
          </div>
          <div class="form-item">
            <label>SECURITY CAPTCHA / 人机安全验证 (点击图片刷新)</label>
            <div class="captcha-group">
              <input v-model="loginCaptchaAns" type="text" class="cyber-input captcha-input" :placeholder="loginCaptcha.hint || '答案/计算结果'" @keyup.enter="handleAuth" />
              <div class="captcha-svg-box" @click="refreshCaptcha('login')" title="点击刷新验证码">
                <img v-if="loginCaptchaSrc" :src="loginCaptchaSrc" alt="安全验证码" width="149" height="46" class="captcha-svg-img" />
                <span v-else class="captcha-fallback">点击刷新验证码</span>
              </div>
            </div>
          </div>
          <button class="btn-cyber-primary" :disabled="loading" style="width: 100%; margin-top: 6px;" @click="handleAuth">
            {{ loading ? 'AUTHENTICATING...' : '登录系统' }}
          </button>
          <div v-if="!isPureAdmin" class="auth-nav-links">
            <a href="javascript:;" @click="switchAuthMode('register')">没有账号？邮箱注册</a>
            <a href="javascript:;" class="text-warning" @click="switchAuthMode('forgot')">忘记密码？</a>
          </div>
        </template>

        <!-- B. 注册模式 -->
        <template v-else-if="authMode === 'register'">
          <div class="form-item">
            <label>USER IDENTIFIER / 设置用户名</label>
            <input v-model="authForm.username" type="text" class="cyber-input modal-input" placeholder="字母/数字用户名" />
          </div>
          <div class="form-item">
            <label>EMAIL / 接收激活码邮箱</label>
            <input v-model="authForm.email" type="email" class="cyber-input modal-input" placeholder="name@example.com" />
          </div>
          <div class="form-item">
            <label>SECURITY CAPTCHA / 人机安全验证</label>
            <div class="captcha-group">
              <input v-model="registerCaptchaAns" type="text" class="cyber-input captcha-input" :placeholder="registerCaptcha.hint || '答案/计算结果'" />
              <div class="captcha-svg-box" @click="refreshCaptcha('register')" title="点击刷新验证码">
                <img v-if="registerCaptchaSrc" :src="registerCaptchaSrc" alt="安全验证码" width="149" height="46" class="captcha-svg-img" />
                <span v-else class="captcha-fallback">点击刷新验证码</span>
              </div>
            </div>
          </div>
          <div class="form-item">
            <label>VERIFY CODE / 邮箱激活码</label>
            <div class="code-send-group">
              <input v-model="authForm.code" type="text" class="cyber-input" placeholder="6 位验证码" />
              <button class="btn-cyber-code" :disabled="countdown > 0 || sendingCode" @click="sendRegisterCode">
                {{ countdownText }}
              </button>
            </div>
          </div>
          <div class="form-item">
            <label>ACCESS KEY / 设置新登录密码</label>
            <input v-model="authForm.password" type="password" class="cyber-input modal-input" placeholder="至少 6 位密码" />
          </div>
          <div class="form-item">
            <label>🎁 REFERRAL CODE / 推荐邀请码 (选填，双方立赠专属流量与时长)</label>
            <input v-model="authForm.ref_code" type="text" class="cyber-input modal-input font-mono" placeholder="填入好友邀请码，激活双方额外赠送套餐" />
            <span class="input-hint text-cyan">🎁 填写邀请人代码，注册激活立送额外赠送高速流量与套餐有效期！</span>
          </div>
          <button class="btn-cyber-primary" :disabled="loading" style="width: 100%; margin-top: 6px;" @click="handleAuth">
            {{ loading ? 'AUTHENTICATING...' : '验证并激活账号' }}
          </button>
          <div class="auth-nav-links">
            <a href="javascript:;" @click="switchAuthMode('login')">已有账号？返回登录</a>
          </div>
        </template>

        <!-- C. 找回密码模式 -->
        <template v-else-if="authMode === 'forgot'">
          <div class="form-item">
            <label>REGISTERED EMAIL / 绑定的注册邮箱</label>
            <input v-model="forgotForm.email" type="email" class="cyber-input modal-input" placeholder="输入绑定的邮箱" />
          </div>
          <div class="form-item">
            <label>SECURITY CAPTCHA / 人机安全验证</label>
            <div class="captcha-group">
              <input v-model="forgotCaptchaAns" type="text" class="cyber-input captcha-input" :placeholder="forgotCaptcha.hint || '答案/计算结果'" />
              <div class="captcha-svg-box" @click="refreshCaptcha('forgot')" title="点击刷新验证码">
                <img v-if="forgotCaptchaSrc" :src="forgotCaptchaSrc" alt="安全验证码" width="149" height="46" class="captcha-svg-img" />
                <span v-else class="captcha-fallback">点击刷新验证码</span>
              </div>
            </div>
          </div>
          <div class="form-item">
            <label>RESET CODE / 邮箱重置码</label>
            <div class="code-send-group">
              <input v-model="forgotForm.code" type="text" class="cyber-input" placeholder="6 位重置码" />
              <button class="btn-cyber-code" :disabled="countdown > 0 || sendingCode" @click="sendForgotCode">
                {{ countdownText }}
              </button>
            </div>
          </div>
          <div class="form-item">
            <label>NEW PASSWORD / 设置新密码</label>
            <input v-model="forgotForm.new_password" type="password" class="cyber-input modal-input" placeholder="输入新密码 (至少6位)" />
          </div>
          <button class="btn-cyber-primary" :disabled="loading" style="width: 100%; margin-top: 6px;" @click="submitForgotPassword">
            {{ loading ? 'PROCESSING...' : '确认重置密码' }}
          </button>
          <div class="auth-nav-links">
            <a href="javascript:;" @click="switchAuthMode('login')">想起密码？返回登录</a>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import axios from 'axios'
import { ElMessage } from 'element-plus'

const props = defineProps({
  systemNotice: { type: String, default: '' },
  isPureAdmin: { type: Boolean, default: false },
  initialCaptcha: { type: Object, default: null }
})

const emit = defineEmits(['login-success'])

const loading = ref(false)
const authMode = ref('login')
const countdown = ref(0)
const sendingCode = ref(false)
const botHoneyToken = ref('')
let usedInitialCaptcha = false

const loginCaptcha = reactive({ id: '', svg: '', hint: '' })
const loginCaptchaAns = ref('')
const registerCaptcha = reactive({ id: '', svg: '', hint: '' })
const registerCaptchaAns = ref('')
const forgotCaptcha = reactive({ id: '', svg: '', hint: '' })
const forgotCaptchaAns = ref('')

const authForm = reactive({ username: '', email: '', code: '', password: '', ref_code: '' })
const forgotForm = reactive({ email: '', code: '', new_password: '' })

// 安全转换 SVG 字符串为沙箱化的 data:image/svg+xml URI，杜绝 v-html 注入风险
const svgToDataUri = (svg) => {
  if (!svg || typeof svg !== 'string') return ''
  const trimmed = svg.trim()
  if (!trimmed.startsWith('<svg') || !trimmed.endsWith('</svg>')) return ''
  if (/<\s*(script|foreignObject|iframe)\b|\bon[a-z]+\s*=|javascript:/i.test(trimmed)) return ''
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(trimmed)}`
}

const loginCaptchaSrc = computed(() => svgToDataUri(loginCaptcha.svg))
const registerCaptchaSrc = computed(() => svgToDataUri(registerCaptcha.svg))
const forgotCaptchaSrc = computed(() => svgToDataUri(forgotCaptcha.svg))

// 核心判断：只有存在非空白有效字符时，才视作有公告，绝不空置渲染
const cleanSystemNotice = computed(() => (props.systemNotice || '').trim())
const hasNoticeContent = computed(() => Boolean(cleanSystemNotice.value))

const applyCaptchaData = (type, data) => {
  if (!data || !data.captcha_id || !data.svg) return false
  if (type === 'login') {
    loginCaptcha.id = data.captcha_id
    loginCaptcha.svg = data.svg
    loginCaptcha.hint = data.hint || ''
    loginCaptchaAns.value = ''
    return true
  }
  if (type === 'register') {
    registerCaptcha.id = data.captcha_id
    registerCaptcha.svg = data.svg
    registerCaptcha.hint = data.hint || ''
    registerCaptchaAns.value = ''
    return true
  }
  if (type === 'forgot') {
    forgotCaptcha.id = data.captcha_id
    forgotCaptcha.svg = data.svg
    forgotCaptcha.hint = data.hint || ''
    forgotCaptchaAns.value = ''
    return true
  }
  return false
}

onMounted(() => {
  try {
    const urlParams = new URLSearchParams(window.location.search)
    const refParam = urlParams.get('ref') || urlParams.get('r')
    if (refParam) {
      authForm.ref_code = refParam.trim().toUpperCase()
      authMode.value = 'register'
    }
  } catch (_) {}

  if (!usedInitialCaptcha && props.initialCaptcha && applyCaptchaData(authMode.value, props.initialCaptcha)) {
    usedInitialCaptcha = true
    return
  }
  refreshCaptcha(authMode.value)
})

const extractErrMsg = (err, fallback) => err?.response?.data?.msg || fallback

const refreshCaptcha = async (type) => {
  try {
    const res = await axios.get('/api/auth/captcha', { timeout: 15000 })
    if (res.data?.code === 200 && applyCaptchaData(type, res.data?.data)) {
      return
    }
    ElMessage.error(res.data?.msg || '获取验证码失败')
  } catch (err) {
    ElMessage.error(err?.response?.data?.msg || '验证码接口请求失败，请检查服务状态')
  }
}

const switchAuthMode = (mode) => {
  authMode.value = mode
  refreshCaptcha(mode)
}

const authCardTitle = computed(() => {
  if (authMode.value === 'login') return '控制台账号接入'
  if (authMode.value === 'register') return '新用户激活注册'
  return '🔐 找回 / 重置密码'
})

const countdownText = computed(() => {
  if (countdown.value > 0) return countdown.value + 's 后重试'
  if (sendingCode.value) return '发送中...'
  return '获取验证码'
})

const startCountdown = () => {
  countdown.value = 60
  const timer = setInterval(() => {
    countdown.value--
    if (countdown.value <= 0) clearInterval(timer)
  }, 1000)
}

const sendRegisterCode = async () => {
  if (!authForm.email || !authForm.email.includes('@')) return ElMessage.warning('请输入合法电子邮箱')
  if (!registerCaptchaAns.value) return ElMessage.warning('请先输入人机安全验证码')

  sendingCode.value = true
  try {
    const res = await axios.post('/api/auth/send_register_code', {
      email: authForm.email,
      captcha_id: registerCaptcha.id,
      captcha_ans: registerCaptchaAns.value,
      bot_honey_token: botHoneyToken.value
    }, { timeout: 15000 })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      startCountdown()
    } else {
      ElMessage.error(res.data.msg)
      refreshCaptcha('register')
    }
  } catch (err) {
    ElMessage.error(extractErrMsg(err, '验证码发送失败'))
    refreshCaptcha('register')
  } finally {
    sendingCode.value = false
  }
}

const sendForgotCode = async () => {
  if (!forgotForm.email || !forgotForm.email.includes('@')) return ElMessage.warning('请输入绑定的注册邮箱')
  if (!forgotCaptchaAns.value) return ElMessage.warning('请先输入人机安全验证码')

  sendingCode.value = true
  try {
    const res = await axios.post('/api/auth/send_reset_code', {
      email: forgotForm.email,
      captcha_id: forgotCaptcha.id,
      captcha_ans: forgotCaptchaAns.value,
      bot_honey_token: botHoneyToken.value
    }, { timeout: 15000 })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      startCountdown()
    } else {
      ElMessage.error(res.data.msg)
      refreshCaptcha('forgot')
    }
  } catch (err) {
    ElMessage.error(extractErrMsg(err, '验证码发送请求失败'))
    refreshCaptcha('forgot')
  } finally {
    sendingCode.value = false
  }
}

const submitForgotPassword = async () => {
  if (loading.value) return
  if (!forgotForm.email || !forgotForm.code || !forgotForm.new_password) return ElMessage.warning('请填写完整重置信息')
  if (forgotForm.new_password.length < 6) return ElMessage.warning('新密码长度不能少于 6 位')

  loading.value = true
  try {
    const res = await axios.post('/api/auth/reset_password', {
      ...forgotForm,
      bot_honey_token: botHoneyToken.value
    }, { timeout: 15000 })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      switchAuthMode('login')
      authForm.username = forgotForm.email
      authForm.password = ''
    } else {
      ElMessage.error(res.data.msg)
    }
  } catch (err) {
    ElMessage.error(extractErrMsg(err, '密码重置失败'))
  } finally {
    loading.value = false
  }
}

const handleAuth = async () => {
  if (loading.value) return
  if (!authForm.username || !authForm.password) return ElMessage.warning('请填写账号与密码')
  if (authMode.value === 'login' && !loginCaptchaAns.value) return ElMessage.warning('请输入人机安全验证码答案')
  if (authMode.value === 'register' && !registerCaptchaAns.value) return ElMessage.warning('请输入人机安全验证码答案')

  loading.value = true
  const api = authMode.value === 'register' ? '/api/register' : '/api/login'
  const capId = authMode.value === 'register' ? registerCaptcha.id : loginCaptcha.id
  const capAns = authMode.value === 'register' ? registerCaptchaAns.value : loginCaptchaAns.value

  try {
    const res = await axios.post(api, {
      ...authForm,
      captcha_id: capId,
      captcha_ans: capAns,
      bot_honey_token: botHoneyToken.value
    }, { timeout: 15000 })
    if (res.data.code === 200) {
      if (authMode.value === 'register') {
        ElMessage.success(res.data.msg)
        switchAuthMode('login')
      } else {
        ElMessage.success('登录成功')
        emit('login-success', { user: res.data.data, password: authForm.password, userToken: res.data.user_token || '' })
      }
    } else {
      ElMessage.error(res.data.msg)
      if (authMode.value === 'login') refreshCaptcha('login')
      else refreshCaptcha('register')
    }
  } catch (err) {
    ElMessage.error(extractErrMsg(err, '认证请求失败，请稍后重试'))
    if (authMode.value === 'login') refreshCaptcha('login')
    else refreshCaptcha('register')
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
/* 全局居中自适应容器 */
.auth-wrapper {
  min-height: calc(100vh - 120px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 20px;
  box-sizing: border-box;
}

/* 一体化双列 / 居中卡片 */
.auth-unified-card {
  display: flex;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  border-radius: 16px;
  overflow: hidden;
  box-shadow: var(--shadow-card);
  width: 100%;
  max-width: 440px;
  transition: max-width 0.3s ease;
}

.auth-wrapper.has-notice .auth-unified-card {
  max-width: 820px;
}

/* 左侧：通告面板 */
.notice-side-panel {
  flex: 1.1;
  background: var(--bg-subtle);
  border-right: 1px solid var(--border-subtle);
  padding: 36px 32px;
  display: flex;
  flex-direction: column;
  box-sizing: border-box;
}

.notice-top-tag {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 1px;
  color: var(--accent);
  background: var(--accent-soft);
  padding: 4px 10px;
  border-radius: 20px;
  border: 1px solid var(--accent-border);
  align-self: flex-start;
  margin-bottom: 16px;
}

.pulse-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--accent);
}

.notice-side-title {
  margin: 0 0 14px 0;
  font-size: 18px;
  color: var(--text-primary);
  font-weight: 700;
}

.notice-side-content {
  flex: 1;
  font-size: 13px;
  line-height: 1.8;
  color: var(--text-secondary);
  white-space: pre-wrap;
  word-break: break-word;
  overflow-y: auto;
  max-height: 320px;
  padding-right: 8px;
}

.notice-side-content::-webkit-scrollbar {
  width: 4px;
}
.notice-side-content::-webkit-scrollbar-thumb {
  background: var(--border-strong);
  border-radius: 2px;
}

.notice-bottom-hint {
  font-size: 11px;
  color: var(--text-muted);
  margin-top: 20px;
  border-top: 1px dashed var(--border-strong);
  padding-top: 14px;
}

/* 右侧：表单面板 */
.form-side-panel {
  flex: 1;
  padding: 36px 32px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  justify-content: center;
  background: var(--bg-surface);
}

.card-title {
  margin: 0 0 24px 0;
  font-size: 18px;
  font-weight: 700;
  color: var(--text-primary);
  text-align: center;
}

@media (max-width: 768px) {
  .auth-unified-card {
    flex-direction: column;
    max-width: 440px;
  }
  .notice-side-panel {
    border-right: none;
    border-bottom: 1px solid var(--border-subtle);
    padding: 24px;
  }
  .notice-side-content {
    max-height: 140px;
  }
  .form-side-panel {
    padding: 24px;
  }
}

.honey-trap-input {
  display: none !important;
  opacity: 0 !important;
  position: absolute !important;
  left: -9999px !important;
  pointer-events: none !important;
}

.captcha-svg-box {
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  min-width: 149px;
  min-height: 46px;
  background: #09090b;
  border: 1px solid var(--border-strong);
  border-radius: 8px;
  padding: 2px;
  transition: border-color 0.2s, transform 0.2s;
  user-select: none;
  overflow: hidden;
}

.captcha-svg-img {
  display: block;
  width: 149px;
  height: 46px;
  object-fit: contain;
}

.captcha-fallback {
  font-size: 12px;
  color: #38bdf8;
  padding: 0 10px;
}

.captcha-svg-box:hover {
  border-color: var(--accent);
  transform: scale(1.01);
}
</style>