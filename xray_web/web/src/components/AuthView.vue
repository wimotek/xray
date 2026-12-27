<template>
  <div class="auth-split-shell">
    <!-- 左侧：现代暗色视觉展示面板（桌面端显示） -->
    <div class="auth-showcase-panel">
      <img
        v-if="!bgImgError"
        :src="authNetworkBg"
        alt=""
        class="auth-showcase-bg"
        referrerpolicy="no-referrer"
        @error="bgImgError = true"
      />
      <div class="auth-showcase-scrim"></div>

      <div class="auth-showcase-content">
        <div class="auth-showcase-brand">
          <div class="brand-logo-box">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>
          </div>
          <span class="auth-showcase-brand-name">XrayPulse</span>
        </div>

        <div class="auth-showcase-center">
          <h1 class="auth-showcase-heading">分布式边缘节点<br />与安全接入控制平面</h1>
          <p class="auth-showcase-lead">
            统一编排 Xray-Core 与 Sing-box 双协议节点集群，内置 Ed25519 公私钥锁定、自动化心跳巡检与全链路订阅分发。
          </p>

          <!-- 当且仅当后端存在真实公告时渲染 -->
          <div v-if="hasNoticeContent" class="auth-notice-card">
            <div class="auth-notice-header">
              <span class="auth-notice-badge">系统通告</span>
              <span class="auth-notice-title">全局服务运行说明</span>
            </div>
            <div class="auth-notice-body">{{ cleanSystemNotice }}</div>
          </div>

          <div v-else class="auth-features-list">
            <div class="auth-feature-row">
              <span class="auth-feature-icon">
                <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/></svg>
              </span>
              <span>零信任 TOFU 首次接入与待审批隔离区</span>
            </div>
            <div class="auth-feature-row">
              <span class="auth-feature-icon">
                <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="22 12 18 12 15 21 9 3 6 12 2 12"/></svg>
              </span>
              <span>VLESS-REALITY 与 Hysteria2 双协议自动聚合下发</span>
            </div>
            <div class="auth-feature-row">
              <span class="auth-feature-icon">
                <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/></svg>
              </span>
              <span>实时配额治理、热备份灾难恢复与多端订阅</span>
            </div>
          </div>
        </div>

        <div class="auth-showcase-footer">
          <span>XrayPulse Control Plane</span>
          <span>TLS 1.3 · Ed25519</span>
        </div>
      </div>
    </div>

    <!-- 右侧：居中认证表单区 -->
    <div class="auth-form-column">
      <div class="auth-form-container">
        <!-- 移动端品牌标识 -->
        <div class="auth-mobile-brand">
          <div class="brand-logo-box">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>
          </div>
          <span class="brand-title" style="font-size: 16px;">XrayPulse</span>
        </div>

        <!-- 移动端公告提示（当后端存在公告时） -->
        <div v-if="hasNoticeContent" class="auth-mobile-notice">
          <div style="font-size: 11px; font-weight: 600; color: var(--accent); margin-bottom: 4px;">系统通告</div>
          <div style="font-size: 12px; color: var(--text-secondary); white-space: pre-wrap; line-height: 1.6;">{{ cleanSystemNotice }}</div>
        </div>

        <div class="auth-card-head">
          <h2 class="auth-card-title">{{ authCardTitle }}</h2>
          <p class="auth-card-subtitle">{{ authCardSubtitle }}</p>
        </div>

        <!-- 模式切换（非纯管理模式） -->
        <div v-if="!isPureAdmin && authMode !== 'forgot'" class="auth-mode-tabs">
          <button
            type="button"
            class="auth-mode-tab"
            :class="{ active: authMode === 'login' }"
            @click="switchAuthMode('login')"
          >
            账号登录
          </button>
          <button
            type="button"
            class="auth-mode-tab"
            :class="{ active: authMode === 'register' }"
            @click="switchAuthMode('register')"
          >
            邮箱注册
          </button>
        </div>

        <!-- A. 登录模式 -->
        <template v-if="authMode === 'login'">
          <div class="form-item">
            <label>用户名或注册邮箱</label>
            <input
              v-model="authForm.username"
              type="text"
              class="cyber-input"
              placeholder="输入用户名或注册邮箱"
              autocomplete="username"
            />
          </div>
          <div class="form-item">
            <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 6px;">
              <label style="margin: 0;">登录密码</label>
              <a v-if="!isPureAdmin" href="javascript:;" class="auth-inline-link" @click="switchAuthMode('forgot')">忘记密码？</a>
            </div>
            <!-- 蜜罐陷阱 (Honeypot Trap) - 爬虫自动填入即刻封锁 -->
            <input type="text" v-model="botHoneyToken" class="honey-trap-input" tabindex="-1" autocomplete="off" />
            <input
              v-model="authForm.password"
              type="password"
              class="cyber-input"
              placeholder="请输入密码"
              autocomplete="current-password"
              @keyup.enter="handleAuth"
            />
          </div>
          <div class="form-item">
            <label>安全验证码（点击图片刷新）</label>
            <div class="captcha-group">
              <input
                v-model="loginCaptchaAns"
                type="text"
                class="cyber-input captcha-input"
                :placeholder="loginCaptcha.hint || '输入计算结果'"
                @keyup.enter="handleAuth"
              />
              <div class="captcha-svg-box" @click="refreshCaptcha('login')" title="点击刷新验证码">
                <img v-if="loginCaptchaSrc" :src="loginCaptchaSrc" alt="安全验证码" width="149" height="46" class="captcha-svg-img" />
                <span v-else class="captcha-fallback">点击刷新</span>
              </div>
            </div>
          </div>
          <button type="button" class="btn-cyber-primary auth-submit-btn" :disabled="loading" @click="handleAuth">
            {{ loading ? '正在验证身份...' : '登录控制台' }}
          </button>
        </template>

        <!-- B. 注册模式 -->
        <template v-else-if="authMode === 'register'">
          <div class="form-item">
            <label>用户名</label>
            <input v-model="authForm.username" type="text" class="cyber-input" placeholder="字母或数字用户名" />
          </div>
          <div class="form-item">
            <label>接收激活码邮箱</label>
            <input v-model="authForm.email" type="email" class="cyber-input" placeholder="name@example.com" />
          </div>
          <div class="form-item">
            <label>安全验证码</label>
            <div class="captcha-group">
              <input v-model="registerCaptchaAns" type="text" class="cyber-input captcha-input" :placeholder="registerCaptcha.hint || '输入计算结果'" />
              <div class="captcha-svg-box" @click="refreshCaptcha('register')" title="点击刷新验证码">
                <img v-if="registerCaptchaSrc" :src="registerCaptchaSrc" alt="安全验证码" width="149" height="46" class="captcha-svg-img" />
                <span v-else class="captcha-fallback">点击刷新</span>
              </div>
            </div>
          </div>
          <div class="form-item">
            <label>邮箱激活码</label>
            <div class="code-send-group">
              <input v-model="authForm.code" type="text" class="cyber-input" placeholder="6 位验证码" />
              <button type="button" class="btn-cyber-code" :disabled="countdown > 0 || sendingCode" @click="sendRegisterCode">
                {{ countdownText }}
              </button>
            </div>
          </div>
          <div class="form-item">
            <label>设置登录密码</label>
            <input v-model="authForm.password" type="password" class="cyber-input" placeholder="至少 6 位密码" />
          </div>
          <div class="form-item">
            <label>推荐邀请码（选填，双方获赠额外流量与时长）</label>
            <input v-model="authForm.ref_code" type="text" class="cyber-input font-mono" placeholder="填入好友邀请码（可选）" />
          </div>
          <button type="button" class="btn-cyber-primary auth-submit-btn" :disabled="loading" @click="handleAuth">
            {{ loading ? '正在激活账号...' : '验证并激活账号' }}
          </button>
        </template>

        <!-- C. 找回密码模式 -->
        <template v-else-if="authMode === 'forgot'">
          <div class="form-item">
            <label>绑定的注册邮箱</label>
            <input v-model="forgotForm.email" type="email" class="cyber-input" placeholder="输入绑定的邮箱" />
          </div>
          <div class="form-item">
            <label>安全验证码</label>
            <div class="captcha-group">
              <input v-model="forgotCaptchaAns" type="text" class="cyber-input captcha-input" :placeholder="forgotCaptcha.hint || '输入计算结果'" />
              <div class="captcha-svg-box" @click="refreshCaptcha('forgot')" title="点击刷新验证码">
                <img v-if="forgotCaptchaSrc" :src="forgotCaptchaSrc" alt="安全验证码" width="149" height="46" class="captcha-svg-img" />
                <span v-else class="captcha-fallback">点击刷新</span>
              </div>
            </div>
          </div>
          <div class="form-item">
            <label>邮箱重置码</label>
            <div class="code-send-group">
              <input v-model="forgotForm.code" type="text" class="cyber-input" placeholder="6 位重置码" />
              <button type="button" class="btn-cyber-code" :disabled="countdown > 0 || sendingCode" @click="sendForgotCode">
                {{ countdownText }}
              </button>
            </div>
          </div>
          <div class="form-item">
            <label>设置新密码</label>
            <input v-model="forgotForm.new_password" type="password" class="cyber-input" placeholder="输入新密码（至少 6 位）" />
          </div>
          <button type="button" class="btn-cyber-primary auth-submit-btn" :disabled="loading" @click="submitForgotPassword">
            {{ loading ? '正在重置...' : '确认重置密码' }}
          </button>
          <div style="text-align: center; margin-top: 14px;">
            <a href="javascript:;" class="auth-inline-link" @click="switchAuthMode('login')">想起密码？返回登录</a>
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
import authNetworkBg from '../assets/auth_network_bg.jpg'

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
const bgImgError = ref(false)
let usedInitialCaptcha = false

