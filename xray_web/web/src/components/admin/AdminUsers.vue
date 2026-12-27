<template>
  <div class="cyber-card tab-content-card">
    <div class="kpi-strip">
      <div class="kpi-card">
        <div class="kpi-label">用户总数</div>
        <div class="kpi-value">{{ adminUsers.length }}</div>
        <div class="kpi-sub">已注册接入控制中心账号</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">正常活跃</div>
        <div class="kpi-value is-ok">{{ activeUserCount }}</div>
        <div class="kpi-sub">配额与有效期均正常</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">流量超额</div>
        <div class="kpi-value" :class="overQuotaCount > 0 ? 'is-warn' : ''">{{ overQuotaCount }}</div>
        <div class="kpi-sub">已暂停节点订阅待增配</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">到期 / 封禁</div>
        <div class="kpi-value" :class="expiredCount + bannedCount > 0 ? 'is-danger' : ''">{{ expiredCount + bannedCount }}</div>
        <div class="kpi-sub">到期 {{ expiredCount }} · 封禁 {{ bannedCount }}</div>
      </div>
    </div>

    <div class="card-header">
      <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap;">
        <h3>接入用户治理列表</h3>
        <span class="badge badge-ready">{{ adminDataLoading && !adminDataLoaded && adminUsers.length === 0 ? '加载中...' : `${filteredUsers.length} / ${adminUsers.length} 位用户` }}</span>
        <span v-if="overQuotaCount > 0" class="badge badge-warn">超额 {{ overQuotaCount }}</span>
        <span v-if="expiredCount > 0" class="badge badge-expired">到期 {{ expiredCount }}</span>
      </div>
      <button class="btn-cyber-refresh" @click="$emit('reload-all')">刷新数据</button>
    </div>

    <!-- 搜索与状态筛选栏 -->
    <div class="users-filter-bar">
      <input
        v-model="searchQuery"
        type="text"
        class="cyber-input filter-search-input"
        placeholder="搜索用户名、邮箱或用户组..."
      />
      <div class="filter-tabs">
        <button
          v-for="opt in statusFilterOptions"
          :key="opt.value"
          type="button"
          class="filter-tab-btn"
          :class="{ active: statusFilter === opt.value }"
          @click="statusFilter = opt.value"
        >
          {{ opt.label }}
        </button>
      </div>
    </div>

    <div class="table-container">
      <table class="cyber-table">
        <thead>
          <tr>
            <th>用户 / 绑定邮箱</th>
            <th>状态</th>
            <th>所属用户组</th>
            <th>流量使用 / 总配额</th>
            <th>到期时间</th>
            <th>套餐特性</th>
            <th>专属凭证</th>
            <th style="width: 340px;">治理操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="adminDataLoading && !adminDataLoaded && adminUsers.length === 0">
            <td colspan="8" style="text-align: center; color: var(--accent); padding: 28px;">
              正在加载用户列表，请稍候...
            </td>
          </tr>
          <tr v-else-if="adminDataLoaded && filteredUsers.length === 0">
            <td colspan="8" style="text-align: center; color: var(--text-muted); padding: 28px;">
              {{ adminUsers.length === 0 ? '暂无接入用户记录。' : '没有符合当前筛选条件的用户。' }}
            </td>
          </tr>
          <tr v-for="u in filteredUsers" :key="u.username">
            <td>
              <b>{{ u.username }}</b>
              <div style="font-size: 11px; color: var(--text-muted);">{{ u.email }}</div>
            </td>
            <td>
              <span class="badge" :class="statusMeta(u).cls">
                {{ statusMeta(u).text }}
              </span>
            </td>

            <!-- 所属用户组徽章显示 -->
            <td>
              <span class="badge" :class="u.user_group === 'vip' ? 'badge-vip' : 'badge-group'">
                {{ u.user_group || 'default' }}
              </span>
            </td>

            <td>
              <div style="white-space: nowrap;">
                <span :class="{ 'text-danger-bold': isUserOverQuota(u) }">{{ u.used_mb }}</span>
                / {{ u.traffic_limit_mb === 0 ? '不限' : u.traffic_limit_mb + ' MB' }}
              </div>
              <div class="table-progress">
                <div
                  class="table-glow"
                  :class="progressLevelClass(u)"
                  :style="{ width: calcProgress(u.used_mb, u.traffic_limit_mb) + '%' }"
                ></div>
              </div>
            </td>
            <td style="white-space: nowrap;" :class="{ 'text-expired-bold': isUserExpired(u) }">
              {{ (u.expire_date && u.expire_date.startsWith('2099')) ? '永久有效' : u.expire_date }}
            </td>

            <td>
              <span v-if="u.is_monthly === 1" class="badge badge-monthly">
                每月{{ u.reset_day }}号重置
              </span>
              <span v-else-if="u.traffic_limit_mb === 0 && u.expire_date && u.expire_date.startsWith('2099')" class="badge badge-ready" style="font-weight: 700;">
                永久无限
              </span>
              <span v-else-if="u.traffic_limit_mb === 0" class="badge badge-ready">
                不限流量
              </span>
              <span v-else class="text-muted" style="font-size: 11px;">
                普通固定
              </span>
            </td>

            <td style="white-space: nowrap;">
              <button class="btn-sm btn-action" @click="openUserCredModal(u)">凭证/二维码</button>
            </td>
            <td>
              <div class="action-btn-row">
                <button class="btn-sm btn-unban" @click="openAddTrafficModal(u)">加流量</button>
                <button class="btn-sm btn-reset" @click="openResetPwdModal(u.username)">密码</button>
                <button class="btn-sm btn-cyber-danger" @click="handleAdminResetUserUuid(u.username)">UUID</button>
                <button class="btn-sm btn-edit" @click="openEditModal(u)">配额/组</button>
                <button v-if="u.status === 1" class="btn-sm btn-demote" :disabled="u.username === currentUser.username" @click="handleStatusToggle(u.username, 0)">封禁</button>
                <button v-else class="btn-sm btn-unban" @click="handleStatusToggle(u.username, 1)">解封</button>
                <button class="btn-sm btn-del" :disabled="u.username === currentUser.username" @click="handleDeleteUser(u.username)">删除</button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- 弹窗 1：查看指定用户的专属订阅与单节点直连链接 -->
    <div v-if="showUserCredModal" class="modal-backdrop" @click="showUserCredModal = false">
      <div class="cyber-modal" style="max-width: 600px; text-align: left;" @click.stop>
        <h3>📱 用户 [{{ targetCredUser.username }}] 的节点凭据与订阅</h3>

        <div class="node-field" style="margin-top: 15px;">
          <label>通用多节点聚合订阅地址：</label>
          <div class="code-display text-cyan" style="word-break: break-all;">{{ targetCredUser.sub_url }}</div>
          <div class="btn-group" style="margin-top: 8px;">
            <button class="btn-sm btn-action" @click="$emit('copy', targetCredUser.sub_url)">📋 复制订阅地址</button>
            <button class="btn-sm btn-edit" @click="$emit('open-qr', { link: targetCredUser.sub_url, name: targetCredUser.username + ' 订阅' })">📱 订阅二维码</button>
          </div>
        </div>

        <div class="inner-divider">
          <div class="inner-divider-title">🌐 直连线路列表</div>
          <div style="max-height: 280px; overflow-y: auto;">
            <div v-for="nl in targetCredUser.node_links" :key="nl.node_id" class="cred-node-item">
              <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 6px; gap: 8px; flex-wrap: wrap;">
                <div style="display: flex; align-items: center; gap: 6px;">
                  <b class="cred-node-name">{{ nl.name }}</b>
                  <span v-if="nl.hy2_link" class="badge badge-monthly" style="font-size: 10px;">⚡ 双协议 · Hy2</span>
                </div>
                <div style="display: flex; gap: 6px; flex-wrap: wrap;">
                  <button class="btn-sm btn-action" @click="$emit('copy', nl.link)">复制 VLESS</button>
                  <button class="btn-sm btn-edit" @click="$emit('open-qr', { link: nl.link, name: nl.name })">VLESS码</button>
                  <button v-if="nl.hy2_link" class="btn-sm btn-hy2-copy" @click="$emit('copy', nl.hy2_link)">复制 Hy2</button>
                  <button v-if="nl.hy2_link" class="btn-sm btn-hy2-qr" @click="$emit('open-qr', { link: nl.hy2_link, name: nl.name + ' [Hy2-UDP]' })">Hy2码</button>
                </div>
              </div>
              <div class="font-mono" style="font-size: 12px; color: var(--text-muted); word-break: break-all;">{{ nl.link }}</div>
              <div v-if="nl.hy2_link" class="font-mono" style="font-size: 11px; color: var(--accent); word-break: break-all; margin-top: 6px; padding-top: 6px; border-top: 1px dashed var(--border-subtle);">
                {{ nl.hy2_link }}
              </div>
            </div>
          </div>
        </div>

        <div class="btn-group" style="justify-content: flex-end; margin-top: 15px;">
          <button class="btn-cyber-action" @click="showUserCredModal = false">关闭</button>
        </div>
      </div>
    </div>

    <!-- 弹窗 2：管理员修改用户配额与所属用户组 -->
    <div v-if="showEditModal" class="modal-backdrop" @click="showEditModal = false">
      <div class="cyber-modal" style="max-width: 480px; text-align: left;" @click.stop>
        <h3>✏️ 调整用户 [{{ editForm.username }}] 属性</h3>

        <!-- 指派所属用户组 -->
        <div class="form-item" style="margin-top: 15px;">
          <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 4px;">
            <label style="margin: 0;">所属用户组 (User Group)</label>
            <div style="display: flex; gap: 6px;">
              <button class="btn-link-action" @click="editForm.user_group = 'default'">设为 default</button>
              <button class="btn-link-action" @click="editForm.user_group = 'vip'">设为 VIP</button>
              <button class="btn-link-action" @click="editForm.user_group = 'pro'">设为 Pro</button>
            </div>
          </div>
          <input
            v-model="editForm.user_group"
            type="text"
            class="cyber-input modal-input"
            placeholder="如: default, vip, pro, internal"
          />
          <span class="input-hint">节点若设置了“按用户组开放”，该组用户将自动获得对相应节点的访问权限</span>
        </div>

        <div class="form-item">
          <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 4px;">
            <label style="margin: 0;">总流量限制配额 (MB)</label>
            <button class="btn-link-action" @click="editForm.limit_mb = 0">♾️ 设为不限流量</button>
          </div>
          <input v-model.number="editForm.limit_mb" type="number" min="0" class="cyber-input modal-input" />
        </div>

        <div class="form-item">
          <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 4px;">
            <label style="margin: 0;">套餐到期时限</label>
            <div style="display: flex; gap: 8px;">
              <button class="btn-link-action" @click="addDaysToExpire(30)">+30天</button>
              <button class="btn-link-action" @click="addDaysToExpire(365)">+1年</button>
              <button class="btn-link-action" @click="editForm.expire_date = '2099-12-31 23:59:59'">♾️ 永久</button>
            </div>
          </div>
          <input
            v-model="editForm.expire_date"
            type="text"
            class="cyber-input modal-input"
            placeholder="支持输入 2026.11.30、2026-11-30 等"
            @blur="autoFormatExpireInput"
          />
          <span class="input-hint">离开焦点时将自动补全对齐为 23:59:59</span>
        </div>

        <div class="form-item">
          <div class="toggle-inline-wrap">
            <ToggleSwitch v-model="editForm.is_monthly" label="开启每月固定重置流量套餐" />
            <span style="font-size: 13px; color: var(--text-primary);">开启每月固定重置流量套餐</span>
          </div>
        </div>
        <div class="form-item" v-if="editForm.is_monthly">
          <label>每月重置日期 (1~28 号)</label>
          <input v-model.number="editForm.reset_day" type="number" min="1" max="28" class="cyber-input modal-input" />
        </div>

        <div class="btn-group" style="justify-content: flex-end; margin-top: 20px;">
          <button class="btn-cyber-action" @click="showEditModal = false">取消</button>
          <button class="btn-cyber-success" @click="submitUserEdit">保存修改</button>
        </div>
      </div>
    </div>

    <!-- 弹窗 3：管理员重置用户密码 -->
    <div v-if="showResetPwdModal" class="modal-backdrop" @click="showResetPwdModal = false">
      <div class="cyber-modal" style="max-width: 380px; text-align: left;" @click.stop>
        <h3>🔑 重置用户 [{{ resetTargetUser }}] 密码</h3>
        <div class="form-item" style="margin-top: 15px;">
          <label>新密码（至少 6 位）</label>
          <input v-model="resetNewPassword" type="password" class="cyber-input modal-input" placeholder="输入新密码（至少 6 位）" />
        </div>
        <div class="btn-group" style="justify-content: flex-end; margin-top: 20px;">
          <button class="btn-cyber-action" @click="showResetPwdModal = false">取消</button>
          <button class="btn-cyber-primary" @click="submitResetPassword">确认重置</button>
        </div>
      </div>
    </div>

    <!-- 弹窗 4：管理员为用户增加流量 / 清零已用 -->
    <div v-if="showAddTrafficModal" class="modal-backdrop" @click="showAddTrafficModal = false">
      <div class="cyber-modal" style="max-width: 460px; text-align: left;" @click.stop>
        <h3>➕ 为用户 [{{ trafficForm.username }}] 增加流量</h3>
        <div class="traffic-summary-box">
          <div>当前已用：<b>{{ trafficForm.used_mb }} MB</b></div>
          <div>当前总配额：<b>{{ trafficForm.limit_mb === 0 ? '♾️ 不限流量' : trafficForm.limit_mb + ' MB' }}</b></div>
        </div>

        <div v-if="trafficForm.limit_mb === 0" class="unlimited-tip">
          ℹ️ 该用户当前已是无限流量套餐，仅可勾选下方“清零已用流量”进行统计归零。
        </div>

        <div v-else class="form-item" style="margin-top: 14px;">
          <label>快捷增加预设</label>
          <div class="preset-btn-row">
            <button
              v-for="gb in [10, 50, 100, 500]"
              :key="gb"
              type="button"
              class="btn-preset-traffic"
              :class="{ active: trafficForm.unit === 'GB' && Number(trafficForm.amount) === gb }"
              @click="selectTrafficPreset(gb)"
            >
              +{{ gb }} GB
            </button>
          </div>
          <label style="margin-top: 12px;">自定义增加数量</label>
          <div style="display: flex; gap: 8px; align-items: center;">
            <input
              v-model.number="trafficForm.amount"
              type="number"
              min="0"
              step="1"
              class="cyber-input modal-input"
              placeholder="输入增加的流量数值"
            />
            <select v-model="trafficForm.unit" class="cyber-select" style="height: 40px; min-width: 78px;">
              <option value="GB">GB</option>
              <option value="MB">MB</option>
            </select>
          </div>
          <span class="input-hint">
            本次预计新增：<b>{{ computedAddMB }} MB</b>（操作后新总配额：<b>{{ trafficForm.limit_mb + computedAddMB }} MB</b>）
          </span>
        </div>

        <div class="form-item" style="margin-top: 10px;">
          <div class="toggle-inline-wrap">
            <ToggleSwitch v-model="trafficForm.reset_used" label="同时清零已用流量" />
            <span style="font-size: 12px; color: var(--text-secondary);">同时清零已用流量（归零后若未到期将立即恢复节点接入）</span>
          </div>
        </div>

        <div class="btn-group" style="justify-content: flex-end; margin-top: 20px;">
          <button class="btn-cyber-action" @click="showAddTrafficModal = false">取消</button>
          <button class="btn-cyber-success" :disabled="trafficSubmitting" @click="submitAddTraffic">
            {{ trafficSubmitting ? '提交中...' : '确认增加流量' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, reactive, computed } from 'vue'
import axios from 'axios'
import { ElMessage } from 'element-plus'
import ToggleSwitch from '../common/ToggleSwitch.vue'

const props = defineProps({
  adminUsers: { type: Array, default: () => [] },
  adminDataLoading: { type: Boolean, default: false },
  adminDataLoaded: { type: Boolean, default: false },
  currentUser: { type: Object, required: true },
  adminPassword: { type: String, required: true }
})

const emit = defineEmits(['open-qr', 'copy', 'reload-all'])

const searchQuery = ref('')
const statusFilter = ref('all')
const statusFilterOptions = [
  { value: 'all', label: '全部' },
  { value: 'active', label: '活跃' },
  { value: 'over_quota', label: '流量超额' },
  { value: 'expired', label: '已到期' },
  { value: 'banned', label: '已封禁' }
]

const showUserCredModal = ref(false)
const targetCredUser = ref({})

const showEditModal = ref(false)
const editForm = reactive({
  username: '',
  limit_mb: 1024,
  expire_date: '',
  is_monthly: false,
  reset_day: 1,
  user_group: 'default'
})

const showResetPwdModal = ref(false)
const resetTargetUser = ref('')
const resetNewPassword = ref('')

const showAddTrafficModal = ref(false)
const trafficSubmitting = ref(false)
const trafficForm = reactive({
  username: '',
  used_mb: 0,
  limit_mb: 0,
  amount: 50,
  unit: 'GB',
  reset_used: false
})

const nowString = () => {
  const d = new Date()
  const p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

const isUserOverQuota = (u) => {
  if (typeof u.is_over_quota === 'boolean') return u.is_over_quota
  return u.traffic_limit_mb > 0 && Number(u.used_mb || 0) >= Number(u.traffic_limit_mb)
}

const isUserExpired = (u) => {
  if (typeof u.is_expired === 'boolean') return u.is_expired
  const exp = (u.expire_date || '').trim()
  if (!exp || exp.startsWith('2099')) return false
  return exp < nowString()
}

const getEffectiveStatus = (u) => {
  if (u.effective_status) return u.effective_status
  if (u.status !== 1) return 'banned'
  if (isUserOverQuota(u)) return 'over_quota'
  if (isUserExpired(u)) return 'expired'
  return 'active'
}

const statusMeta = (u) => {
  const st = getEffectiveStatus(u)
  if (st === 'banned') return { text: '已封禁', cls: 'badge-used' }
  if (st === 'unverified') return { text: '待激活', cls: 'badge-muted' }
  if (st === 'over_quota') return { text: '流量超额', cls: 'badge-warn' }
  if (st === 'expired') return { text: '已到期', cls: 'badge-expired' }
  return { text: '正常活跃', cls: 'badge-ready' }
}

const activeUserCount = computed(() => props.adminUsers.filter((u) => getEffectiveStatus(u) === 'active').length)
const bannedCount = computed(() => props.adminUsers.filter((u) => getEffectiveStatus(u) === 'banned').length)
const overQuotaCount = computed(() => props.adminUsers.filter((u) => getEffectiveStatus(u) === 'over_quota').length)
const expiredCount = computed(() => props.adminUsers.filter((u) => getEffectiveStatus(u) === 'expired').length)

const filteredUsers = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return props.adminUsers.filter((u) => {
    if (statusFilter.value !== 'all' && getEffectiveStatus(u) !== statusFilter.value) {
      return false
    }
    if (!q) return true
    return (
      String(u.username || '').toLowerCase().includes(q) ||
      String(u.email || '').toLowerCase().includes(q) ||
      String(u.user_group || '').toLowerCase().includes(q)
    )
  })
})

