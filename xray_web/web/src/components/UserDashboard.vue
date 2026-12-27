<template>
  <div class="dashboard-grid">
    <!-- 1. 流量监控与配额 -->
    <div class="cyber-card">
      <div class="card-header">
        <div style="display: flex; align-items: center; gap: 8px;">
          <h3>流量监控与配额</h3>
          <span class="live-dot" title="已开启自动实时同步"></span>
        </div>
        <div style="display: flex; gap: 8px; align-items: center;">
          <span class="auto-sync-text">自动同步 (30s)</span>
          <span class="tag-status" :class="userStatusMeta.cls">{{ userStatusMeta.label }}</span>
        </div>
      </div>
      <div class="traffic-meter">
        <div class="meter-info">
          <div>
            <span class="data-val" :style="isOverQuota ? { color: 'var(--badge-used-fg)' } : {}">{{ currentUser.used_mb }}</span>
            <span class="data-unit">MB (已用)</span>
          </div>
          <div class="text-right">
            <span class="data-val">{{ currentUser.limit_mb === 0 ? '不限' : currentUser.limit_mb }}</span>
            <span class="data-unit">{{ currentUser.limit_mb === 0 ? '流量' : 'MB (总额)' }}</span>
          </div>
        </div>
        <div class="progress-track">
          <div class="progress-glow smooth-bar" :class="progressBarClass" :style="{ width: trafficPercent + '%' }"></div>
        </div>
        <div v-if="isOverQuota || isExpired" class="quota-alert-banner" :class="isOverQuota ? 'alert-danger' : 'alert-warn'">
          {{ isOverQuota ? '您的流量配额已用尽，节点接入与订阅已自动暂停。请使用右侧卡密充值或联系管理员增加流量后自动恢复。' : '您的套餐已到期，节点接入与订阅已自动暂停。请使用右侧卡密续费后自动恢复。' }}
        </div>
        <div class="expiry-notice">
          <span>套餐有效期：</span>
          <strong class="highlight-date">
            {{ (currentUser.expire_date && currentUser.expire_date.startsWith('2099')) ? '永久有效' : currentUser.expire_date }}
          </strong>
          <span v-if="currentUser.is_monthly === 1" class="monthly-tag">每月 {{ currentUser.reset_day }} 号重置</span>
        </div>
      </div>
    </div>

    <!-- 2. 多卡密批量充值 -->
    <div class="cyber-card">
      <div class="card-header">
        <h3>卡密充值续费</h3>
      </div>
      <p class="card-desc">支持单张或多张卡密（每行一张或空格分隔），一键自动批量累加核销：</p>
      <div class="redeem-box">
        <textarea v-model="rechargeCode" class="cyber-input cyber-textarea redeem-textarea" placeholder="KM-XXXX-XXXX&#10;KM-YYYY-YYYY (支持同时粘贴多张卡密)"></textarea>
        <button class="btn-cyber-success" :disabled="loading" style="height: auto; align-self: stretch;" @click="handleRecharge">
          {{ loading ? '核销中...' : '立即批量充值' }}
        </button>
      </div>
    </div>

    <!-- 3. 专属好友推荐邀请返利中心 -->
    <div class="cyber-card col-span-2">
      <div class="card-header">
        <div style="display: flex; align-items: center; gap: 8px;">
          <h3>好友推荐邀请返利中心</h3>
          <span class="tag-status tag-accent">双向互利</span>
        </div>
      </div>
      <p class="card-desc">
        将您的专属邀请链接或邀请码分享给好友，好友注册激活立即获赠额外高速流量与天数，您亦可获得丰厚流量与有效期双向累加奖励！
      </p>

      <div class="settings-2col-layout" style="margin-top: 14px;">
        <!-- 统计面板 -->
        <div class="column-stack">
          <div style="display: grid; grid-template-columns: repeat(3, 1fr); gap: 12px;">
            <div style="background: var(--bg-subtle); border: 1px solid var(--border-subtle); border-radius: 10px; padding: 14px; text-align: center;">
              <div style="font-size: 11px; color: var(--text-muted); margin-bottom: 4px;">成功邀请人数</div>
              <div style="font-size: 24px; font-weight: 700; color: var(--accent); font-variant-numeric: tabular-nums;">{{ currentUser.referral_count || 0 }} <span style="font-size: 12px; color: var(--text-muted); font-weight: 500;">人</span></div>
            </div>
            <div style="background: var(--bg-subtle); border: 1px solid var(--border-subtle); border-radius: 10px; padding: 14px; text-align: center;">
              <div style="font-size: 11px; color: var(--text-muted); margin-bottom: 4px;">累计获赠流量</div>
              <div style="font-size: 24px; font-weight: 700; color: var(--badge-ready-fg); font-variant-numeric: tabular-nums;">+{{ currentUser.referral_bonus_gb || 0 }} <span style="font-size: 12px; color: var(--text-muted); font-weight: 500;">GB</span></div>
            </div>
            <div style="background: var(--bg-subtle); border: 1px solid var(--border-subtle); border-radius: 10px; padding: 14px; text-align: center;">
              <div style="font-size: 11px; color: var(--text-muted); margin-bottom: 4px;">累计延长有效期</div>
              <div style="font-size: 24px; font-weight: 700; color: var(--badge-warn-fg); font-variant-numeric: tabular-nums;">+{{ currentUser.referral_bonus_days || 0 }} <span style="font-size: 12px; color: var(--text-muted); font-weight: 500;">天</span></div>
            </div>
          </div>
        </div>

        <!-- 邀请码与链接 -->
        <div class="column-stack">
          <div class="form-item" style="margin-bottom: 10px;">
            <label>您的专属推荐邀请码：</label>
            <div style="display: flex; gap: 8px;">
              <input :value="referralCode" readonly type="text" class="cyber-input font-mono" style="font-weight: 600; letter-spacing: 0.06em; color: var(--accent); background: var(--bg-subtle);" />
              <button class="btn-cyber-primary" style="white-space: nowrap; padding: 0 16px;" @click="$emit('copy', referralCode)">复制</button>
            </div>
          </div>
          <div class="form-item" style="margin-bottom: 0;">
            <label>您的专属好友直达推广链接：</label>
            <div style="display: flex; gap: 8px;">
              <input :value="referralLink" readonly type="text" class="cyber-input font-mono" style="font-size: 12px; color: var(--text-secondary); background: var(--bg-subtle);" />
              <button class="btn-cyber-success" style="white-space: nowrap; padding: 0 16px;" @click="$emit('copy', referralLink)">复制链接</button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 4. 节点列表与聚合订阅 -->
    <div class="cyber-card col-span-2">
      <div class="card-header header-nowrap-row">
        <h3 class="header-title-text">全球加速节点列表与通用订阅 (共 {{ currentUser.nodes ? currentUser.nodes.length : 0 }} 个节点)</h3>
        <div style="display: flex; gap: 8px; flex-shrink: 0; align-items: center; flex-wrap: wrap;">
          <button class="btn-header-action btn-cyber-primary" @click="$emit('copy', currentUser.sub_url)">
            复制订阅链接
          </button>
          <button class="btn-header-action btn-cyber-danger" @click="handleUserResetUuid">
            重置凭据 (UUID)
          </button>
          <button class="btn-header-action btn-client-download-main" @click="showClientModal = true">
            客户端下载
          </button>
        </div>
      </div>

      <p class="card-desc">
        订阅链接已自动聚合所有健康节点（支持 VLESS-REALITY + Hysteria2 UDP 双协议自动下发）；您亦可在此单节点切换 SNI 或单独复制：
      </p>

      <div class="node-grid">
        <div v-for="node in currentUser.nodes" :key="node.id" class="node-card">
          <div class="node-header">
            <div style="display: flex; align-items: center; gap: 6px; flex-wrap: wrap;">
              <span class="node-title">{{ node.name }}</span>
              <span v-if="node.hy2_link" class="hy2-node-badge" title="此节点已开启双协议，同时提供 VLESS-REALITY (TCP) 与 Hysteria2 (UDP)">
                双协议 · Hy2
              </span>
            </div>
            <span class="badge badge-ready">在线加速</span>
          </div>
          <div class="node-detail">
            <div>地址: {{ node.ip }}:{{ node.port }}</div>
            <div v-if="node.hy2_link" style="font-size: 11px; color: var(--accent); margin-top: 3px;">
              Hysteria2 UDP: 端口 {{ node.hy2_port || node.port }}<span v-if="node.hy2_mport"> · 跳跃 {{ node.hy2_mport }}</span> · SNI {{ node.hy2_sni || node.selected_sni || '默认' }}
            </div>

            <!-- 多 SNI 下拉选择器 -->
            <div v-if="node.server_names && node.server_names.length > 1" class="sni-select-wrap">
              <label style="color: var(--text-muted);">伪装SNI:</label>
              <select v-model="node.selected_sni" class="cyber-select" @change="onUserChangeNodeSni(node)">
                <option v-for="s in node.server_names" :key="s" :value="s">{{ s }}</option>
              </select>
            </div>
            <div v-else style="font-size: 11px; color: var(--text-muted); margin-top: 4px;">
              伪装SNI: {{ node.selected_sni || (node.server_names ? node.server_names[0] : '默认') }}
            </div>
          </div>

          <div class="node-card-footer">
            <div class="action-btn-right" style="flex-wrap: wrap; justify-content: flex-end;">
              <button class="btn-sm btn-action" @click="$emit('copy', node.link)">
                {{ node.hy2_link ? '复制 VLESS' : '复制链接' }}
              </button>
              <button class="btn-sm btn-edit" @click="$emit('open-qr', { link: node.link, name: node.name })">
                {{ node.hy2_link ? 'VLESS 码' : '二维码' }}
              </button>
              <button
                v-if="node.hy2_link"
                class="btn-sm btn-hy2-copy"
                title="复制 Hysteria2 UDP 加速节点链接"
                @click="$emit('copy', node.hy2_link)"
              >
                复制 Hy2
              </button>
              <button
                v-if="node.hy2_link"
                class="btn-sm btn-hy2-qr"
                title="显示 Hysteria2 二维码"
                @click="$emit('open-qr', { link: node.hy2_link, name: `${node.name} [Hy2-UDP]` })"
              >
                Hy2 码
              </button>
            </div>
          </div>
        </div>

        <div v-if="!currentUser.nodes || currentUser.nodes.length === 0" class="empty-node-tip">
          {{ isOverQuota ? '您的流量配额已用尽，节点暂已暂停。充值或联系管理员增加流量后将自动恢复。' : (isExpired ? '您的套餐已到期，节点暂已暂停。续费后将自动恢复。' : '暂无在线节点，请等待管理员启动并接入 xray_core 或 sing-box 远程节点。') }}
        </div>
      </div>
    </div>

    <!-- 5. 个人审计中心（严格账号权限隔离：仅本人数据） -->
    <div id="audit" class="cyber-card col-span-2" data-isolation-scope="self_only">
      <div class="card-header" style="flex-wrap: wrap; gap: 8px;">
        <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap;">
          <h3>个人审计中心</h3>
          <span class="tag-status tag-accent">仅本人可见 · 权限已隔离</span>
        </div>
        <div style="display: flex; gap: 8px; align-items: center;">
          <button type="button" class="btn-cyber-action" style="padding: 5px 12px; font-size: 12px;" :disabled="auditLoading" @click="fetchPersonalAudit">
            {{ auditLoading ? '刷新中...' : '刷新记录' }}
          </button>
          <button type="button" class="btn-cyber-primary" style="padding: 5px 12px; font-size: 12px;" @click="exportPersonalAudit">
            导出本人记录
          </button>
        </div>
      </div>

      <p class="card-desc">
        以下仅展示账号 <strong class="font-mono">{{ currentUser.username }}</strong> 的登录认证、流量结算、卡密充值与安全变动记录；服务端已强制实施跨账号权限隔离。
      </p>

      <div class="user-audit-kpi-row">
        <div class="user-audit-kpi">
          <div class="user-audit-kpi-label">登录次数</div>
          <div class="user-audit-kpi-val">{{ auditSummary.login_count || 0 }}</div>
        </div>
        <div class="user-audit-kpi">
          <div class="user-audit-kpi-label">累计结算流量</div>
          <div class="user-audit-kpi-val">{{ formatAuditTraffic(auditSummary.traffic_total_mb || 0) }}</div>
        </div>
        <div class="user-audit-kpi">
          <div class="user-audit-kpi-label">卡密充值笔数</div>
          <div class="user-audit-kpi-val">{{ auditSummary.recharge_count || 0 }}</div>
        </div>
        <div class="user-audit-kpi">
          <div class="user-audit-kpi-label">安全操作记录</div>
          <div class="user-audit-kpi-val">{{ auditSummary.security_count || 0 }}</div>
        </div>
      </div>

      <div class="user-audit-tabs">
        <button
          v-for="tab in auditTabs"
          :key="tab.id"
          type="button"
          class="user-audit-tab"
          :class="{ active: auditFilters.category === tab.id }"
          @click="selectAuditCategory(tab.id)"
        >
          <span>{{ tab.label }}</span>
          <span class="font-mono" style="font-size: 11px; opacity: 0.8;">{{ tab.count }}</span>
        </button>
      </div>

      <div class="user-audit-filters">
        <input
          v-model="auditFilters.keyword"
          type="text"
          class="cyber-input"
          style="flex: 1 1 200px;"
          placeholder="搜索 IP、节点名、卡密或详情..."
          @keyup.enter="fetchPersonalAudit"
        />
        <select v-model.number="auditFilters.days" class="cyber-select" @change="fetchPersonalAudit">
          <option :value="0">全部时间</option>
          <option :value="7">近 7 天</option>
          <option :value="30">近 30 天</option>
          <option :value="90">近 90 天</option>
        </select>
        <button type="button" class="btn-cyber-primary" style="padding: 6px 14px; font-size: 12px;" @click="fetchPersonalAudit">筛选</button>
      </div>

      <div class="table-responsive" style="margin-top: 12px;">
        <table class="cyber-table">
          <thead>
            <tr>
              <th style="width: 156px;">发生时间</th>
              <th style="width: 92px;">类型</th>
              <th style="width: 136px;">事件动作</th>
              <th style="width: 132px;">IP / 节点</th>
              <th style="width: 110px; text-align: right;">额度变动</th>
              <th>明细说明</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="rec in auditRecords" :key="`${rec.id}-${rec.created_at}`" :data-audit-user="rec.username">
              <td class="font-mono" style="font-size: 12px; color: var(--text-muted);">{{ rec.created_at || '-' }}</td>
              <td style="font-size: 12px; font-weight: 600;">{{ auditCategoryLabel(rec.category) }}</td>
              <td class="font-mono" style="font-size: 12px;">{{ rec.action || '-' }}</td>
              <td class="font-mono" style="font-size: 12px; color: var(--text-secondary);">{{ rec.node_name || rec.ip || '-' }}</td>
              <td class="font-mono" style="text-align: right; font-size: 12px;">
                <span v-if="rec.amount_mb > 0">
                  {{ rec.category === 'recharge' ? '+' : '' }}{{ formatAuditTraffic(rec.amount_mb) }}
                </span>
                <span v-else style="color: var(--text-muted);">-</span>
              </td>
              <td style="font-size: 12.5px; color: var(--text-secondary); line-height: 1.5;">
                {{ rec.detail || '-' }}
                <span v-if="rec.card_code" class="font-mono" style="margin-left: 6px; color: var(--accent);">{{ rec.card_code }}</span>
              </td>
            </tr>
            <tr v-if="!auditLoading && auditRecords.length === 0">
              <td colspan="6" style="text-align: center; padding: 24px 12px; color: var(--text-muted);">
                暂无符合条件的个人审计记录
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- 6. 用户安全中心与偏好设置 -->
    <div class="cyber-card col-span-2">
      <div class="card-header">
        <h3>账号安全中心与通知偏好</h3>
      </div>
      <div class="settings-2col-layout">
        <!-- 左列：通知通道设置 + 更换绑定邮箱 -->
        <div class="column-stack">
          <div class="panel-card">
            <h4>1. 到期与流量预警通道选择</h4>
            <div class="form-item" style="margin-top: 10px;">
              <div class="radio-group">
                <label class="radio-label">
                  <input type="radio" value="email" v-model="notifyForm.notify_type" /> 电子邮箱接收 ({{ currentUser.email || '未绑定' }})
                </label>
                <label class="radio-label">
                  <input type="radio" value="serverchan" v-model="notifyForm.notify_type" /> Server酱 (微信服务号直推)
                </label>
              </div>
            </div>

            <div class="form-item" v-if="notifyForm.notify_type === 'serverchan'">
              <label>Server酱 SendKey</label>
              <input v-model="notifyForm.serverchan_key" type="text" class="cyber-input font-mono" placeholder="SCTxxxxxxxxxx" />
            </div>

            <div class="btn-group" style="margin-top: 14px;">
              <button class="btn-cyber-success" style="padding: 6px 14px; font-size: 12px;" @click="saveNotifySettings">保存通知设置</button>
              <button class="btn-cyber-action" style="padding: 6px 14px; font-size: 12px;" @click="testUserNotify">发送测试通知</button>
            </div>
          </div>

          <div class="panel-card">
            <h4>2. 更换绑定电子邮箱 (新邮箱验证)</h4>
            <div style="font-size: 12px; color: var(--text-muted); margin: 8px 0 12px 0;">
              当前绑定邮箱：<b class="text-cyan">{{ currentUser.email || '尚未绑定' }}</b>
            </div>

            <div class="form-item">
              <label>拟绑定的新电子邮箱</label>
              <div class="code-send-group" style="max-width: 500px;">
                <input v-model="emailForm.new_email" type="email" class="cyber-input" placeholder="输入新的接收邮箱" />
                <button class="btn-cyber-code" :disabled="emailCountdown > 0 || sendingEmailCode" @click="sendChangeEmailCode">
                  {{ emailCountdown > 0 ? `${emailCountdown}s 后重试` : (sendingEmailCode ? '发送中...' : '发送新邮箱验证码') }}
                </button>
              </div>
            </div>

            <div class="form-item">
              <label>新邮箱接收到的 6 位验证码</label>
              <input v-model="emailForm.code" type="text" class="cyber-input" placeholder="输入新邮箱收到的验证码" />
            </div>

            <div class="form-item">
              <label>当前账号登录密码 (身份确认)</label>
              <input v-model="emailForm.password" type="password" class="cyber-input" placeholder="输入当前登录密码确认改绑" />
            </div>

            <button class="btn-cyber-primary" :disabled="loadingChangeEmail" style="width: auto; padding: 7px 22px; font-size: 12px;" @click="submitChangeEmail">
              {{ loadingChangeEmail ? '正在验证改绑...' : '确认更换绑定邮箱' }}
            </button>
          </div>
        </div>

        <!-- 右列：修改账户登录密码 -->
        <div class="column-stack">
          <div class="panel-card">
            <h4>3. 修改账户登录密码</h4>
            <div class="form-item" style="margin-top: 10px;">
              <label>当前原旧密码</label>
              <input v-model="pwdForm.old_pwd" type="password" class="cyber-input" placeholder="输入当前原旧密码" />
            </div>
            <div class="form-item">
              <label>设置新密码 (至少 6 位)</label>
              <input v-model="pwdForm.new_pwd" type="password" class="cyber-input" placeholder="输入新密码" />
            </div>
            <div class="form-item">
              <label>再次确认新密码</label>
              <input v-model="pwdForm.confirm_pwd" type="password" class="cyber-input" placeholder="再次输入新密码" />
            </div>
            <button class="btn-cyber-primary" style="width: auto; padding: 7px 22px; font-size: 12px; margin-top: 6px;" @click="submitChangePassword">
              确认变更登录密码
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- 弹窗：多端专属客户端获取中枢 -->
    <div v-if="showClientModal" class="modal-backdrop" @click="showClientModal = false">
      <div class="cyber-modal" style="max-width: 540px; text-align: left;" @click.stop>
        <h3>💻 专属加速客户端获取中心</h3>
        <p class="modal-tip">为您自动配置好的各平台客户端，解压即可直接加速使用：</p>

        <div class="client-pack-item">
          <div class="client-item-header">
            <span class="client-os-icon">🪟</span>
            <div>
              <b style="font-size: 14px; color: var(--text-primary);">Windows 平台 - v2rayN 专属独立版</b>
              <div class="client-item-desc">
                已集成 Xray 内核 + .NET 8 运行环境，预设您的专属订阅，开启自动系统代理与黑名单分流。
              </div>
            </div>
          </div>
          <button class="btn-cyber-download" style="margin-top: 10px; width: 100%; padding: 8px;" @click="downloadWindowsClient">
            ⬇️ 一键下载 Windows 专属客户端 (免安装便携版)
          </button>
        </div>

        <div class="client-pack-item" style="margin-top: 14px;">
          <div class="client-item-header">
            <span class="client-os-icon">🤖</span>
            <div>
              <b style="font-size: 14px; color: var(--text-primary);">Android 安卓平台 - v2rayNG</b>
              <div class="client-item-desc">
                手机打开已安装的 v2rayNG 即可秒级导入配置；如未安装，可直接下载官方纯净版 APK。
              </div>
            </div>
          </div>
          <div style="display: flex; gap: 8px; margin-top: 10px;">
            <button class="btn-sm btn-action" style="flex: 1; padding: 8px;" @click="importToV2rayNG">
              🚀 一键唤起 v2rayNG 自动导入
            </button>
            <button class="btn-sm btn-edit" style="flex: 1; padding: 8px;" @click="downloadAndroidApk">
              ⬇️ 下载官方 v2rayNG.apk
            </button>
          </div>
        </div>

        <div class="btn-group" style="justify-content: flex-end; margin-top: 20px;">
          <button class="btn-cyber-action" @click="showClientModal = false">关闭窗口</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted, onUnmounted } from 'vue'
