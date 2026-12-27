<template>
  <div class="audit-center-wrap">
    <!-- 顶部指标概览条 -->
    <div class="audit-kpi-grid">
      <div class="audit-kpi-card">
        <div class="audit-kpi-label">全站审计记录</div>
        <div class="audit-kpi-val">{{ summary.total || 0 }}</div>
        <div class="audit-kpi-sub">跨用户与集群统一视图</div>
      </div>
      <div class="audit-kpi-card">
        <div class="audit-kpi-label">登录认证事件</div>
        <div class="audit-kpi-val">{{ summary.login_count || 0 }}</div>
        <div class="audit-kpi-sub" :class="{ 'text-warn': (summary.failed_login || 0) > 0 }">
          {{ (summary.failed_login || 0) > 0 ? `含 ${summary.failed_login} 次异常/拦截` : '暂无异常登录拦截' }}
        </div>
      </div>
      <div class="audit-kpi-card">
        <div class="audit-kpi-label">流量结算累计</div>
        <div class="audit-kpi-val">{{ formatTraffic(summary.traffic_total_mb || 0) }}</div>
        <div class="audit-kpi-sub">共 {{ summary.traffic_count || 0 }} 次节点结算</div>
      </div>
      <div class="audit-kpi-card">
        <div class="audit-kpi-label">卡密充值与告警</div>
        <div class="audit-kpi-val">{{ summary.recharge_count || 0 }} <span class="audit-kpi-unit">笔充值</span></div>
        <div class="audit-kpi-sub">安全/告警事件 {{ summary.alert_count || 0 }} 条</div>
      </div>
    </div>

    <!-- 主面板 -->
    <div class="cyber-card">
      <div class="card-header" style="flex-wrap: wrap; gap: 10px;">
        <div style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap;">
          <h3>全局审计明细</h3>
          <span class="tag-status tag-accent">管理员全局视图</span>
        </div>
        <div style="display: flex; gap: 8px; flex-wrap: wrap;">
          <button type="button" class="btn-cyber-action" :disabled="loading" @click="fetchAuditLogs">
            {{ loading ? '加载中...' : '刷新记录' }}
          </button>
          <button type="button" class="btn-cyber-primary" @click="exportJson">
            导出 JSON
          </button>
          <button
            v-if="!confirmClear"
            type="button"
            class="btn-cyber-danger"
            @click="confirmClear = true"
          >
            清理集群日志
          </button>
          <template v-else>
            <button type="button" class="btn-cyber-danger" :disabled="clearing" @click="clearClusterLogs">
              {{ clearing ? '清理中...' : '确认清空集群日志' }}
            </button>
            <button type="button" class="btn-cyber-action" @click="confirmClear = false">
              取消
            </button>
          </template>
        </div>
      </div>

      <!-- 分类切换标签 -->
      <div class="audit-tabs">
        <button
          v-for="tab in categoryTabs"
          :key="tab.id"
          type="button"
          class="audit-tab-btn"
          :class="{ active: filters.category === tab.id }"
          @click="setCategory(tab.id)"
        >
          <span>{{ tab.label }}</span>
          <span class="audit-tab-count">{{ tab.count }}</span>
        </button>
      </div>

      <!-- 筛选栏 -->
      <div class="audit-filter-bar">
        <input
          v-model="filters.keyword"
          type="text"
          class="cyber-input audit-search-input"
          placeholder="搜索账号、IP、节点名称、卡密或事件详情..."
          @keyup.enter="fetchAuditLogs"
        />
        <select v-model="filters.target_username" class="cyber-select" @change="fetchAuditLogs">
          <option value="">全部账号 (含集群)</option>
          <option value="system">仅集群系统 (system)</option>
          <option v-for="u in adminUsers" :key="u.username" :value="u.username">
            {{ u.username }}
          </option>
        </select>
        <select v-model="filters.level" class="cyber-select" @change="fetchAuditLogs">
          <option value="all">全部级别</option>
          <option value="success">成功 (success)</option>
          <option value="info">常规 (info)</option>
          <option value="warn">警告 (warn)</option>
          <option value="security">安全拦截 (security)</option>
        </select>
        <select v-model.number="filters.days" class="cyber-select" @change="fetchAuditLogs">
          <option :value="0">全部时间</option>
          <option :value="1">近 24 小时</option>
          <option :value="7">近 7 天</option>
          <option :value="30">近 30 天</option>
        </select>
        <button type="button" class="btn-cyber-primary" @click="fetchAuditLogs">查询</button>
      </div>

      <!-- 明细表 -->
      <div class="table-responsive" style="margin-top: 12px;">
        <table class="cyber-table">
          <thead>
            <tr>
              <th style="width: 158px;">发生时间</th>
              <th style="width: 118px;">所属账号</th>
              <th style="width: 96px;">分类</th>
              <th style="width: 148px;">动作 / 事件</th>
              <th style="width: 132px;">来源 IP / 节点</th>
              <th style="width: 112px; text-align: right;">额度变动</th>
              <th>审计详情</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in records" :key="`${item.scope}-${item.id}-${item.created_at}`">
              <td class="font-mono" style="font-size: 12px; color: var(--text-muted);">{{ item.created_at || '-' }}</td>
              <td class="font-mono" style="font-weight: 600;">{{ item.username || 'system' }}</td>
              <td>
                <span class="audit-cat-tag">{{ categoryLabel(item.category) }}</span>
              </td>
              <td>
                <span class="audit-level-dot" :class="`lvl-${item.level || 'info'}`"></span>
                <span class="font-mono" style="font-size: 12px;">{{ item.action || '-' }}</span>
              </td>
              <td class="font-mono" style="font-size: 12px; color: var(--text-secondary);">
                {{ item.node_name || item.ip || '-' }}
              </td>
              <td class="font-mono" style="text-align: right; font-size: 12px;">
                <span v-if="item.amount_mb > 0">
                  {{ item.category === 'recharge' ? '+' : '' }}{{ formatTraffic(item.amount_mb) }}
                </span>
                <span v-else style="color: var(--text-muted);">-</span>
              </td>
              <td style="font-size: 12.5px; color: var(--text-secondary); line-height: 1.5;">
                {{ item.detail || '-' }}
                <span v-if="item.card_code" class="font-mono" style="margin-left: 6px; color: var(--accent);">{{ item.card_code }}</span>
              </td>
            </tr>
            <tr v-if="!loading && records.length === 0">
              <td colspan="7" style="text-align: center; padding: 32px 12px; color: var(--text-muted);">
                当前筛选条件下暂无审计记录
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import axios from 'axios'
import { ElMessage } from 'element-plus'