const calcProgress = (used, total) => {
  if (!total) return 15
  return Math.min(100, Math.round((Number(used || 0) / Number(total)) * 100))
}

const progressLevelClass = (u) => {
  if (!u.traffic_limit_mb) return ''
  const pct = (Number(u.used_mb || 0) / Number(u.traffic_limit_mb)) * 100
  if (pct >= 100) return 'bar-danger'
  if (pct >= 80) return 'bar-warn'
  return ''
}

const computedAddMB = computed(() => {
  const val = Number(trafficForm.amount) || 0
  if (val <= 0) return 0
  return Math.round(trafficForm.unit === 'GB' ? val * 1024 : val)
})

const openUserCredModal = (u) => {
  targetCredUser.value = u
  showUserCredModal.value = true
}

const openAddTrafficModal = (u) => {
  trafficForm.username = u.username
  trafficForm.used_mb = Number(u.used_mb || 0)
  trafficForm.limit_mb = Number(u.traffic_limit_mb || 0)
  trafficForm.amount = u.traffic_limit_mb === 0 ? 0 : 50
  trafficForm.unit = 'GB'
  trafficForm.reset_used = false
  showAddTrafficModal.value = true
}

const selectTrafficPreset = (gb) => {
  trafficForm.unit = 'GB'
  trafficForm.amount = gb
}