import axios from 'axios'
import { ElMessage } from 'element-plus'

const props = defineProps({
  currentUser: { type: Object, required: true },
  userToken: { type: String, default: '' },
  userPassword: { type: String, default: '' }
})

const emit = defineEmits(['copy', 'open-qr', 'refresh-user', 'logout'])

const buildAuthConfig = () => {
  const headers = {}
  if (props.userToken) headers['X-User-Token'] = props.userToken
  return { headers }
}

const withUserAuth = (extra = {}) => {
  const payload = { username: props.currentUser.username, ...extra }
  if (props.userToken) {
    payload.user_token = props.userToken
  } else if (props.userPassword) {
    payload.password = props.userPassword
  }
  return payload
}

const handleAuthFailure = (errOrRes) => {
  const st = errOrRes?.response?.status ?? errOrRes?.data?.code
  if (st === 401 || st === 403) {
    ElMessage.warning(errOrRes?.response?.data?.msg || errOrRes?.data?.msg || '登录状态已失效，请重新登录')
    emit('logout')
    return true
  }
  return false
}

const loading = ref(false)
const rechargeCode = ref('')
const showClientModal = ref(false)

const notifyForm = reactive({
  notify_type: props.currentUser.notify_type || 'email',
  serverchan_key: props.currentUser.serverchan_key || ''
})