const loginCaptcha = reactive({ id: '', svg: '', hint: '' })
const loginCaptchaAns = ref('')
const registerCaptcha = reactive({ id: '', svg: '', hint: '' })
const registerCaptchaAns = ref('')
const forgotCaptcha = reactive({ id: '', svg: '', hint: '' })
const forgotCaptchaAns = ref('')

const authForm = reactive({ username: '', email: '', code: '', password: '', ref_code: '' })
const forgotForm = reactive({ email: '', code: '', new_password: '' })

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
  if (authMode.value === 'login') return '欢迎回到控制台'
  if (authMode.value === 'register') return '创建并激活账号'
  return '找回 / 重置密码'
})

const authCardSubtitle = computed(() => {
  if (authMode.value === 'login') return '请输入您的账户凭据以访问节点网络管理端'
  if (authMode.value === 'register') return '通过邮箱验证即可激活专属订阅与节点接入权限'
  return '输入绑定邮箱并完成验证以重置登录密码'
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
.auth-split-shell {
  min-height: 100vh;
  width: 100%;
  display: grid;
  grid-template-columns: minmax(0, 1.05fr) minmax(0, 1fr);
  background: var(--bg-canvas);
}

.auth-showcase-panel {
  position: relative;
  overflow: hidden;
  background: #07090e;
  color: #f8fafc;
  display: flex;
  flex-direction: column;
}
.auth-showcase-bg {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  opacity: 0.78;
}
.auth-showcase-scrim {
  position: absolute;
  inset: 0;
  background: linear-gradient(180deg, rgba(7, 9, 14, 0.72) 0%, rgba(7, 9, 14, 0.56) 50%, rgba(7, 9, 14, 0.90) 100%);
}
.auth-showcase-content {
  position: relative;
  z-index: 2;
  flex: 1;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  padding: 40px 44px;
}
.auth-showcase-brand {
  display: flex;
  align-items: center;
  gap: 10px;
}
.auth-showcase-brand-name {
  font-size: 16px;
  font-weight: 700;
  letter-spacing: -0.02em;
  color: #ffffff;
}
.auth-showcase-center {
  max-width: 460px;
}
.auth-showcase-heading {
  margin: 0 0 14px;
  font-size: 32px;
  font-weight: 700;
  line-height: 1.24;
  letter-spacing: -0.03em;
  color: #ffffff;
}
.auth-showcase-lead {
  margin: 0 0 28px;
  font-size: 14px;
  line-height: 1.7;
  color: rgba(226, 232, 240, 0.8);
}

.auth-features-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.auth-feature-row {
  display: flex;
  align-items: center;
  gap: 12px;
  font-size: 13px;
  color: rgba(241, 245, 249, 0.9);
}
.auth-feature-icon {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  background: rgba(59, 130, 246, 0.18);
  border: 1px solid rgba(96, 165, 250, 0.28);
  color: #93c5fd;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.auth-notice-card {
  background: rgba(15, 23, 42, 0.65);
  border: 1px solid rgba(148, 163, 184, 0.22);
  border-radius: 12px;
  padding: 16px 18px;
  backdrop-filter: blur(10px);
}
.auth-notice-header {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 10px;
}
.auth-notice-badge {
  font-size: 10px;
  font-weight: 600;
  padding: 2px 7px;
  border-radius: 5px;
  background: rgba(59, 130, 246, 0.22);
  color: #93c5fd;
}
.auth-notice-title {
  font-size: 13px;
  font-weight: 600;
  color: #ffffff;
}
.auth-notice-body {
  font-size: 13px;
  line-height: 1.7;
  color: rgba(226, 232, 240, 0.88);
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 220px;
  overflow-y: auto;
}

.auth-showcase-footer {
  display: flex;
  justify-content: space-between;
  font-size: 11px;
  font-family: var(--font-mono);
  color: rgba(148, 163, 184, 0.72);
}

.auth-form-column {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 40px 28px;
  background: var(--bg-canvas);
}
.auth-form-container {
  width: 100%;
  max-width: 400px;
}

.auth-mobile-brand {
  display: none;
  align-items: center;
  gap: 10px;
  margin-bottom: 24px;
}
.auth-mobile-notice {
  display: none;
  margin-bottom: 18px;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
}

.auth-card-head {
  margin-bottom: 22px;
}
.auth-card-title {
  margin: 0;
  font-size: 24px;
  font-weight: 700;
  letter-spacing: -0.02em;
  color: var(--text-primary);
}
.auth-card-subtitle {
  margin: 6px 0 0;
  font-size: 13px;
  color: var(--text-muted);
  line-height: 1.5;
}

.auth-mode-tabs {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 4px;
  padding: 4px;
  border-radius: 10px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  margin-bottom: 20px;
}
.auth-mode-tab {
  border: none;
  background: transparent;
  color: var(--text-muted);
  padding: 8px 12px;
  border-radius: 7px;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.15s ease;
}
.auth-mode-tab.active {
  background: var(--bg-surface);
  color: var(--text-primary);
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.08);
}

.auth-inline-link {
  font-size: 12px;
  color: var(--accent);
  text-decoration: none;
  font-weight: 500;
}
.auth-inline-link:hover {
  text-decoration: underline;
}

.auth-submit-btn {
  width: 100%;
  padding: 11px 16px;
  margin-top: 8px;
  font-size: 14px;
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
  height: 44px;
  background: #0b0d13;
  border: 1px solid var(--border-strong);
  border-radius: 8px;
  padding: 2px;
  transition: border-color 0.15s ease;
  user-select: none;
  overflow: hidden;
  flex-shrink: 0;
}
.captcha-svg-box:hover {
  border-color: var(--accent);
}
.captcha-svg-img {
  display: block;
  width: 145px;
  height: 40px;
  object-fit: contain;
}
.captcha-fallback {
  font-size: 12px;
  color: #60a5fa;
  padding: 0 10px;
}

@media (max-width: 960px) {
  .auth-split-shell {
    grid-template-columns: 1fr;
  }
  .auth-showcase-panel {
    display: none;
  }
  .auth-mobile-brand {
    display: flex;
  }
  .auth-mobile-notice {
    display: block;
  }
  .auth-form-column {
    padding: 32px 20px;
    align-items: flex-start;
    padding-top: 64px;
  }
}
</style>