const submitAddTraffic = async () => {
  const addMB = trafficForm.limit_mb === 0 ? 0 : computedAddMB.value
  if (addMB <= 0 && !trafficForm.reset_used) {
    return ElMessage.warning('请输入大于 0 的流量数值，或勾选清零已用流量')
  }
  trafficSubmitting.value = true
  try {
    const res = await axios.post('/api/admin/users/add_traffic', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      target_user: trafficForm.username,
      add_mb: addMB,
      reset_used: trafficForm.reset_used
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      showAddTrafficModal.value = false
      emit('reload-all')
    } else {
      ElMessage.error(res.data.msg || '增加流量失败')
    }
  } catch (_) {
    ElMessage.error('增加流量请求失败')
  } finally {
    trafficSubmitting.value = false
  }
}

const autoFormatExpireInput = () => {
  let s = (editForm.expire_date || '').trim()
  if (!s || s.startsWith('2099')) {
    editForm.expire_date = '2099-12-31 23:59:59'
    return
  }

  s = s.replace(/[./_年月份]/g, '-').replace(/日/g, '').replace(/\s+/g, ' ').trim()
  const m = s.match(/^(\d{4})-(\d{1,2})-(\d{1,2})(?:\s+(\d{1,2}):(\d{1,2})(?::(\d{1,2}))?)?$/)
  if (!m) return

  const year = parseInt(m[1], 10)
  const month = Math.max(1, Math.min(12, parseInt(m[2], 10)))
  const maxDay = new Date(year, month, 0).getDate()
  const day = Math.max(1, Math.min(maxDay, parseInt(m[3], 10)))

  let hh = 23, mm = 59, ss = 59
  if (m[4] !== undefined) {
    hh = Math.max(0, Math.min(23, parseInt(m[4], 10)))
    mm = Math.max(0, Math.min(59, parseInt(m[5] || '0', 10)))
    ss = Math.max(0, Math.min(59, parseInt(m[6] || '0', 10)))
  }

  const pad = (n) => String(n).padStart(2, '0')
  editForm.expire_date = `${year}-${pad(month)}-${pad(day)} ${pad(hh)}:${pad(mm)}:${pad(ss)}`
}