const pwdForm = reactive({ old_pwd: '', new_pwd: '', confirm_pwd: '' })

const emailForm = reactive({
  new_email: '',
  code: '',
  password: ''
})
const emailCountdown = ref(0)
const sendingEmailCode = ref(false)
const loadingChangeEmail = ref(false)

const auditLoading = ref(false)
const auditRecords = ref([])
const auditSummary = reactive({
  total: 0,
  login_count: 0,
  failed_login: 0,
  traffic_count: 0,
  traffic_total_mb: 0,
  recharge_count: 0,
  security_count: 0
})
const auditFilters = reactive({
  category: 'all',
  days: 0,
  keyword: ''
})

const auditTabs = computed(() => [
  { id: 'all', label: '全部记录', count: auditSummary.total || 0 },
  { id: 'login', label: '登录记录', count: auditSummary.login_count || 0 },
  { id: 'traffic', label: '流量使用', count: auditSummary.traffic_count || 0 },
  { id: 'recharge', label: '充值记录', count: auditSummary.recharge_count || 0 },
  { id: 'security', label: '安全变动', count: auditSummary.security_count || 0 }
])

const auditCategoryLabel = (cat) => {
  const map = { login: '登录认证', traffic: '流量结算', recharge: '卡密充值', security: '安全变动' }
  return map[cat] || cat || '其他'
}