const props = defineProps({
  adminUsers: { type: Array, default: () => [] },
  currentUser: { type: Object, required: true },
  adminPassword: { type: String, default: '' }
})

const loading = ref(false)
const clearing = ref(false)
const confirmClear = ref(false)
const records = ref([])
const summary = reactive({
  total: 0,
  alert_count: 0,
  login_count: 0,
  failed_login: 0,
  traffic_count: 0,
  traffic_total_mb: 0,
  recharge_count: 0,
  security_count: 0,
  cluster_count: 0
})

const filters = reactive({
  category: 'all',
  target_username: '',
  level: 'all',
  days: 0,
  keyword: ''
})

const categoryTabs = computed(() => [
  { id: 'all', label: '全部记录', count: summary.total || 0 },
  { id: 'login', label: '登录记录', count: summary.login_count || 0 },
  { id: 'traffic', label: '流量使用', count: summary.traffic_count || 0 },
  { id: 'recharge', label: '充值记录', count: summary.recharge_count || 0 },
  { id: 'security', label: '安全变动', count: summary.security_count || 0 },
  { id: 'cluster', label: '集群安全', count: summary.cluster_count || 0 }
])

const categoryLabel = (cat) => {
  const map = {
    login: '登录认证',
    traffic: '流量结算',
    recharge: '卡密充值',
    security: '账号安全',
    cluster: '集群事件'
  }
  return map[cat] || cat || '其他'
}