const addDaysToExpire = (days) => {
  let base = new Date()
  if (editForm.expire_date && !editForm.expire_date.startsWith('2099')) {
    const parsed = new Date(editForm.expire_date.replace(/-/g, '/'))
    if (!isNaN(parsed.getTime()) && parsed > base) {
      base = parsed
    }
  }
  base.setDate(base.getDate() + days)
  const pad = (n) => String(n).padStart(2, '0')
  editForm.expire_date = `${base.getFullYear()}-${pad(base.getMonth() + 1)}-${pad(base.getDate())} 23:59:59`
}

const handleAdminResetUserUuid = async (targetUser) => {
  if (!confirm(`⚠️ 确定要为用户 [${targetUser}] 重置节点凭证 (UUID) 吗？旧凭证将立刻失效断网！`)) return
  try {
    const res = await axios.post('/api/admin/users/reset_uuid', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      target_user: targetUser
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      emit('reload-all')
    } else {
      ElMessage.error(res.data.msg || '重置用户凭证失败')
    }
  } catch (_) {
    ElMessage.error('重置用户凭证失败')
  }
}

const openEditModal = (u) => {
  editForm.username = u.username
  editForm.limit_mb = u.traffic_limit_mb
  editForm.expire_date = u.expire_date
  editForm.is_monthly = u.is_monthly === 1
  editForm.reset_day = u.reset_day || 1
  editForm.user_group = u.user_group || 'default'
  showEditModal.value = true
}