const formatAuditTraffic = (mb) => {
  const n = Number(mb || 0)
  if (n >= 1024) return `${(n / 1024).toFixed(2)} GB`
  return `${n.toFixed(2)} MB`
}

const fetchPersonalAudit = async () => {
  if (!props.currentUser.username) return
  auditLoading.value = true
  try {
    const res = await axios.post('/api/user/audit_center', withUserAuth({
      category: auditFilters.category,
      days: auditFilters.days,
      keyword: auditFilters.keyword,
      limit: 150
    }), buildAuthConfig())
    if (res.data?.code === 200) {
      auditRecords.value = res.data.records || []
      Object.assign(auditSummary, res.data.summary || {})
    } else if (!handleAuthFailure(res)) {
      ElMessage.error(res.data?.msg || '获取个人审计记录失败')
    }
  } catch (err) {
    if (!handleAuthFailure(err)) {
      ElMessage.error(extractErrMsg(err, '获取个人审计记录失败'))
    }
  } finally {
    auditLoading.value = false
  }
}

const selectAuditCategory = (cat) => {
  auditFilters.category = cat
  fetchPersonalAudit()
}

const exportPersonalAudit = () => {
  const payload = {
    exported_at: new Date().toISOString(),
    isolation_scope: 'self_only',
    username: props.currentUser.username,
    total: auditRecords.value.length,
    records: auditRecords.value
  }
  const blob = new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `xraypulse-audit-${props.currentUser.username}-${new Date().toISOString().slice(0, 10)}.json`
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  URL.revokeObjectURL(url)
  ElMessage.success(`已导出本人 ${auditRecords.value.length} 条审计记录`)
}