const formatTraffic = (mb) => {
  const n = Number(mb || 0)
  if (n >= 1024) return `${(n / 1024).toFixed(2)} GB`
  return `${n.toFixed(2)} MB`
}

const setCategory = (cat) => {
  filters.category = cat
  fetchAuditLogs()
}

const fetchAuditLogs = async () => {
  loading.value = true
  try {
    const res = await axios.post('/api/admin/audit/list', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      category: filters.category,
      target_username: filters.target_username,
      level: filters.level,
      days: filters.days,
      keyword: filters.keyword,
      limit: 300
    }, { timeout: 15000 })
    if (res.data?.code === 200) {
      records.value = res.data.records || []
      Object.assign(summary, res.data.summary || {})
    } else {
      ElMessage.error(res.data?.msg || '获取审计记录失败')
    }
  } catch (err) {
    ElMessage.error(err?.response?.data?.msg || '获取审计记录失败')
  } finally {
    loading.value = false
  }
}

const clearClusterLogs = async () => {
  clearing.value = true
  try {
    const res = await axios.post('/api/admin/audit/clear', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      scope: 'cluster'
    }, { timeout: 15000 })
    if (res.data?.code === 200) {
      ElMessage.success(res.data.msg || '集群日志已清理')
      confirmClear.value = false
      fetchAuditLogs()
    } else {
      ElMessage.error(res.data?.msg || '清理失败')
    }
  } catch (err) {
    ElMessage.error(err?.response?.data?.msg || '清理失败')
  } finally {
    clearing.value = false
  }
}

const exportJson = () => {
  const payload = {
    exported_at: new Date().toISOString(),
    scope: 'global_admin',
    filters: { ...filters },
    total: records.value.length,
    records: records.value
  }
  const blob = new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `xraypulse-admin-audit-${new Date().toISOString().slice(0, 10)}.json`
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  URL.revokeObjectURL(url)
  ElMessage.success(`已导出 ${records.value.length} 条审计记录`)
}

onMounted(() => {
  fetchAuditLogs()
})
</script>

<style scoped>
.audit-center-wrap {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.audit-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

@media (max-width: 960px) {
  .audit-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.audit-kpi-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  padding: 14px 16px;
}

.audit-kpi-label {
  font-size: 12px;
  color: var(--text-muted);
  margin-bottom: 6px;
}

.audit-kpi-val {
  font-size: 22px;
  font-weight: 700;
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
  font-family: var(--font-mono);
}

.audit-kpi-unit {
  font-size: 12px;
  font-weight: 500;
  color: var(--text-muted);
}

.audit-kpi-sub {
  font-size: 11.5px;
  color: var(--text-muted);
  margin-top: 4px;
}

.audit-kpi-sub.text-warn {
  color: var(--badge-warn-fg);
}

.audit-tabs {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: 10px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--border-subtle);
}

.audit-tab-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-secondary);
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: 7px;
  cursor: pointer;
}

.audit-tab-btn.active {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: var(--accent-border);
}

.audit-tab-count {
  font-family: var(--font-mono);
  font-size: 11px;
  opacity: 0.85;
}

.audit-filter-bar {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  margin-top: 12px;
  align-items: center;
}

.audit-search-input {
  flex: 1 1 220px;
}

.audit-cat-tag {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-secondary);
}

.audit-level-dot {
  display: inline-block;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  margin-right: 6px;
  vertical-align: middle;
}

.audit-level-dot.lvl-success { background: #10b981; }
.audit-level-dot.lvl-info { background: #3b82f6; }
.audit-level-dot.lvl-warn { background: #f59e0b; }
.audit-level-dot.lvl-security { background: #ef4444; }
</style>