const submitUserEdit = async () => {
  if (Number(editForm.limit_mb) < 0) {
    return ElMessage.warning('流量配额不能为负数（0 表示不限流量）')
  }
  autoFormatExpireInput()
  try {
    const res = await axios.post('/api/admin/users/edit', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      target_user: editForm.username,
      limit_mb: Number(editForm.limit_mb) || 0,
      expire_date: editForm.expire_date,
      is_monthly: editForm.is_monthly,
      reset_day: Math.max(1, Math.min(28, Number(editForm.reset_day) || 1)),
      user_group: editForm.user_group
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      showEditModal.value = false
      emit('reload-all')
    } else {
      ElMessage.error(res.data.msg || '修改失败')
    }
  } catch (_) {
    ElMessage.error('修改失败')
  }
}

const openResetPwdModal = (uname) => {
  resetTargetUser.value = uname
  resetNewPassword.value = ''
  showResetPwdModal.value = true
}

const submitResetPassword = async () => {
  if (!resetNewPassword.value || resetNewPassword.value.length < 6) {
    return ElMessage.warning('新密码长度至少需要 6 位')
  }
  try {
    const res = await axios.post('/api/admin/users/reset_password', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      target_user: resetTargetUser.value,
      new_password: resetNewPassword.value
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      showResetPwdModal.value = false
    } else {
      ElMessage.error(res.data.msg || '重置失败')
    }
  } catch (_) {
    ElMessage.error('重置失败')
  }
}