const nowString = () => {
  const d = new Date()
  const p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

const isOverQuota = computed(() => {
  if (typeof props.currentUser.is_over_quota === 'boolean') return props.currentUser.is_over_quota
  return Number(props.currentUser.limit_mb || 0) > 0 && Number(props.currentUser.used_mb || 0) >= Number(props.currentUser.limit_mb)
})

const isExpired = computed(() => {
  if (typeof props.currentUser.is_expired === 'boolean') return props.currentUser.is_expired
  const exp = (props.currentUser.expire_date || '').trim()
  if (!exp || exp.startsWith('2099')) return false
  return exp < nowString()
})

const userStatusMeta = computed(() => {
  if (props.currentUser.status === 0 || props.currentUser.effective_status === 'banned') {
    return { label: 'BANNED · 已封禁', cls: 'status-danger' }
  }
  if (isOverQuota.value) {
    return { label: '流量已超额', cls: 'status-danger' }
  }
  if (isExpired.value) {
    return { label: '套餐已到期', cls: 'status-warn' }
  }
  return { label: 'ONLINE', cls: '' }
})

// 响应式计算流量百分比
const trafficPercent = computed(() => {
  if (!props.currentUser.limit_mb) return 15
  return Math.min(100, Math.round((Number(props.currentUser.used_mb || 0) / Number(props.currentUser.limit_mb)) * 100))
})

const progressBarClass = computed(() => {
  if (!props.currentUser.limit_mb) return ''
  const pct = (Number(props.currentUser.used_mb || 0) / Number(props.currentUser.limit_mb)) * 100
  if (pct >= 100) return 'bar-danger'
  if (pct >= 80) return 'bar-warn'
  return ''
})

const referralCode = computed(() => {
  return props.currentUser.referral_code || (props.currentUser.uuid ? props.currentUser.uuid.slice(0, 8).toUpperCase() : '')
})

const referralLink = computed(() => {
  const origin = window.location.origin
  return `${origin}/?ref=${referralCode.value}`
})

// ==================== 核心增强：前台无感自动轮询机制 ====================
let autoRefreshTimer = null
let emailCountdownTimer = null

const performSilentRefresh = () => {
  // 当用户正在当前标签页时，自动静默触发父组件刷新用户信息
  if (document.visibilityState === 'visible') {
    emit('refresh-user')
  }
}

onMounted(() => {
  // 每 30 秒自动静默同步一次最新已用流量与进度条
  autoRefreshTimer = setInterval(performSilentRefresh, 30000)
  document.addEventListener('visibilitychange', performSilentRefresh)
  fetchPersonalAudit()
})

onUnmounted(() => {
  if (autoRefreshTimer) {
    clearInterval(autoRefreshTimer)
    autoRefreshTimer = null
  }
  if (emailCountdownTimer) {
    clearInterval(emailCountdownTimer)
    emailCountdownTimer = null
  }
  document.removeEventListener('visibilitychange', performSilentRefresh)
})
// ======================================================================

const onUserChangeNodeSni = (node) => {
  if (!node.link || !node.selected_sni) return
  node.link = node.link.replace(/sni=[^&]+/, `sni=${node.selected_sni}`)
  ElMessage.success(`已切换该节点的伪装 SNI 为: ${node.selected_sni}`)
}

const extractErrMsg = (err, fallback) => err?.response?.data?.msg || fallback

const handleUserResetUuid = async () => {
  const tip =
    `⚠️ 确定要重置您的节点连接凭证 (UUID) 吗？\n\n` +
    `【为什么需要重置？】\n` +
    `如果您的节点链接或订阅地址不慎泄露，可通过重置 UUID 让旧凭据彻底失效。\n\n` +
    `【重置后要做什么？】\n` +
    `重置后原有的全部节点链接与订阅将【立即失效断网】！您需要在电脑/手机客户端中重新更新订阅。\n\n` +
    `确认重置吗？`

  if (!confirm(tip)) return
  try {
    const res = await axios.post('/api/user/reset_uuid', withUserAuth(), buildAuthConfig())
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      emit('refresh-user')
      fetchPersonalAudit()
    } else if (!handleAuthFailure(res)) {
      ElMessage.error(res.data.msg || '重置凭证失败')
    }
  } catch (err) {
    if (!handleAuthFailure(err)) {
      ElMessage.error(extractErrMsg(err, '重置凭证失败'))
    }
  }
}