const handleStatusToggle = async (targetUser, newStatus) => {
  const tip = newStatus === 0 ? '封禁' : '解封'
  if (!confirm(`确定要${tip}用户 [${targetUser}] 吗？`)) return
  try {
    const res = await axios.post('/api/admin/users/status', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      target_user: targetUser,
      status: newStatus
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      emit('reload-all')
    } else {
      ElMessage.error(res.data.msg || '操作失败')
    }
  } catch (_) {
    ElMessage.error('操作异常')
  }
}

const handleDeleteUser = async (targetUser) => {
  if (!confirm(`⚠️ 警告：确定要彻底删除用户 [${targetUser}] 吗？数据无法恢复！`)) return
  try {
    const res = await axios.post('/api/admin/users/delete', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      target_user: targetUser
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      emit('reload-all')
    } else {
      ElMessage.error(res.data.msg || '删除失败')
    }
  } catch (_) {
    ElMessage.error('删除失败')
  }
}
</script>

<style scoped>
.users-filter-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 14px;
}

.filter-search-input {
  width: 70%;
  min-width: 220px;
  max-width: 360px;
  padding: 7px 12px;
  font-size: 12px;
}

.filter-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.filter-tab-btn {
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  color: var(--text-secondary);
  padding: 5px 12px;
  border-radius: 7px;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.15s ease;
}

.filter-tab-btn:hover {
  border-color: var(--border-strong);
  color: var(--text-primary);
}

.filter-tab-btn.active {
  background: var(--accent);
  border-color: var(--accent);
  color: #ffffff;
  font-weight: 600;
}

.table-progress {
  height: 6px;
  background: var(--track-bg);
  border-radius: 3px;
  width: 100px;
  overflow: hidden;
  margin-top: 4px;
}

.table-glow {
  height: 100%;
  background: var(--accent);
  border-radius: 3px;
  transition: width 0.3s;
}

.table-glow.bar-warn {
  background: #f59e0b;
}

.table-glow.bar-danger {
  background: #ef4444;
}

.badge-group {
  background: var(--accent-soft);
  color: var(--accent);
  border: 1px solid var(--accent-border);
}

.badge-vip {
  background: var(--badge-warn-bg);
  color: var(--badge-warn-fg);
  border: 1px solid rgba(245, 158, 11, 0.45);
  font-weight: 700;
}

.badge-warn {
  background: var(--badge-warn-bg);
  color: var(--badge-warn-fg);
  border: 1px solid rgba(249, 115, 22, 0.35);
}

.badge-expired {
  background: var(--badge-expired-bg);
  color: var(--badge-expired-fg);
  border: 1px solid rgba(234, 179, 8, 0.35);
}