const downloadWindowsClient = () => {
  if (!props.currentUser.username) return ElMessage.warning('用户未就绪')
  ElMessage.info('正在打包您的专属 v2rayN 客户端包，请稍候...')

  const tokenQ = props.userToken ? `&token=${encodeURIComponent(props.userToken)}` : ''
  const downloadUrl = `/api/user/download_client?username=${encodeURIComponent(props.currentUser.username)}${tokenQ}`
  const a = document.createElement('a')
  a.href = downloadUrl
  a.download = `v2rayN_WithCore_${props.currentUser.username}.zip`
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
}

const importToV2rayNG = () => {
  if (!props.currentUser.sub_url) return ElMessage.warning('未获取到有效订阅')
  emit('copy', props.currentUser.sub_url)
  const schemaUrl = `v2rayng://install-config?url=${encodeURIComponent(props.currentUser.sub_url)}`
  window.location.href = schemaUrl
  ElMessage.success('已复制订阅并尝试唤起 v2rayNG，若未自动弹出可手动在软件中点击从剪贴板导入！')
}

const downloadAndroidApk = () => {
  ElMessage.info('正在准备官方最新版 v2rayNG.apk 安装包...')
  const a = document.createElement('a')
  a.href = '/api/user/download_apk'
  a.download = 'v2rayNG_latest.apk'
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
}