.badge-muted {
  background: var(--bg-subtle);
  color: var(--text-secondary);
}

.text-danger-bold {
  color: var(--badge-used-fg);
  font-weight: 700;
}

.text-expired-bold {
  color: var(--badge-expired-fg);
  font-weight: 600;
}

.cred-node-item {
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: 6px;
  padding: 10px;
  margin-bottom: 8px;
}

.cred-node-name {
  font-size: 13px;
  color: var(--text-primary);
}

.btn-hy2-copy {
  background: var(--badge-purple-bg);
  color: var(--badge-purple-fg);
  border: 1px solid var(--badge-purple-border);
}

.btn-hy2-qr {
  background: var(--accent-soft);
  color: var(--accent);
  border: 1px solid var(--accent-border);
}

.kpi-value.is-ok {
  color: var(--badge-ready-fg);
}
.kpi-value.is-warn {
  color: var(--badge-warn-fg);
}
.kpi-value.is-danger {
  color: var(--badge-used-fg);
}

.traffic-summary-box {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  margin-top: 12px;
  padding: 10px 14px;
  border-radius: 8px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  font-size: 12px;
  color: var(--text-secondary);
}

.unlimited-tip {
  margin-top: 12px;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--accent-soft);
  border: 1px solid var(--accent-border);
  color: var(--accent);
  font-size: 12px;
  line-height: 1.5;
}

.preset-btn-row {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 8px;
  margin-top: 6px;
}

.btn-preset-traffic {
  background: var(--bg-surface);
  border: 1px solid var(--border-strong);
  color: var(--text-secondary);
  border-radius: 6px;
  padding: 7px 6px;
  font-size: 12px;
  font-weight: 700;
  cursor: pointer;
  transition: all 0.2s;
}

.btn-preset-traffic:hover,
.btn-preset-traffic.active {
  background: var(--badge-ready-bg);
  border-color: var(--badge-ready-fg);
  color: var(--badge-ready-fg);
}

@media (max-width: 640px) {
  .filter-search-input {
    width: 100%;
    min-width: 0;
    max-width: 100%;
  }
  .preset-btn-row {
    grid-template-columns: repeat(2, 1fr);
  }
}
</style>