const sendChangeEmailCode = async () => {
  if (!emailForm.new_email || !emailForm.new_email.includes('@')) {
    return ElMessage.warning('请输入合法的新电子邮箱地址')
  }
  if (emailForm.new_email.trim().toLowerCase() === (props.currentUser.email || '').toLowerCase()) {
    return ElMessage.warning('新邮箱不能与当前绑定的旧邮箱相同')
  }

  sendingEmailCode.value = true
  try {
    const res = await axios.post('/api/user/send_change_email_code', withUserAuth({
      new_email: emailForm.new_email
    }), buildAuthConfig())
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      emailCountdown.value = 60
      if (emailCountdownTimer) clearInterval(emailCountdownTimer)
      emailCountdownTimer = setInterval(() => {
        emailCountdown.value--
        if (emailCountdown.value <= 0) {
          clearInterval(emailCountdownTimer)
          emailCountdownTimer = null
        }
      }, 1000)
    } else if (!handleAuthFailure(res)) {
      ElMessage.error(res.data.msg)
    }
  } catch (err) {
    if (!handleAuthFailure(err)) {
      ElMessage.error(extractErrMsg(err, '发送验证码请求失败'))
    }
  } finally {
    sendingEmailCode.value = false
  }
}

const submitChangeEmail = async () => {
  if (!emailForm.new_email || !emailForm.code || !emailForm.password) {
    return ElMessage.warning('请填写新邮箱、验证码以及登录密码')
  }

  loadingChangeEmail.value = true
  try {
    const res = await axios.post('/api/user/change_email', {
      username: props.currentUser.username,
      new_email: emailForm.new_email,
      code: emailForm.code,
      password: emailForm.password
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      const newEmail = res.data.new_email || emailForm.new_email
      props.currentUser.email = newEmail

      const session = JSON.parse(localStorage.getItem('xray_auth_session') || '{}')
      if (session.user) {
        session.user.email = newEmail
        localStorage.setItem('xray_auth_session', JSON.stringify(session))
      }

      emailForm.new_email = ''
      emailForm.code = ''
      emailForm.password = ''
      emit('refresh-user')
      fetchPersonalAudit()
    } else {
      ElMessage.error(res.data.msg)
    }
  } catch (err) {
    ElMessage.error(extractErrMsg(err, '修改绑定邮箱失败'))
  } finally {
    loadingChangeEmail.value = false
  }
}

const handleRecharge = async () => {
  if (!rechargeCode.value || !rechargeCode.value.trim()) return ElMessage.warning('请输入至少一张卡密')
  loading.value = true
  try {
    const res = await axios.post('/api/recharge', withUserAuth({
      card_code: rechargeCode.value
    }), buildAuthConfig())
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      rechargeCode.value = ''
      emit('refresh-user')
      fetchPersonalAudit()
    } else if (!handleAuthFailure(res)) {
      ElMessage.error(res.data.msg)
    }
  } catch (err) {
    if (!handleAuthFailure(err)) {
      ElMessage.error(extractErrMsg(err, '卡密充值核销失败，请稍后重试'))
    }
  } finally {
    loading.value = false
  }
}

const saveNotifySettings = async () => {
  try {
    const res = await axios.post('/api/user/notify_settings', withUserAuth({
      notify_type: notifyForm.notify_type,
      serverchan_key: notifyForm.serverchan_key
    }), buildAuthConfig())
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      emit('refresh-user')
      fetchPersonalAudit()
    } else if (!handleAuthFailure(res)) {
      ElMessage.error(res.data.msg)
    }
  } catch (err) {
    if (!handleAuthFailure(err)) {
      ElMessage.error(extractErrMsg(err, '保存失败'))
    }
  }
}

const testUserNotify = async () => {
  try {
    const res = await axios.post('/api/user/test_notify', withUserAuth(), buildAuthConfig())
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
    } else if (!handleAuthFailure(res)) {
      ElMessage.error(res.data.msg)
    }
  } catch (err) {
    if (!handleAuthFailure(err)) {
      ElMessage.error(extractErrMsg(err, '测试发送失败'))
    }
  }
}

const submitChangePassword = async () => {
  if (!pwdForm.old_pwd || !pwdForm.new_pwd) return ElMessage.warning('请输入密码')
  if (pwdForm.new_pwd.length < 6) return ElMessage.warning('新密码长度不能少于 6 位')
  if (pwdForm.new_pwd !== pwdForm.confirm_pwd) return ElMessage.warning('两次密码不一致')
  try {
    const res = await axios.post('/api/user/change_password', {
      username: props.currentUser.username,
      old_password: pwdForm.old_pwd,
      new_password: pwdForm.new_pwd
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      emit('logout')
    } else {
      ElMessage.error(res.data.msg)
    }
  } catch (err) {
    ElMessage.error(extractErrMsg(err, '改密失败'))
  }
}
</script>

<style scoped>
.smooth-bar {
  transition: width 0.6s cubic-bezier(0.4, 0, 0.2, 1);
}

.live-dot {
  display: inline-block;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--badge-ready-fg);
}

.auto-sync-text {
  font-size: 11px;
  color: var(--text-muted);
  font-family: var(--font-mono);
}

.tag-accent {
  background: var(--accent-soft);
  color: var(--accent);
  border-color: var(--accent-border);
}

.btn-client-download-main {
  background: #059669;
  color: #ffffff;
  border: 1px solid #059669;
  font-weight: 600;
  cursor: pointer;
}
.btn-client-download-main:hover {
  background: #047857;
}

.node-card-footer {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
}
.action-btn-right {
  display: flex;
  gap: 6px;
  margin-left: auto;
}

.client-pack-item {
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  padding: 16px;
}
.client-item-header {
  display: flex;
  gap: 12px;
  align-items: flex-start;
}
.client-os-icon {
  font-size: 24px;
  line-height: 1;
}
.client-item-desc {
  font-size: 11px;
  color: var(--text-secondary);
  margin-top: 4px;
  line-height: 1.5;
}

.hy2-node-badge {
  font-size: 10px;
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 4px;
  background: var(--badge-purple-bg);
  color: var(--badge-purple-fg);
  border: 1px solid var(--badge-purple-border);
}

.btn-hy2-copy {
  background: var(--badge-purple-bg);
  color: var(--badge-purple-fg);
  border: 1px solid var(--badge-purple-border);
}

.btn-hy2-copy:hover {
  opacity: 0.88;
}

.btn-hy2-qr {
  background: var(--accent-soft);
  color: var(--accent);
  border: 1px solid var(--accent-border);
}

.btn-hy2-qr:hover {
  background: var(--accent);
  color: #ffffff;
}

.tag-status.status-danger {
  background: var(--badge-used-bg);
  color: var(--badge-used-fg);
  border-color: var(--badge-used-border);
}

.tag-status.status-warn {
  background: var(--badge-warn-bg);
  color: var(--badge-warn-fg);
  border-color: var(--badge-warn-border);
}

.progress-glow.bar-warn {
  background: #f59e0b;
}

.progress-glow.bar-danger {
  background: #ef4444;
}

.quota-alert-banner {
  margin: 10px 0;
  padding: 9px 12px;
  border-radius: 8px;
  font-size: 12px;
  line-height: 1.5;
  font-weight: 600;
}

.quota-alert-banner.alert-danger {
  background: var(--badge-used-bg);
  border: 1px solid var(--badge-used-border);
  color: var(--badge-used-fg);
}

.quota-alert-banner.alert-warn {
  background: var(--badge-warn-bg);
  border: 1px solid var(--badge-warn-border);
  color: var(--badge-warn-fg);
}

.user-audit-kpi-row {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
  margin-top: 12px;
}

@media (max-width: 768px) {
  .user-audit-kpi-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.user-audit-kpi {
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  padding: 10px 12px;
}

.user-audit-kpi-label {
  font-size: 11px;
  color: var(--text-muted);
  margin-bottom: 4px;
}

.user-audit-kpi-val {
  font-size: 18px;
  font-weight: 700;
  color: var(--text-primary);
  font-family: var(--font-mono);
  font-variant-numeric: tabular-nums;
}

.user-audit-tabs {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: 12px;
}

.user-audit-tab {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 10px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: 7px;
  cursor: pointer;
}

.user-audit-tab.active {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: var(--accent-border);
}

.user-audit-filters {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  margin-top: 10px;
  align-items: center;
}
</style>