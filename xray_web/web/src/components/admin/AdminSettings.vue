<template>
  <div class="cyber-card tab-content-card">
    <!-- 顶部操作条 -->
    <div class="card-header" style="margin-bottom: 16px;">
      <div>
        <h3>⚙️ 系统通告、推荐返利、数据库自动备份与全局运维</h3>
        <p class="card-desc">全站服务通告、新用户推荐奖励配置、自动化数据库热备份与灾难恢复、HTTPS 凭据状态中枢。</p>
      </div>
      <button class="btn-cyber-success" @click="saveAllSettings">💾 保存全局配置</button>
    </div>

    <!-- 子卡片选项卡导航 -->
    <div class="sub-tab-nav">
      <button
        class="sub-tab-btn"
        :class="{ active: settingsSubTab === 'backup' }"
        @click="settingsSubTab = 'backup'"
      >
        🗄️ 数据库自动备份与灾难恢复
        <span class="badge-count">{{ backupList.length }}份快照</span>
      </button>
      <button
        class="sub-tab-btn"
        :class="{ active: settingsSubTab === 'system' }"
        @click="settingsSubTab = 'system'"
      >
        📢 系统通告与新用户配额
      </button>
      <button
        class="sub-tab-btn"
        :class="{ active: settingsSubTab === 'referral' }"
        @click="settingsSubTab = 'referral'"
      >
        🎁 新用户注册推荐奖励
      </button>
      <button
        class="sub-tab-btn"
        :class="{ active: settingsSubTab === 'notify' }"
        @click="settingsSubTab = 'notify'"
      >
        📧 发信服务与通知推送中枢
      </button>
      <button
        class="sub-tab-btn"
        :class="{ active: settingsSubTab === 'cache' }"
        @click="openCacheSubTab"
      >
        ⚡ 缓存引擎 (Redis / SQL)
        <span
          class="badge-count"
          :class="cacheState.status.backend === 'redis' ? 'badge-cache-redis' : (cacheState.status.configured && !cacheState.status.redis_healthy ? 'badge-cache-warn' : 'badge-cache-sql')"
        >
          {{ cacheState.status.backend === 'redis' ? 'Redis' : (cacheState.status.configured && !cacheState.status.redis_healthy ? '已降级' : 'SQL') }}
        </span>
      </button>
      <button
        class="sub-tab-btn"
        :class="{ active: settingsSubTab === 'cert' }"
        @click="settingsSubTab = 'cert'"
      >
        🔐 HTTPS 证书与安全凭据
      </button>
      <button
        class="sub-tab-btn"
        :class="{ active: settingsSubTab === 'mcp' }"
        @click="openMcpSubTab"
      >
        🤖 MCP / AI Agent
        <span
          class="badge-count"
          :class="mcpState.mcp_enabled ? 'badge-mcp-on' : 'badge-mcp-off'"
        >
          {{ mcpState.mcp_enabled ? (mcpState.mcp_mode === 'readwrite' ? '读写已开' : '只读已开') : '未开启' }}
        </span>
      </button>
    </div>

    <!-- ==================== 子卡 1：数据库自动备份与灾难恢复 ==================== -->
    <div v-if="settingsSubTab === 'backup'" class="sub-tab-pane">
      <div class="space-y-4">
        <!-- 策略设置面板 -->
        <div class="panel-card">
          <div class="panel-card-header">
            <div class="panel-title-wrap">
              <span class="panel-icon">⚡</span>
              <div>
                <strong class="panel-title">双引擎数据库自动化热备份策略与配额限制</strong>
                <div class="panel-sub">SQLite 自动使用原生 WAL 无锁热备 (.db)；MySQL 自动导出事务级逻辑快照 (.json)</div>
              </div>
            </div>
            <label class="radio-label" style="margin: 0;">
              <input type="checkbox" v-model="settingsForm.auto_backup_enabled" @change="saveAllSettings" />
              <span :style="{ color: settingsForm.auto_backup_enabled ? '#10b981' : '#ef4444' }">
                {{ settingsForm.auto_backup_enabled ? '🟢 定期自动备份开启' : '🔴 自动备份已暂停' }}
              </span>
            </label>
          </div>

          <div class="strategy-grid">
            <div class="strategy-box">
              <label>⏱️ 定期自动备份频次周期：</label>
              <select v-model.number="settingsForm.backup_interval_hours" class="cyber-input" style="width: 100%;">
                <option :value="6">每 6 小时自动备份一次</option>
                <option :value="12">每 12 小时自动备份一次</option>
                <option :value="24">每 24 小时 (每天) 自动备份一次 (推荐)</option>
                <option :value="48">每 48 小时 (每两天) 自动备份一次</option>
                <option :value="168">每 7 天 (每周) 自动备份一次</option>
              </select>
              <span class="input-hint">由 Leader 进程全局定时器托管执行。</span>
            </div>

            <div class="strategy-box">
              <label>📦 备份数量限定 (保留最大份数)：</label>
              <div class="input-with-addon" style="width: 100%;">
                <input v-model.number="settingsForm.backup_max_count" type="number" min="1" max="50" class="cyber-input" />
                <span class="addon-text">份快照</span>
              </div>
              <span class="input-hint">超额将按时间先进先出自动轮替清理旧备份，避免撑爆磁盘。</span>
            </div>

            <div class="strategy-box">
              <label>📅 上次备份执行时间：</label>
              <div class="time-display font-mono">
                {{ (loadingSettings && !backupsLoaded && !settingsForm.last_backup_time) ? '加载中...' : (settingsForm.last_backup_time || '尚未执行') }}
              </div>
              <span class="input-hint">存储目录: <code>/data/backups/</code></span>
            </div>
          </div>

          <div class="backup-actions-bar">
            <button class="btn-cyber-primary" @click="saveAllSettings">💾 保存备份策略</button>
            <div style="display: flex; gap: 10px;">
              <input type="file" ref="fileUploadRef" accept=".db,.sqlite,.json" style="display: none;" @change="handleUploadDbFile" />
              <button class="btn-cyber-action" :disabled="uploadingBackup" @click="$refs.fileUploadRef.click()">
                {{ uploadingBackup ? '正在上传...' : '📤 上传 .db / .json 快照导入' }}
              </button>
              <button class="btn-cyber-success" :disabled="creatingBackup" @click="handleCreateBackupNow">
                {{ creatingBackup ? '正在生成快照...' : '⚡ 立即创建热备份快照' }}
              </button>
            </div>
          </div>
        </div>

        <!-- 历史快照版本表格 -->
        <div class="panel-card">
          <div class="panel-card-header">
            <div class="panel-title-wrap">
              <span class="panel-icon">🗃️</span>
              <div>
                <strong class="panel-title">历史备份版本与灾难恢复控制台</strong>
                <div class="panel-sub">
                  <template v-if="(loadingBackups || !backupsLoaded) && backupList.length === 0">
                    正在加载历史备份快照列表...
                  </template>
                  <template v-else>
                    当前共 {{ backupList.length }} 份快照 (限定保留上限: {{ settingsForm.backup_max_count }} 份)
                  </template>
                </div>
              </div>
            </div>
            <button class="btn-sm btn-action" :disabled="loadingBackups" @click="loadBackups">
              {{ loadingBackups ? '⏳ 加载中...' : '🔄 刷新列表' }}
            </button>
          </div>

          <div class="table-responsive" style="margin-top: 10px;">
            <table class="cyber-table">
              <thead>
                <tr>
                  <th>备份快照文件名</th>
                  <th>类型</th>
                  <th>大小</th>
                  <th>生成时间</th>
                  <th style="text-align: right; padding-right: 28px; width: 290px;">操作</th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="(loadingBackups || !backupsLoaded) && backupList.length === 0">
                  <td colSpan="5" style="text-align: center; padding: 30px; color: #38bdf8;">
                    ⏳ 正在加载历史备份快照列表，请稍候...
                  </td>
                </tr>
                <tr v-else-if="backupsLoadError && backupList.length === 0">
                  <td colSpan="5" style="text-align: center; padding: 30px; color: #f59e0b;">
                    ⚠️ 历史备份列表加载失败，请点击右上角「刷新列表」重试
                  </td>
                </tr>
                <tr v-else-if="backupList.length === 0">
                  <td colSpan="5" style="text-align: center; padding: 30px; color: #64748b;">
                    暂无历史备份，请点击上方「立即创建热备份快照」
                  </td>
                </tr>
                <tr v-for="item in backupList" :key="item.filename">
                  <td>
                    <span class="font-mono" style="font-size: 12px; font-weight: 600; color: var(--text-primary);">
                      {{ item.filename }}
                    </span>
                  </td>
                  <td>
                    <span v-if="item.filename.includes('_auto')" class="tag-badge tag-blue">🤖 定时自动</span>
                    <span v-else-if="item.filename.includes('_uploaded')" class="tag-badge tag-purple">📤 外部导入</span>
                    <span v-else class="tag-badge tag-green">👤 手动即时</span>
                  </td>
                  <td class="font-mono text-xs">{{ item.size_human }}</td>
                  <td class="font-mono text-xs text-muted">{{ item.created_at }}</td>
                  <td style="text-align: right; padding-right: 28px;">
                    <div class="backup-btn-group">
                      <button class="btn-backup-action btn-backup-download" title="下载备份快照到本地" @click="handleDownloadBackup(item.filename)">📥 下载</button>
                      <button class="btn-backup-action btn-backup-restore" title="一键安全恢复整个数据库" @click="openRestoreModal(item.filename)">🔄 一键恢复</button>
                      <button class="btn-backup-action btn-backup-delete" title="永久删除此备份快照" @click="handleDeleteBackup(item.filename)">🗑️ 删除</button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>

          <div class="backup-tips-box">
            <strong style="color: #fbbf24; display: block; margin-bottom: 4px;">🛡️ 双引擎数据库安全恢复机制说明：</strong>
            <div>• <b>SQLite 模式 (.db)：</b>还原前自动冷备 <code>.pre_restore_safety_bak</code>，自动清理 <code>-wal / -shm</code> 碎片，替换后自动执行 <code>PRAGMA integrity_check</code> 校验。</div>
            <div>• <b>MySQL / 跨库逻辑快照 (.json)：</b>基于 SQLAlchemy 事务级全表导入，发生任何异常自动回滚，支持 SQLite 与 MySQL 之间迁移。</div>
          </div>
        </div>
      </div>
    </div>

    <!-- ==================== 子卡 2：系统通告与新用户配额 ==================== -->
    <div v-else-if="settingsSubTab === 'system'" class="sub-tab-pane">
      <div class="settings-2col-layout">
        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">📢</span>
                <div>
                  <strong class="panel-title">前台登录页系统运行通告</strong>
                  <div class="panel-sub">登录/注册卡片顶部展示公告（留空则前台自动隐身）</div>
                </div>
              </div>
            </div>

            <!-- 推荐营销快速导入 -->
            <div class="referral-quick-bar">
              <div style="font-size: 12px; color: #c084fc;">
                <b>🎁 推荐营销快捷操作：</b> 可一键将新用户推荐送流量政策生成并填入公告。
              </div>
              <button class="btn-xs btn-action" style="background: linear-gradient(135deg, #9333ea 0%, #7e22ce 100%); border-color: #a855f7; white-space: nowrap;" @click="publishReferralNotice">
                📢 一键同步推荐奖励到公告
              </button>
            </div>

            <div class="form-item">
              <label>公告正文（支持多行换行）：</label>
              <textarea v-model="settingsForm.system_notice" rows="6" class="cyber-input cyber-textarea" placeholder="例如：欢迎加入！全节点已完成升级，高速晚高峰不卡顿..."></textarea>
              <span class="input-hint">保存后，前台用户打开登录卡片顶部将即时看到此公告。</span>
            </div>

            <div class="form-row-2" style="margin-top: 15px;">
              <div class="form-item">
                <label>新注册默认赠送流量 (MB)</label>
                <input v-model.number="settingsForm.reg_traffic_mb" type="number" class="cyber-input" placeholder="1024" />
                <span class="input-hint">填 0 为不赠送</span>
              </div>
              <div class="form-item">
                <label>新注册默认有效天数 (天)</label>
                <input v-model.number="settingsForm.reg_expire_days" type="number" class="cyber-input" placeholder="1" />
                <span class="input-hint">填 36500 为永久</span>
              </div>
            </div>

            <button class="btn-cyber-primary" style="margin-top: 10px;" @click="saveAllSettings">💾 保存公告与新用户配额</button>
          </div>
        </div>

        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">👁️</span>
                <div>
                  <strong class="panel-title">登录页前台公告实时预览效果</strong>
                  <div class="panel-sub">用户在访问登录认证页时的实际视觉呈现</div>
                </div>
              </div>
            </div>
            <div class="preview-box">
              <div style="display: flex; align-items: center; gap: 8px;">
                <span class="tag-badge tag-blue">SYSTEM BROADCAST</span>
                <span style="font-size: 12px; font-weight: 600; color: var(--text-primary);">全局服务运行通告</span>
              </div>
              <div class="preview-content font-mono">
                {{ (loadingSettings && !settingsForm.system_notice) ? '正在加载系统公告...' : (settingsForm.system_notice || '（暂无公告，前台将仅展示登录凭据表单）') }}
              </div>
              <div style="font-size: 11px; color: #64748b;">⚡ 节点由自动化集群全天候巡检，若遇连接波动请关注此栏。</div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- ==================== 子卡 3：新用户注册推荐奖励体系 ==================== -->
    <div v-else-if="settingsSubTab === 'referral'" class="sub-tab-pane">
      <div class="settings-2col-layout">
        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">🎁</span>
                <div>
                  <strong class="panel-title">双向推荐返利参数配置</strong>
                  <div class="panel-sub">新老用户双向赠送高速流量与延长账号有效期</div>
                </div>
              </div>
              <label class="radio-label" style="margin: 0;">
                <input type="checkbox" v-model="settingsForm.referral_enabled" />
                <span :style="{ color: settingsForm.referral_enabled ? '#10b981' : '#ef4444' }">
                  {{ settingsForm.referral_enabled ? '🟢 奖励已启用' : '🔴 奖励已停用' }}
                </span>
              </label>
            </div>

            <div class="inner-divider">
              <div class="inner-divider-title">👤 老用户 (邀请人) 获赠奖励</div>
              <div class="form-row-2">
                <div class="form-item">
                  <label>每邀 1 人赠送流量 (GB)</label>
                  <input v-model.number="settingsForm.referral_inviter_traffic_gb" type="number" class="cyber-input" placeholder="10" />
                </div>
                <div class="form-item">
                  <label>账户有效期延长 (天)</label>
                  <input v-model.number="settingsForm.referral_inviter_days" type="number" class="cyber-input" placeholder="30" />
                </div>
              </div>
            </div>

            <div class="inner-divider">
              <div class="inner-divider-title">🎉 新用户 (被邀请人) 获赠奖励</div>
              <div class="form-row-2">
                <div class="form-item">
                  <label>额外加赠新人礼包流量 (GB)</label>
                  <input v-model.number="settingsForm.referral_invitee_traffic_gb" type="number" class="cyber-input" placeholder="5" />
                </div>
                <div class="form-item">
                  <label>额外加赠有效天数 (天)</label>
                  <input v-model.number="settingsForm.referral_invitee_days" type="number" class="cyber-input" placeholder="30" />
                </div>
              </div>
            </div>

            <div class="inner-divider">
              <div class="inner-divider-title">🛡️ 防刷风控与上限</div>
              <div class="form-item">
                <label>单用户最大邀请奖励次数上限</label>
                <input v-model.number="settingsForm.referral_max_per_user" type="number" class="cyber-input" placeholder="50" />
                <span class="input-hint">达到上限后，邀请新用户不再继续累积奖励，杜绝恶意注册滥用。</span>
              </div>
            </div>

            <div style="display: flex; gap: 10px; margin-top: 15px;">
              <button class="btn-cyber-primary" @click="saveAllSettings">💾 保存推荐奖励参数</button>
              <button class="btn-cyber-action" style="background: linear-gradient(135deg, #7c3aed 0%, #6d28d9 100%); color: #fff; border-color: #8b5cf6;" @click="publishReferralNotice">
                📢 一键同步至系统公告
              </button>
            </div>
          </div>
        </div>

        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">📢</span>
                <div>
                  <strong class="panel-title">生成的营销公告效果与前台通知</strong>
                  <div class="panel-sub">根据当前设置格式化并即时发布至登录页及用户端公告</div>
                </div>
              </div>
            </div>

            <div class="form-item">
              <label>公告文案预览 (自动同步当前奖励数值)：</label>
              <textarea :value="generatedReferralNotice" rows="8" readonly class="cyber-input cyber-textarea font-mono" style="background: var(--bg-code); color: var(--accent);"></textarea>
            </div>

            <button class="btn-cyber-primary" style="width: 100%; padding: 10px 18px; margin-top: 10px;" @click="publishReferralNotice">
              🚀 确认并立即将上方内容发布到系统公告
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- ==================== 子卡 4：发信服务与通知推送中枢 ==================== -->
    <div v-else-if="settingsSubTab === 'notify'" class="sub-tab-pane">
      <div class="settings-2col-layout">
        <!-- 左列：用户群发中枢 + 管理员自身告警 -->
        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">📢</span>
                <div>
                  <strong class="panel-title">用户通知与消息群发中枢</strong>
                  <div class="panel-sub">按用户个人偏好自动路由投递 (邮件 / 微信服务号)</div>
                </div>
              </div>
            </div>

            <div class="form-item">
              <label>推送范围选择：</label>
              <div class="radio-group" style="flex-direction: row; gap: 20px;">
                <label class="radio-label">
                  <input type="radio" value="all" v-model="notifyPushForm.target" /> 👥 广播给全站有效用户
                </label>
                <label class="radio-label">
                  <input type="radio" value="single" v-model="notifyPushForm.target" /> 👤 定向发送给指定用户
                </label>
              </div>
            </div>

            <div class="form-item" v-if="notifyPushForm.target === 'single'">
              <label>目标接收用户名：</label>
              <input v-model="notifyPushForm.target_user" type="text" class="cyber-input" placeholder="输入要接收通知的用户名" />
            </div>

            <div class="form-item">
              <label>通知标题 (Title)：</label>
              <input v-model="notifyPushForm.title" type="text" class="cyber-input" placeholder="例如: 节点紧急维护通知 / 优惠活动" />
            </div>

            <div class="form-item">
              <label>通知正文内容 (Content)：</label>
              <textarea v-model="notifyPushForm.content" rows="4" class="cyber-input cyber-textarea" placeholder="输入通知详细内容，支持多行换行..."></textarea>
            </div>

            <button class="btn-cyber-primary" :disabled="sendingPush" style="width: auto; padding: 9px 24px;" @click="sendUserPushNotification">
              {{ sendingPush ? '正在派发通知任务...' : '🚀 立即投递通知' }}
            </button>
          </div>

          <!-- 管理员安全认证与通道 -->
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">👤</span>
                <div>
                  <strong class="panel-title">管理员自身通知通道、换绑与改密</strong>
                  <div class="panel-sub">管理员接收系统告警通道与安全认证</div>
                </div>
              </div>
            </div>

            <div class="form-item">
              <label>告警通道选择</label>
              <div class="radio-group">
                <label class="radio-label"><input type="radio" value="email" v-model="notifyForm.notify_type" /> 📧 电子邮箱接收</label>
                <label class="radio-label"><input type="radio" value="serverchan" v-model="notifyForm.notify_type" /> 📲 Server酱 (微信推送)</label>
              </div>
            </div>
            <div class="form-item" v-if="notifyForm.notify_type === 'serverchan'">
              <label>Server酱 SendKey：</label>
              <input v-model="notifyForm.serverchan_key" type="text" class="cyber-input font-mono" placeholder="SCTxxxxxxxxxx" />
            </div>
            <div class="btn-group" style="margin-top: 14px;">
              <button class="btn-cyber-success" style="padding: 6px 14px; font-size: 12px;" @click="saveNotifySettings">保存通知偏好</button>
              <button class="btn-cyber-action" style="padding: 6px 14px; font-size: 12px;" @click="testUserNotify">测试通知</button>
            </div>
          </div>
        </div>

        <!-- 右列：SMTP 发信配置 + 定时巡检 -->
        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">📧</span>
                <div>
                  <strong class="panel-title">SMTP 发信服务器参数配置</strong>
                  <div class="panel-sub">用于发送验证码与到期告警邮件</div>
                </div>
              </div>
            </div>
            <div class="smtp-status-box" :class="settingsForm.is_smtp_configured ? 'smtp-ready' : 'smtp-empty'">
              <span>{{ settingsForm.is_smtp_configured ? '🟢 SMTP 状态：就绪 (发信正常)' : '⚪ SMTP 状态：未完整配置' }}</span>
            </div>
            <div class="form-item"><label>SMTP 服务器地址</label><input v-model="settingsForm.smtp_host" type="text" class="cyber-input" placeholder="smtp.qq.com" /></div>
            <div class="form-row-2">
              <div class="form-item"><label>端口</label><input v-model="settingsForm.smtp_port" type="text" class="cyber-input" placeholder="465" /></div>
              <div class="form-item"><label>发件人显示名称</label><input v-model="settingsForm.smtp_sender" type="text" class="cyber-input" placeholder="Xray 节点中心" /></div>
            </div>
            <div class="form-item"><label>发信邮箱账号</label><input v-model="settingsForm.smtp_user" type="text" class="cyber-input" placeholder="service@example.com" /></div>
            <div class="form-item"><label>邮箱授权码 / 密码</label><input v-model="settingsForm.smtp_pass" type="password" class="cyber-input" :placeholder="settingsForm.has_smtp_pass ? '●●●●●● (留空保持原密码)' : '输入授权码'" /></div>
            <div class="form-item"><label class="radio-label"><input type="checkbox" v-model="settingsForm.smtp_ssl" /> 启用 SSL 安全加密</label></div>
            <div class="inner-divider">
              <div style="display: flex; gap: 8px;">
                <input v-model="testEmailTo" type="email" class="cyber-input" placeholder="接收测试邮箱 (test@example.com)" />
                <button class="btn-cyber-action" :disabled="testingEmail" style="padding: 6px 14px; font-size: 12px; white-space: nowrap;" @click="sendTestEmail">{{ testingEmail ? '...' : '发信测试' }}</button>
              </div>
            </div>
          </div>

          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">⏰</span>
                <div>
                  <strong class="panel-title">定时巡检、预警与每月流量重置</strong>
                  <div class="panel-sub">后台自动轮询配额并执行每月重置</div>
                </div>
              </div>
              <label class="radio-label" style="margin: 0;">
                <input type="checkbox" v-model="settingsForm.task_notify_enable" />
                <span :style="{ color: settingsForm.task_notify_enable ? '#10b981' : '#ef4444' }">{{ settingsForm.task_notify_enable ? '🟢 巡检中' : '🔴 暂停' }}</span>
              </label>
            </div>
            <div class="form-item">
              <label>轮询检测周期 (小时)</label>
              <div class="input-with-addon"><input v-model.number="settingsForm.task_interval_hours" type="number" class="cyber-input" /><span class="addon-text">小时 / 次</span></div>
            </div>
            <div class="form-item">
              <label>流量不足告警阈值 (%)</label>
              <div class="input-with-addon"><input v-model.number="settingsForm.task_traffic_threshold" type="number" class="cyber-input" /><span class="addon-text">%</span></div>
            </div>
            <div class="form-item">
              <label>套餐到期告警阈值 (天)</label>
              <div class="input-with-addon"><input v-model.number="settingsForm.task_expire_days" type="number" class="cyber-input" /><span class="addon-text">天</span></div>
            </div>
            <div class="inner-divider">
              <div style="font-size: 12px; color: #94a3b8; margin-bottom: 10px;">最近扫描完成时间：<b class="text-cyan">{{ (loadingSettings && !settingsForm.task_last_run) ? '加载中...' : (settingsForm.task_last_run || '尚未执行') }}</b></div>
              <button class="btn-cyber-primary" :disabled="triggeringTask" style="width: auto; padding: 7px 18px; font-size: 12px;" @click="triggerManualTask">
                {{ triggeringTask ? '扫描中...' : '⚡ 立即执行一次巡检与重置' }}
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- ==================== 子卡 5：缓存引擎监控与 Redis 热切换 ==================== -->
    <div v-else-if="settingsSubTab === 'cache'" class="sub-tab-pane">
      <div class="settings-2col-layout">
        <!-- 左列：缓存模式切换与 Redis 连接参数 -->
        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">⚡</span>
                <div>
                  <strong class="panel-title">缓存引擎模式与 Redis 加速配置</strong>
                  <div class="panel-sub">保存后持久化至 hub_config.json，多 Worker 进程 1~2 秒内自动热生效，无需重启容器</div>
                </div>
              </div>
            </div>

            <!-- 引擎选择卡片 -->
            <div class="cache-engine-grid">
              <label class="cache-engine-card" :class="{ selected: cacheForm.cache_mode === 'sql_cache' }">
                <input type="radio" value="sql_cache" v-model="cacheForm.cache_mode" />
                <div class="cache-engine-title">🗄️ 内置 SQL Cache</div>
                <div class="cache-engine-desc">零外部依赖，复用主库 <code>kv_cache</code> 表（{{ (cacheState.db_dialect || 'sqlite').toUpperCase() }}），开箱即用。</div>
              </label>
              <label class="cache-engine-card" :class="{ selected: cacheForm.cache_mode === 'redis' }">
                <input type="radio" value="redis" v-model="cacheForm.cache_mode" />
                <div class="cache-engine-title">🚀 Redis 高速加速</div>
                <div class="cache-engine-desc">毫秒级读写、高并发多 Worker 共享，故障自动熔断降级至 SQL Cache。</div>
              </label>
            </div>

            <!-- Redis 连接参数区 -->
            <div v-if="cacheForm.cache_mode === 'redis'" class="cache-form-section">
              <div class="inner-divider-title" style="display: flex; justify-content: space-between; align-items: center; margin-top: 14px;">
                <span>🔌 Redis 连接参数</span>
                <label class="radio-label" style="margin: 0; font-size: 12px;">
                  <input type="checkbox" v-model="cacheForm.use_custom_url" />
                  <span>使用完整 URL（支持 rediss:// TLS / ACL 用户名）</span>
                </label>
              </div>

              <div v-if="cacheForm.use_custom_url" class="form-item">
                <label>完整 Redis 连接 URL</label>
                <input
                  v-model="cacheForm.redis_url"
                  type="text"
                  class="cyber-input full-w font-mono"
                  :placeholder="cacheState.config.using_custom_url && cacheState.config.redis_url_masked ? `留空保持当前: ${cacheState.config.redis_url_masked}` : 'redis://:密码@127.0.0.1:6379/0 或 rediss://...'"
                />
                <span class="input-hint">如密码含 <code>@</code>、<code>:</code>、<code>#</code> 等特殊字符，建议取消勾选改用下方分项填写（后端自动 URL 转义）。</span>
              </div>

              <div v-else>
                <div class="form-row-2">
                  <div class="form-item">
                    <label>Redis 主机地址</label>
                    <input v-model="cacheForm.redis_host" type="text" class="cyber-input full-w font-mono" placeholder="127.0.0.1" />
                  </div>
                  <div class="form-item">
                    <label>端口</label>
                    <input v-model.number="cacheForm.redis_port" type="number" min="1" max="65535" class="cyber-input full-w font-mono" placeholder="6379" />
                  </div>
                </div>
                <div class="form-row-2">
                  <div class="form-item">
                    <label>Redis 密码（无密码留空）</label>
                    <input
                      v-model="cacheForm.redis_password"
                      type="password"
                      class="cyber-input full-w font-mono"
                      :disabled="cacheForm.clear_redis_password"
                      :placeholder="cacheState.config.has_redis_password ? '●●●●●● (留空保持已保存密码)' : '可选，无密码留空'"
                    />
                  </div>
                  <div class="form-item">
                    <label>库索引 (DB 0~15)</label>
                    <input v-model.number="cacheForm.redis_db" type="number" min="0" max="15" class="cyber-input full-w font-mono" placeholder="0" />
                  </div>
                </div>
                <div v-if="cacheState.config.has_redis_password" class="form-item" style="margin-top: -8px;">
                  <label class="radio-label" style="font-size: 12px;">
                    <input type="checkbox" v-model="cacheForm.clear_redis_password" />
                    <span>清除已保存的 Redis 密码（切换为无密码 Redis）</span>
                  </label>
                </div>
              </div>

              <div class="inner-divider">
                <div class="inner-divider-title">⚙️ 前缀与容错熔断调优</div>
                <div class="form-row-3">
                  <div class="form-item">
                    <label>Key 前缀</label>
                    <input v-model="cacheForm.redis_key_prefix" type="text" class="cyber-input full-w font-mono" placeholder="xray_hub:" />
                  </div>
                  <div class="form-item">
                    <label>连接超时 (秒)</label>
                    <input v-model.number="cacheForm.redis_timeout" type="number" step="0.1" min="0.3" max="15" class="cyber-input full-w font-mono" />
                  </div>
                  <div class="form-item">
                    <label>熔断冷却 (秒)</label>
                    <input v-model.number="cacheForm.redis_cooldown_seconds" type="number" min="5" max="600" class="cyber-input full-w font-mono" />
                  </div>
                </div>
              </div>
            </div>

            <!-- 操作按钮栏 -->
            <div class="cache-action-bar">
              <button
                v-if="cacheForm.cache_mode === 'redis'"
                type="button"
                class="btn-cyber-action"
                :disabled="testingCache"
                @click="handleTestRedis"
              >
                {{ testingCache ? '⏳ 正在 PING...' : '🔌 测试 Redis 连通性' }}
              </button>
              <button
                type="button"
                class="btn-cyber-primary"
                :disabled="savingCache"
                @click="handleSaveCacheConfig"
              >
                {{ savingCache ? '⏳ 正在校验并热切换...' : '💾 保存并立即热生效' }}
              </button>
            </div>

            <div v-if="cacheTestResult.text" class="cache-test-feedback" :class="cacheTestResult.ok ? 'ok' : 'err'">
              {{ cacheTestResult.ok ? '🟢' : '🔴' }} {{ cacheTestResult.text }}
            </div>
          </div>
        </div>

        <!-- 右列：缓存引擎实时运行遥测 & 生效说明 -->
        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">📡</span>
                <div>
                  <strong class="panel-title">当前缓存引擎实时运行状态</strong>
                  <div class="panel-sub">实时读取后端 CacheManager 实际工作模式与健康探针</div>
                </div>
              </div>
              <div style="display: flex; gap: 8px;">
                <button class="btn-sm btn-action" :disabled="loadingCache" @click="loadCacheStatus(true)">
                  {{ loadingCache ? '刷新中...' : '🔄 刷新状态' }}
                </button>
                <button class="btn-sm btn-reset" :disabled="flushingCache" @click="handleFlushCache">
                  {{ flushingCache ? '清理中...' : '🧹 清理业务缓存' }}
                </button>
              </div>
            </div>

            <!-- 实时状态横幅 -->
            <div
              class="smtp-status-box"
              :class="cacheState.status.backend === 'redis' ? 'smtp-ready' : (cacheState.status.configured && !cacheState.status.redis_healthy ? 'cache-degraded-box' : 'smtp-empty')"
              style="margin-bottom: 14px;"
            >
              <div v-if="cacheState.status.backend === 'redis'">
                🟢 <b>当前运行引擎：Redis 高速缓存（健康运行中）</b>
                <div style="font-size: 11px; margin-top: 3px;">
                  目标地址: <code>{{ cacheState.config.redis_url_masked || `${cacheState.config.redis_host}:${cacheState.config.redis_port}/${cacheState.config.redis_db}` }}</code>
                </div>
              </div>
              <div v-else-if="cacheState.status.configured && !cacheState.status.redis_healthy">
                🟠 <b>当前运行引擎：SQL Cache（Redis 异常，已自动熔断降级）</b>
                <div style="font-size: 11px; margin-top: 3px;">
                  冷却倒计时: <b>{{ cacheState.status.cooldown_remaining }}s</b> · 错误: {{ cacheState.status.last_error || '连接超时或认证失败' }}
                </div>
              </div>
              <div v-else>
                🔵 <b>当前运行引擎：内置 SQL Cache（kv_cache 表）</b>
                <div style="font-size: 11px; margin-top: 3px;">
                  复用当前 {{ (cacheState.db_dialect || 'sqlite').toUpperCase() }} 主库共享缓存表，单机零外部依赖。
                </div>
              </div>
            </div>

            <!-- 指标网格 -->
            <div class="cache-metrics-grid">
              <div class="cache-metric-item">
                <div class="cache-metric-label">配置生效来源</div>
                <div class="cache-metric-val">
                  {{
                    cacheState.config.config_source === 'hub_config'
                      ? 'hub_config.json'
                      : cacheState.config.config_source === 'env'
                        ? '容器环境变量'
                        : '系统默认内置'
                  }}
                </div>
              </div>
              <div class="cache-metric-item">
                <div class="cache-metric-label">Key 命名空间前缀</div>
                <div class="cache-metric-val font-mono">{{ cacheState.config.redis_key_prefix || 'xray_hub:' }}</div>
              </div>
              <div class="cache-metric-item" v-if="cacheState.status.backend === 'redis'">
                <div class="cache-metric-label">Redis PING 延迟</div>
                <div class="cache-metric-val text-emerald font-mono">
                  {{ cacheState.status.ping_ms !== null && cacheState.status.ping_ms !== undefined ? `${cacheState.status.ping_ms} ms` : '-' }}
                </div>
              </div>
              <div class="cache-metric-item" v-if="cacheState.status.backend === 'redis'">
                <div class="cache-metric-label">Redis 版本 / 内存</div>
                <div class="cache-metric-val font-mono">
                  {{ cacheState.status.redis_version || '未知' }} / {{ cacheState.status.used_memory_human || '-' }}
                </div>
              </div>
              <div class="cache-metric-item" v-if="cacheState.status.backend === 'redis'">
                <div class="cache-metric-label">当前 DB 键数 / 连接数</div>
                <div class="cache-metric-val font-mono">
                  {{ cacheState.status.dbsize ?? '-' }} keys / {{ cacheState.status.connected_clients ?? '-' }} clients
                </div>
              </div>
              <div class="cache-metric-item">
                <div class="cache-metric-label">SQL kv_cache 有效条目</div>
                <div class="cache-metric-val font-mono">{{ cacheState.status.sql_cache_entries ?? 0 }} 条</div>
              </div>
            </div>

            <!-- 生效机制与网络说明 -->
            <div class="backup-tips-box" style="margin-top: 14px;">
              <strong style="color: #38bdf8; display: block; margin-bottom: 6px;">💡 热切换生效机制与 Docker 网络提示：</strong>
              <div>• <b>即时热生效（无需重启容器）：</b>点击「保存并立即热生效」后，后端原子写入 <code>{{ cacheState.config.hub_config_path || '/data/hub_config.json' }}</code>，所有 Granian Worker 进程会在 <b>1~2 秒内</b>自动检测文件变化并无缝切换客户端连接。</div>
              <div>• <b>无需迁移缓存数据：</b>缓存仅存放短期热点（验证码、限流窗口、配置/节点/用户 30 秒快照），切换后自动回源主库重建。</div>
              <div>• <b>Docker 网络地址：</b><code>network_mode: host</code> 填宿主机 <code>127.0.0.1</code>；若使用 <code>ports</code> 桥接映射，请填写同一 Docker 网络内的 Redis 容器服务名（如 <code>redis</code>）或宿主机内网 IP。</div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- ==================== 子卡 6：HTTPS 证书与安全凭据 ==================== -->
    <div v-else-if="settingsSubTab === 'cert'" class="sub-tab-pane">
      <div class="settings-2col-layout">
        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">🔐</span>
                <div>
                  <strong class="panel-title">当前 TLS/HTTPS 证书凭据状态</strong>
                  <div class="panel-sub">运行期证书统一维护于 /app/certs，支持 Granian SIGHUP 平滑加载</div>
                </div>
              </div>
              <button class="btn-sm btn-action" @click="loadCertInfo">🔄 检查状态</button>
            </div>

            <!-- 证书状态横幅 -->
            <div class="smtp-status-box" :class="(certInfo.status === 'valid' || certInfo.status === 'nginx_managed') ? 'smtp-ready' : 'smtp-empty'" style="margin-bottom: 14px;">
              <div v-if="certInfo.status === 'nginx_managed'">
                🌐 <b>前后端分离模式已开启（SEPARATE_FRONTEND=true）</b>
                <div style="font-size: 11px; margin-top: 2px;">后端以纯 HTTP 运行，静态资源与 HTTPS/TLS 证书已完全交由前置 Nginx 托管。</div>
              </div>
              <div v-else-if="certInfo.is_self_signed">
                🟢 <b>当前正在使用标准现代自签名证书 (10年期)</b>
                <div style="font-size: 11px; margin-top: 2px;">已预置 digitalSignature 密钥用途与通配符 SAN，开机即用，零配置免维护。</div>
              </div>
              <div v-else-if="certInfo.status === 'valid'">
                🟢 <b>当前证书工作正常 (受信任商业证书)</b>
                <div style="font-size: 11px; margin-top: 2px;">签发机构: {{ certInfo.issuer }} | 剩余天数: {{ certInfo.days_left }} 天</div>
              </div>
              <div v-else>
                ⚪ 证书就绪，开机自动生成自签名证书兜底。
              </div>
            </div>

            <div style="display: flex; flex-direction: column; gap: 8px; font-size: 12px; color: var(--text-secondary); margin-bottom: 16px;">
              <div>• <b>公钥证书路径：</b><code>{{ certInfo.cert_path || '/app/certs/fullchain.pem' }}</code><span v-if="certInfo.status !== 'nginx_managed'"> (权限 0644)</span></div>
              <div>• <b>私钥文件路径：</b><code>{{ certInfo.key_path || '/app/certs/privkey.pem' }}</code><span v-if="certInfo.status !== 'nginx_managed'"> (权限 0600)</span></div>
              <div v-if="certInfo.status !== 'nginx_managed'">• <b>剩余有效时长：</b><span class="text-emerald" style="font-weight: bold;">{{ certInfo.days_left }} 天</span></div>
            </div>

            <button
              v-if="certInfo.status !== 'nginx_managed'"
              class="btn-cyber-primary"
              :disabled="regeneratingCert"
              @click="handleRegenerateSelfSigned"
            >
              {{ regeneratingCert ? '正在生成中...' : '🔄 重新生成 10 年期自签名证书' }}
            </button>
          </div>
        </div>

        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">🛡️</span>
                <div>
                  <strong class="panel-title">证书极简运行架构说明</strong>
                  <div class="panel-sub">无感自动加载与外部权威证书标准挂载</div>
                </div>
              </div>
            </div>

            <div class="preview-box" style="font-size: 12px; line-height: 1.6; color: var(--text-secondary);">
              <div>
                <b class="text-cyan">1. 内置现代自签名证书（开机零配置）：</b>
                <p style="margin: 4px 0 10px 0; color: var(--text-muted);">
                  系统默认预制具备 <code>digitalSignature</code> 与通配符 SAN 的自签证书，开机即刻监听 HTTPS，完美支持现代 Chrome / Edge 浏览器访问。
                </p>
              </div>

              <div>
                <b class="text-emerald">2. 自定义权威商业证书挂载（推荐）：</b>
                <p style="margin: 4px 0 10px 0; color: var(--text-muted);">
                  如需使用已有域名证书（如腾讯云/阿里云/Cloudflare/宝塔证书），仅需在启动 Docker 容器时挂载只读目录：
                </p>
                <pre class="font-mono" style="padding: 12px 14px; background: var(--bg-code); border: 1px solid var(--border-subtle); border-radius: 8px; font-size: 12.5px; line-height: 1.65; color: var(--accent); overflow-x: auto; margin-bottom: 10px;">
docker run -d -p 3000:8443 \
  -v /data/xray:/data \
  -v /www/server/panel/vhost/cert/example.com:/certs:ro \
  wimotek/xray-web
                </pre>
                <p style="color: #94a3b8; margin: 0;">
                  采用 <code>dumb-init + gosu</code> Root-Init-Drop 架构：启动初瞬以 root 读取宝塔等 <code>0600</code> 只读证书至容器内部隔离区并设 <code>appuser</code> 权属后立即降权运行，不修改宿主机原文件；同时自动识别 <code>-p 3000:8443</code> 等对外映射端口。
                </p>
              </div>

              <div style="font-size: 11px; color: #64748b; margin-top: 12px; border-top: 1px solid rgba(255,255,255,0.08); padding-top: 8px;">
                ✨ 彻底移除不稳定且繁琐的在线 ACME 续订工具，系统体积减少 30MB+，运行环境更加纯粹健壮。
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- ==================== 子卡 7：MCP / AI Agent 接入中枢 ==================== -->
    <div v-else-if="settingsSubTab === 'mcp'" class="sub-tab-pane">
      <div class="settings-2col-layout">
        <!-- 左列：MCP 开关、权限策略与独立 Bearer Token 管理 -->
        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">🤖</span>
                <div>
                  <strong class="panel-title">Model Context Protocol (MCP) 接入控制</strong>
                  <div class="panel-sub">标准 Streamable HTTP 协议，支持 Cursor / Claude / Dify / OpenClaw / n8n 直接纳管集群</div>
                </div>
              </div>
              <label class="radio-label" style="margin: 0;">
                <input type="checkbox" v-model="mcpForm.mcp_enabled" />
                <span :style="{ color: mcpForm.mcp_enabled ? '#10b981' : '#94a3b8' }">
                  {{ mcpForm.mcp_enabled ? '🟢 服务已开启' : '⚪ 服务未开启' }}
                </span>
              </label>
            </div>

            <!-- 实时运行状态横幅 -->
            <div
              class="smtp-status-box"
              :class="mcpState.mcp_enabled ? 'smtp-ready' : 'smtp-empty'"
              style="margin-bottom: 14px;"
            >
              <div v-if="mcpState.mcp_enabled">
                🟢 <b>MCP 端点运行中（{{ mcpState.mcp_mode === 'readwrite' ? (mcpState.mcp_allow_destructive ? '读写 + 高危删除' : '读写运维') : '只读巡检' }}）</b>
                <div style="font-size: 11px; margin-top: 3px;">
                  已开放 <b>{{ mcpActiveToolCount }}</b> / {{ mcpState.tool_catalog.length }} 个运维工具 · 最近调用: <code>{{ mcpState.mcp_last_used_at || '尚未调用' }}</code>
                </div>
              </div>
              <div v-else>
                ⚪ <b>MCP 端点当前处于关闭状态</b>
                <div style="font-size: 11px; margin-top: 3px;">
                  勾选右上角开关并保存后，将自动生成独立高熵 Bearer Token 并开放 <code>/api/mcp</code> 接入。
                </div>
              </div>
            </div>

            <!-- 权限模式选择 -->
            <div class="inner-divider-title" style="margin-bottom: 8px;">🛡️ Agent 权限边界（服务端强校验）</div>
            <div class="cache-engine-grid">
              <label class="cache-engine-card" :class="{ selected: mcpForm.mcp_mode === 'readonly' }">
                <input type="radio" value="readonly" v-model="mcpForm.mcp_mode" />
                <div class="cache-engine-title">🔍 只读巡检（默认推荐）</div>
                <div class="cache-engine-desc">仅允许查看集群概览、节点/用户状态、审计日志、SNI 探测与实时测活，禁止任何修改操作。</div>
              </label>
              <label class="cache-engine-card" :class="{ selected: mcpForm.mcp_mode === 'readwrite' }">
                <input type="radio" value="readwrite" v-model="mcpForm.mcp_mode" />
                <div class="cache-engine-title">🛠️ 读写运维</div>
                <div class="cache-engine-desc">额外开放节点审批/启停、多 SNI 与 Hy2 修改、建号/续期、批量制卡与热备份快照。</div>
              </label>
            </div>

            <!-- 高危删除额外开关 -->
            <div v-if="mcpForm.mcp_mode === 'readwrite'" class="mcp-danger-box">
              <label class="radio-label" style="margin: 0; align-items: flex-start;">
                <input type="checkbox" v-model="mcpForm.mcp_allow_destructive" style="margin-top: 3px;" />
                <span>
                  <b style="color: #fca5a5;">允许高危永久删除工具（delete_node / delete_user）</b>
                  <span class="input-hint" style="display: block; margin-top: 2px;">
                    默认关闭；即使开启也必须显式传入 <code>confirm=true</code>，且始终禁止删除管理员账号。
                  </span>
                </span>
              </label>
            </div>

            <!-- 独立 Bearer 令牌管理 -->
            <div class="inner-divider">
              <div class="inner-divider-title">🔑 独立访问令牌（Authorization: Bearer）</div>
              <div class="mcp-token-box">
                <div class="mcp-token-value font-mono">
                  <template v-if="mcpFreshToken">{{ mcpFreshToken }}</template>
                  <template v-else-if="mcpState.has_token">{{ mcpState.token_masked }}</template>
                  <template v-else>尚未生成（开启并保存或点击右侧生成）</template>
                </div>
                <div style="display: flex; gap: 6px; flex-shrink: 0;">
                  <button
                    v-if="mcpFreshToken"
                    type="button"
                    class="btn-sm btn-action"
                    @click="copyMcpText(mcpFreshToken, 'MCP 访问令牌')"
                  >
                    📋 复制明文
                  </button>
                  <button
                    type="button"
                    class="btn-sm btn-reset"
                    :disabled="rotatingMcpToken"
                    @click="handleRotateMcpToken"
                  >
                    {{ rotatingMcpToken ? '生成中...' : (mcpState.has_token ? '🔄 轮换令牌' : '✨ 生成令牌') }}
                  </button>
                </div>
              </div>
              <div v-if="mcpFreshToken" class="mcp-fresh-tip">
                ⚠️ 新令牌仅在本次页面停留期间明文展示，请立即复制保存到您的 Agent 客户端；刷新页面后将自动脱敏隐藏。
              </div>
              <span v-else class="input-hint">与管理员登录密码完全隔离，支持随时一键轮换吊销旧令牌；每次工具调用均写入安全审计日志并受限流保护。</span>
            </div>

            <div class="cache-action-bar">
              <button
                type="button"
                class="btn-cyber-primary"
                :disabled="savingMcp"
                @click="handleSaveMcpConfig"
              >
                {{ savingMcp ? '⏳ 正在保存...' : '💾 保存 MCP 配置' }}
              </button>
              <button
                type="button"
                class="btn-cyber-action"
                :disabled="loadingMcp"
                @click="loadMcpConfig(true)"
              >
                {{ loadingMcp ? '刷新中...' : '🔄 刷新状态' }}
              </button>
            </div>
          </div>

          <!-- 可用 MCP Tools 清单 -->
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">🧰</span>
                <div>
                  <strong class="panel-title">内置 MCP 工具清单（{{ mcpActiveToolCount }}/{{ mcpState.tool_catalog.length }} 已开放）</strong>
                  <div class="panel-sub">服务端会在 tools/list 与 tools/call 双重按当前权限模式严格过滤</div>
                </div>
              </div>
            </div>

            <div class="mcp-tool-list">
              <div
                v-for="tool in mcpState.tool_catalog"
                :key="tool.name"
                class="mcp-tool-row"
                :class="{ locked: !tool.enabled }"
              >
                <div class="mcp-tool-head">
                  <code class="mcp-tool-name">{{ tool.name }}</code>
                  <div style="display: flex; align-items: center; gap: 6px;">
                    <span
                      class="tag-badge"
                      :class="tool.scope === 'read' ? 'tag-blue' : (tool.scope === 'write' ? 'tag-green' : 'tag-danger')"
                    >
                      {{ tool.scope === 'read' ? '只读' : (tool.scope === 'write' ? '写入' : '高危') }}
                    </span>
                    <span class="mcp-tool-state">{{ tool.enabled ? '✅ 可用' : '🔒 未授权' }}</span>
                  </div>
                </div>
                <div class="mcp-tool-desc">{{ tool.summary }}</div>
              </div>
            </div>
          </div>
        </div>

        <!-- 右列：接入端点信息与客户端一键配置 -->
        <div class="column-stack">
          <div class="panel-card">
            <div class="panel-card-header">
              <div class="panel-title-wrap">
                <span class="panel-icon">🔌</span>
                <div>
                  <strong class="panel-title">AI Agent 客户端接入配置</strong>
                  <div class="panel-sub">兼容所有支持 Streamable HTTP 的 MCP 客户端（Cursor / Claude / Dify / n8n / OpenClaw）</div>
                </div>
              </div>
              <button
                type="button"
                class="btn-sm btn-action"
                @click="copyMcpText(mcpClientConfigJson, 'MCP 客户端配置 JSON')"
              >
                📋 复制 JSON
              </button>
            </div>

            <div class="cache-metrics-grid" style="margin-bottom: 14px;">
              <div class="cache-metric-item">
                <div class="cache-metric-label">MCP 接入地址 (Streamable HTTP)</div>
                <div class="cache-metric-val font-mono" style="font-size: 12px; color: #38bdf8;">
                  {{ mcpEffectiveEndpoint }}
                </div>
              </div>
              <div class="cache-metric-item">
                <div class="cache-metric-label">协议版本 / 传输方式</div>
                <div class="cache-metric-val font-mono" style="font-size: 12px;">
                  {{ mcpState.protocol_version || '2025-03-26' }} · POST JSON-RPC 2.0
                </div>
              </div>
            </div>

            <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 6px;">
              <span style="font-size: 12px; font-weight: 600; color: var(--text-secondary);">标准 MCP 配置片段（Cursor / Claude / 通用 Agent）：</span>
              <button
                type="button"
                class="btn-xs btn-action"
                @click="copyMcpText(mcpEffectiveEndpoint, 'MCP 端点地址')"
              >
                复制 URL
              </button>
            </div>
            <pre class="mcp-code-pre font-mono">{{ mcpClientConfigJson }}</pre>

            <div class="backup-tips-box" style="margin-top: 14px;">
              <strong style="color: #38bdf8; display: block; margin-bottom: 6px;">💡 安全接入建议：</strong>
              <div>• <b>生产环境默认使用「只读巡检」：</b>让 Agent 自动巡检离线节点、检测多 SNI 证书有效性与汇总审计日志，确认无误后再按需开启「读写运维」。</div>
              <div>• <b>敏感数据自动隔离：</b>所有工具输出均自动剔除节点私钥、管理员密码哈希与 SMTP 密钥，不通过 URL 参数传递令牌。</div>
              <div>• <b>Nginx / Cloudflare 代理注意：</b>请确保 <code>/api/mcp</code> 路径放行 <code>POST</code> 请求并保留 <code>Authorization</code> 请求头。</div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 弹窗：数据库灾难恢复二次确认 -->
    <div v-if="showRestoreModal" class="modal-backdrop" @click="showRestoreModal = false">
      <div class="cyber-modal" style="max-width: 520px; text-align: left;" @click.stop>
        <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 14px;">
          <h3 style="margin: 0; font-size: 16px; font-weight: 700; color: var(--text-primary); display: flex; align-items: center; gap: 8px;">
            <span style="color: #fbbf24;">⚠️</span> 数据库灾难恢复确认
          </h3>
          <button class="modal-close-btn" @click="showRestoreModal = false" title="关闭">✕</button>
        </div>

        <div style="padding: 12px; background: var(--badge-warn-bg); border: 1px solid var(--badge-warn-border); border-radius: 8px; font-size: 12px; color: var(--badge-warn-fg); margin-bottom: 14px; line-height: 1.5;">
          <strong>警告：您即将从以下快照还原整个系统数据库！</strong>
          <div class="font-mono" style="margin-top: 8px; font-weight: 600; color: var(--accent); padding: 7px 10px; background: var(--bg-surface); border: 1px solid var(--border-subtle); border-radius: 6px;">
            {{ restoreTargetFilename }}
          </div>
        </div>

        <div style="font-size: 12px; color: var(--text-secondary); line-height: 1.6; margin-bottom: 16px;">
          <p>• 还原后，所有用户配额、节点网络拓扑及系统配置都将<b>精确回滚到该快照生成的时间点</b>。</p>
          <p>• <b>安全防护：</b>系统会在执行覆盖前自动创建一份当前状态冷备 (<code>.pre_restore_safety_bak</code>)，并自动清理 WAL 碎片。</p>
          <p>• 确认要继续执行恢复操作吗？</p>
        </div>

        <div class="btn-group" style="justify-content: flex-end; gap: 10px;">
          <button class="btn-cyber-action" :disabled="restoring" @click="showRestoreModal = false">取消</button>
          <button class="btn-cyber-primary" style="background: linear-gradient(135deg, #dc2626 0%, #b91c1c 100%); border-color: #ef4444;" :disabled="restoring" @click="executeRestore">
            {{ restoring ? '🔄 正在恢复数据库并校验完整性...' : '⚠️ 确认立即恢复数据库' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted, onActivated } from 'vue'
import axios from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'

const props = defineProps({
  currentUser: { type: Object, required: true },
  adminPassword: { type: String, required: true }
})

const emit = defineEmits(['copy', 'reload-all'])

const settingsSubTab = ref('backup')

const settingsForm = reactive({
  smtp_host: '',
  smtp_port: '465',
  smtp_user: '',
  smtp_pass: '',
  has_smtp_pass: false,
  is_smtp_configured: false,
  smtp_sender: '',
  smtp_ssl: true,
  task_notify_enable: true,
  task_interval_hours: 12,
  task_traffic_threshold: 80,
  task_expire_days: 3,
  task_last_run: '',
  system_notice: '',
  reg_traffic_mb: 1024,
  reg_expire_days: 1,
  referral_enabled: true,
  referral_inviter_traffic_gb: 10,
  referral_inviter_days: 30,
  referral_invitee_traffic_gb: 5,
  referral_invitee_days: 30,
  referral_max_per_user: 50,
  // 数据库自动备份策略
  auto_backup_enabled: true,
  backup_interval_hours: 24,
  backup_max_count: 7,
  last_backup_time: ''
})

const notifyForm = reactive({ notify_type: 'email', serverchan_key: '' })

// 消息群发表单
const notifyPushForm = reactive({
  target: 'all',
  target_user: '',
  title: '',
  content: ''
})
const sendingPush = ref(false)

// 数据库备份相关
const loadingSettings = ref(true)
const backupList = ref([])
const loadingBackups = ref(true)
const backupsLoaded = ref(false)
const backupsLoadError = ref(false)
const creatingBackup = ref(false)
const uploadingBackup = ref(false)
const fileUploadRef = ref(null)
const showRestoreModal = ref(false)
const restoreTargetFilename = ref('')
const restoring = ref(false)

// 证书相关
const certInfo = ref({ status: 'none', is_self_signed: true, issuer: '', days_left: 0, cert_path: '', key_path: '' })
const regeneratingCert = ref(false)

// 缓存引擎（SQL Cache / Redis）相关
const loadingCache = ref(false)
const testingCache = ref(false)
const savingCache = ref(false)
const flushingCache = ref(false)
const cacheTestResult = reactive({ ok: false, text: '' })
const cacheState = reactive({
  db_dialect: 'sqlite',
  status: {
    configured: false,
    backend: 'sql_cache',
    redis_healthy: false,
    cooldown_remaining: 0,
    last_error: '',
    redis_lib_available: true,
    sql_cache_entries: 0,
    ping_ms: null,
    redis_version: '',
    used_memory_human: '',
    connected_clients: null,
    dbsize: null
  },
  config: {
    cache_mode: 'sql_cache',
    config_source: 'default',
    has_env_redis: false,
    redis_url_masked: '',
    using_custom_url: false,
    redis_host: '127.0.0.1',
    redis_port: 6379,
    redis_db: 0,
    has_redis_password: false,
    redis_key_prefix: 'xray_hub:',
    redis_timeout: 1.5,
    redis_cooldown_seconds: 30,
    hub_config_path: '/data/hub_config.json'
  }
})
const cacheForm = reactive({
  cache_mode: 'sql_cache',
  use_custom_url: false,
  redis_url: '',
  redis_host: '127.0.0.1',
  redis_port: 6379,
  redis_password: '',
  clear_redis_password: false,
  redis_db: 0,
  redis_key_prefix: 'xray_hub:',
  redis_timeout: 1.5,
  redis_cooldown_seconds: 30
})

const testEmailTo = ref('')
const testingEmail = ref(false)
const triggeringTask = ref(false)

// MCP / AI Agent 接入配置状态
const loadingMcp = ref(false)
const savingMcp = ref(false)
const rotatingMcpToken = ref(false)
const mcpFreshToken = ref('')
const mcpState = reactive({
  mcp_enabled: false,
  mcp_mode: 'readonly',
  mcp_allow_destructive: false,
  has_token: false,
  token_masked: '',
  mcp_endpoint_url: '',
  mcp_last_used_at: '尚未调用',
  protocol_version: '2025-03-26',
  tool_catalog: []
})
const mcpForm = reactive({
  mcp_enabled: false,
  mcp_mode: 'readonly',
  mcp_allow_destructive: false
})

const mcpEffectiveEndpoint = computed(() => {
  if (mcpState.mcp_endpoint_url) return mcpState.mcp_endpoint_url
  if (typeof window !== 'undefined' && window.location?.origin) {
    return `${window.location.origin}/api/mcp`
  }
  return 'https://your-panel-domain/api/mcp'
})

const mcpActiveToolCount = computed(() => {
  return (mcpState.tool_catalog || []).filter((t) => t.enabled).length
})

const mcpClientConfigJson = computed(() => {
  const tokenPlaceholder = mcpFreshToken.value || '<YOUR_MCP_BEARER_TOKEN>'
  return JSON.stringify(
    {
      mcpServers: {
        'xray-reality-hub': {
          url: mcpEffectiveEndpoint.value,
          headers: {
            Authorization: `Bearer ${tokenPlaceholder}`
          }
        }
      }
    },
    null,
    2
  )
})

const loadSettings = async () => {
  loadingSettings.value = true
  try {
    const res = await axios.get(`/api/admin/settings?admin_user=${encodeURIComponent(props.currentUser.username)}&admin_pwd=${encodeURIComponent(props.adminPassword)}`)
    if (res.data.code === 200) {
      const d = res.data.data
      settingsForm.smtp_host = d.smtp_host || ''
      settingsForm.smtp_port = d.smtp_port || '465'
      settingsForm.smtp_user = d.smtp_user || ''
      settingsForm.smtp_pass = ''
      settingsForm.has_smtp_pass = d.has_smtp_pass || false
      settingsForm.is_smtp_configured = d.is_smtp_configured || false
      settingsForm.smtp_sender = d.smtp_sender || ''
      settingsForm.smtp_ssl = d.smtp_ssl === 'true'
      settingsForm.task_notify_enable = d.task_notify_enable === 'true'
      settingsForm.task_interval_hours = Number(d.task_interval_hours) || 12
      settingsForm.task_traffic_threshold = Number(d.task_traffic_threshold) || 80
      settingsForm.task_expire_days = Number(d.task_expire_days) || 3
      settingsForm.task_last_run = d.task_last_run || '尚未执行'
      settingsForm.system_notice = d.system_notice || ''
      settingsForm.reg_traffic_mb = Number(d.reg_traffic_mb) || 1024
      settingsForm.reg_expire_days = Number(d.reg_expire_days) || 1
      settingsForm.referral_enabled = d.referral_enabled !== 'false'
      settingsForm.referral_inviter_traffic_gb = Number(d.referral_inviter_traffic_gb) || 10
      settingsForm.referral_inviter_days = Number(d.referral_inviter_days) || 30
      settingsForm.referral_invitee_traffic_gb = Number(d.referral_invitee_traffic_gb) || 5
      settingsForm.referral_invitee_days = Number(d.referral_invitee_days) || 30
      settingsForm.referral_max_per_user = Number(d.referral_max_per_user) || 50
      settingsForm.auto_backup_enabled = d.auto_backup_enabled !== 'false'
      settingsForm.backup_interval_hours = Number(d.backup_interval_hours) || 24
      settingsForm.backup_max_count = Number(d.backup_max_count) || 7
      settingsForm.last_backup_time = d.last_backup_time || settingsForm.last_backup_time || '尚未执行'
    }
  } catch (_) {}
  finally {
    loadingSettings.value = false
  }
}

onMounted(() => {
  notifyForm.notify_type = props.currentUser.notify_type || 'email'
  notifyForm.serverchan_key = props.currentUser.serverchan_key || ''

  // 并行加载配置、备份列表、证书、缓存与 MCP 状态，避免串联等待造成列表短暂误报为空
  Promise.all([
    loadSettings(),
    loadBackups(),
    loadCertInfo(),
    loadCacheStatus(true),
    loadMcpConfig(true)
  ])
})

onActivated(() => {
  if (backupsLoadError.value && !loadingBackups.value) {
    loadBackups()
  }
})

// 加载备份文件列表
const loadBackups = async () => {
  loadingBackups.value = true
  backupsLoadError.value = false
  try {
    const res = await axios.post('/api/admin/backup/list', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword
    })
    if (res.data.code === 200) {
      backupList.value = res.data.data.backups || []
      if (res.data.data.last_backup_time) {
        settingsForm.last_backup_time = res.data.data.last_backup_time
      }
    } else if (!backupsLoaded.value) {
      backupsLoadError.value = true
    }
  } catch (_) {
    if (!backupsLoaded.value) {
      backupsLoadError.value = true
    }
  } finally {
    loadingBackups.value = false
    backupsLoaded.value = true
  }
}

// 立即创建热备份
const handleCreateBackupNow = async () => {
  creatingBackup.value = true
  try {
    const res = await axios.post('/api/admin/backup/create', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      loadBackups()
    } else {
      ElMessage.error(res.data.msg)
    }
  } catch (err) {
    ElMessage.error(err?.response?.data?.msg || '备份失败')
  } finally {
    creatingBackup.value = false
  }
}

// 下载备份文件
const handleDownloadBackup = (filename) => {
  const url = `/api/admin/backup/download?filename=${encodeURIComponent(filename)}&admin_user=${encodeURIComponent(props.currentUser.username)}&admin_pwd=${encodeURIComponent(props.adminPassword)}`
  window.open(url, '_blank')
}

// 删除备份文件
const handleDeleteBackup = async (filename) => {
  try {
    await ElMessageBox.confirm(`确定要永久删除备份快照 [${filename}] 吗？此操作不可逆。`, '删除确认', {
      confirmButtonText: '确定删除',
      cancelButtonText: '取消',
      type: 'warning'
    })
    const res = await axios.post('/api/admin/backup/delete', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      filename
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      loadBackups()
    } else {
      ElMessage.error(res.data.msg)
    }
  } catch (_) {}
}

// 恢复备份确认
const openRestoreModal = (filename) => {
  restoreTargetFilename.value = filename
  showRestoreModal.value = true
}

const executeRestore = async () => {
  restoring.value = true
  try {
    const res = await axios.post('/api/admin/backup/restore', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      filename: restoreTargetFilename.value
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      showRestoreModal.value = false
      setTimeout(() => location.reload(), 1500)
    } else {
      ElMessage.error(res.data.msg)
    }
  } catch (err) {
    ElMessage.error(err?.response?.data?.msg || '恢复失败')
  } finally {
    restoring.value = false
  }
}

// 上传外部 .db / .json 快照文件
const handleUploadDbFile = async (e) => {
  const file = e.target.files?.[0]
  if (!file) return
  const lower = file.name.toLowerCase()
  if (!lower.endsWith('.db') && !lower.endsWith('.sqlite') && !lower.endsWith('.json')) {
    ElMessage.warning('仅支持上传 SQLite (.db/.sqlite) 或逻辑快照 (.json) 文件')
    return
  }

  const formData = new FormData()
  formData.append('admin_user', props.currentUser.username)
  formData.append('admin_pwd', props.adminPassword)
  formData.append('file', file)

  uploadingBackup.value = true
  try {
    const res = await axios.post('/api/admin/backup/upload', formData, {
      headers: { 'Content-Type': 'multipart/form-data' }
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      loadBackups()
    } else {
      ElMessage.error(res.data.msg)
    }
  } catch (err) {
    ElMessage.error(err?.response?.data?.msg || '上传失败')
  } finally {
    uploadingBackup.value = false
    e.target.value = ''
  }
}

// 重新生成自签证书
const handleRegenerateSelfSigned = async () => {
  regeneratingCert.value = true
  try {
    const res = await axios.post('/api/admin/cert/self_signed', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      loadCertInfo()
    } else {
      ElMessage.error(res.data.msg)
    }
  } catch (_) {
    ElMessage.error('重新生成自签证书失败')
  } finally {
    regeneratingCert.value = false
  }
}

// 加载证书状态
const loadCertInfo = async () => {
  try {
    const res = await axios.post('/api/admin/cert/info', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword
    })
    if (res.data.code === 200) {
      certInfo.value = res.data.data
    }
  } catch (_) {}
}

// 缓存引擎状态与配置同步
const applyCachePayload = (payload, syncForm = true) => {
  if (!payload) return
  if (payload.db_dialect) cacheState.db_dialect = payload.db_dialect
  if (payload.status) Object.assign(cacheState.status, payload.status)
  if (payload.config) {
    Object.assign(cacheState.config, payload.config)
    if (syncForm) {
      cacheForm.cache_mode = payload.config.cache_mode || 'sql_cache'
      cacheForm.use_custom_url = Boolean(payload.config.using_custom_url)
      cacheForm.redis_url = ''
      cacheForm.redis_host = payload.config.redis_host || '127.0.0.1'
      cacheForm.redis_port = Number(payload.config.redis_port) || 6379
      cacheForm.redis_password = ''
      cacheForm.clear_redis_password = false
      cacheForm.redis_db = Number(payload.config.redis_db) || 0
      cacheForm.redis_key_prefix = payload.config.redis_key_prefix || 'xray_hub:'
      cacheForm.redis_timeout = Number(payload.config.redis_timeout) || 1.5
      cacheForm.redis_cooldown_seconds = Number(payload.config.redis_cooldown_seconds) || 30
    }
  }
}

const loadCacheStatus = async (syncForm = false) => {
  loadingCache.value = true
  try {
    const res = await axios.post('/api/admin/cache/status', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword
    })
    if (res.data.code === 200) {
      applyCachePayload(res.data.data, syncForm)
    }
  } catch (_) {}
  finally {
    loadingCache.value = false
  }
}

const openCacheSubTab = () => {
  settingsSubTab.value = 'cache'
  cacheTestResult.text = ''
  loadCacheStatus(true)
}

const buildCacheRequestPayload = () => ({
  admin_user: props.currentUser.username,
  admin_pwd: props.adminPassword,
  cache_mode: cacheForm.cache_mode,
  redis_url: cacheForm.use_custom_url ? cacheForm.redis_url.trim() : '',
  use_saved_url: cacheForm.use_custom_url && !cacheForm.redis_url.trim() && Boolean(cacheState.config.using_custom_url),
  redis_host: cacheForm.use_custom_url ? '' : cacheForm.redis_host.trim(),
  redis_port: Number(cacheForm.redis_port) || 6379,
  redis_password: cacheForm.clear_redis_password ? '' : cacheForm.redis_password,
  clear_redis_password: Boolean(cacheForm.clear_redis_password),
  redis_db: Number(cacheForm.redis_db) || 0,
  redis_key_prefix: cacheForm.redis_key_prefix.trim() || 'xray_hub:',
  redis_timeout: Number(cacheForm.redis_timeout) || 1.5,
  redis_cooldown_seconds: Number(cacheForm.redis_cooldown_seconds) || 30
})

const handleTestRedis = async () => {
  testingCache.value = true
  cacheTestResult.text = ''
  try {
    const res = await axios.post('/api/admin/cache/test', buildCacheRequestPayload())
    cacheTestResult.ok = res.data.code === 200
    cacheTestResult.text = res.data.msg
    if (cacheTestResult.ok) ElMessage.success(res.data.msg)
    else ElMessage.error(res.data.msg)
  } catch (err) {
    cacheTestResult.ok = false
    cacheTestResult.text = err?.response?.data?.msg || 'Redis 连通性测试请求失败'
    ElMessage.error(cacheTestResult.text)
  } finally {
    testingCache.value = false
  }
}

const handleSaveCacheConfig = async () => {
  savingCache.value = true
  cacheTestResult.text = ''
  try {
    const res = await axios.post('/api/admin/cache/save', buildCacheRequestPayload())
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      applyCachePayload(res.data.data, true)
    } else {
      cacheTestResult.ok = false
      cacheTestResult.text = res.data.msg
      ElMessage.error(res.data.msg)
    }
  } catch (err) {
    const errMsg = err?.response?.data?.msg || '保存缓存引擎配置失败'
    cacheTestResult.ok = false
    cacheTestResult.text = errMsg
    ElMessage.error(errMsg)
  } finally {
    savingCache.value = false
  }
}

const handleFlushCache = async () => {
  flushingCache.value = true
  try {
    const res = await axios.post('/api/admin/cache/flush', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      applyCachePayload(res.data.data, false)
    } else {
      ElMessage.error(res.data.msg)
    }
  } catch (_) {
    ElMessage.error('清理缓存失败')
  } finally {
    flushingCache.value = false
  }
}

// MCP / AI Agent 配置读写与令牌轮换
const applyMcpPayload = (payload, syncForm = true) => {
  if (!payload) return
  mcpState.mcp_enabled = Boolean(payload.mcp_enabled)
  mcpState.mcp_mode = payload.mcp_mode || 'readonly'
  mcpState.mcp_allow_destructive = Boolean(payload.mcp_allow_destructive)
  mcpState.has_token = Boolean(payload.has_token)
  mcpState.token_masked = payload.token_masked || ''
  mcpState.mcp_endpoint_url = payload.mcp_endpoint_url || ''
  mcpState.mcp_last_used_at = payload.mcp_last_used_at || '尚未调用'
  mcpState.protocol_version = payload.protocol_version || '2025-03-26'
  mcpState.tool_catalog = Array.isArray(payload.tool_catalog) ? payload.tool_catalog : []
  if (payload.generated_token) {
    mcpFreshToken.value = payload.generated_token
  }
  if (syncForm) {
    mcpForm.mcp_enabled = mcpState.mcp_enabled
    mcpForm.mcp_mode = mcpState.mcp_mode
    mcpForm.mcp_allow_destructive = mcpState.mcp_allow_destructive
  }
}

const loadMcpConfig = async (syncForm = true) => {
  loadingMcp.value = true
  try {
    const res = await axios.post('/api/admin/mcp/config', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword
    })
    if (res.data.code === 200) {
      applyMcpPayload(res.data.data, syncForm)
    }
  } catch (_) {}
  finally {
    loadingMcp.value = false
  }
}

const openMcpSubTab = () => {
  settingsSubTab.value = 'mcp'
  loadMcpConfig(true)
}

const handleSaveMcpConfig = async () => {
  savingMcp.value = true
  try {
    const res = await axios.post('/api/admin/mcp/save', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      mcp_enabled: Boolean(mcpForm.mcp_enabled),
      mcp_mode: mcpForm.mcp_mode,
      mcp_allow_destructive: mcpForm.mcp_mode === 'readwrite' && Boolean(mcpForm.mcp_allow_destructive)
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      applyMcpPayload(res.data.data, true)
    } else {
      ElMessage.error(res.data.msg || '保存 MCP 配置失败')
    }
  } catch (err) {
    ElMessage.error(err?.response?.data?.msg || '保存 MCP 配置失败')
  } finally {
    savingMcp.value = false
  }
}

const handleRotateMcpToken = async () => {
  if (mcpState.has_token) {
    try {
      await ElMessageBox.confirm(
        '轮换后旧的 MCP 访问令牌将立即失效，已接入的 AI Agent 需要更新为新令牌。确定继续吗？',
        '轮换 MCP 访问令牌',
        { confirmButtonText: '确定轮换', cancelButtonText: '取消', type: 'warning' }
      )
    } catch (_) {
      return
    }
  }
  rotatingMcpToken.value = true
  try {
    const res = await axios.post('/api/admin/mcp/rotate_token', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      applyMcpPayload(res.data.data, false)
    } else {
      ElMessage.error(res.data.msg || '轮换令牌失败')
    }
  } catch (err) {
    ElMessage.error(err?.response?.data?.msg || '轮换令牌失败')
  } finally {
    rotatingMcpToken.value = false
  }
}

const copyMcpText = (text) => {
  emit('copy', text)
}

const sendUserPushNotification = async () => {
  if (!notifyPushForm.title || !notifyPushForm.content) {
    return ElMessage.warning('请输入通知标题与正文内容')
  }
  if (notifyPushForm.target === 'single' && !notifyPushForm.target_user.trim()) {
    return ElMessage.warning('请输入接收通知的目标用户名')
  }

  const confirmMsg = notifyPushForm.target === 'all'
    ? '⚠️ 确定要向全站所有正常活跃的用户群发广播此通知吗？'
    : `确定要向用户 [${notifyPushForm.target_user}] 单独发送此通知吗？`

  if (!confirm(confirmMsg)) return

  sendingPush.value = true
  try {
    const res = await axios.post('/api/admin/notify/send', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      ...notifyPushForm
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      notifyPushForm.title = ''
      notifyPushForm.content = ''
      if (notifyPushForm.target === 'single') {
        notifyPushForm.target_user = ''
      }
    } else {
      ElMessage.error(res.data.msg)
    }
  } catch (_) {
    ElMessage.error('通知发送请求失败')
  } finally {
    sendingPush.value = false
  }
}

const generatedReferralNotice = computed(() => {
  return `🎁【推荐好友注册双向奖励计划已开启】
邀请好友注册各享豪礼！好友通过您的专属邀请链接或邀请码注册激活成功：
• 邀请人奖励：立即获得 +${settingsForm.referral_inviter_traffic_gb} GB 高速流量，账户有效期延长 +${settingsForm.referral_inviter_days} 天！
• 新用户奖励：额外赠送 +${settingsForm.referral_invitee_traffic_gb} GB 新人礼包流量，账户有效期延长 +${settingsForm.referral_invitee_days} 天！
登录个人控制台即可获取您的专属推荐链接与邀请码，多邀多得！`
})

const publishReferralNotice = async () => {
  settingsForm.system_notice = generatedReferralNotice.value
  await saveAllSettings()
  ElMessage.success('推荐奖励方案已成功格式化并发布至全站系统公告！')
}

const saveAllSettings = async () => {
  try {
    const res = await axios.post('/api/admin/settings', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      ...settingsForm,
      smtp_ssl: settingsForm.smtp_ssl ? 'true' : 'false',
      task_notify_enable: settingsForm.task_notify_enable ? 'true' : 'false',
      auto_backup_enabled: settingsForm.auto_backup_enabled ? 'true' : 'false',
      referral_enabled: settingsForm.referral_enabled ? 'true' : 'false'
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      emit('reload-all')
    }
  } catch (_) {
    ElMessage.error('保存设置失败')
  }
}

const saveNotifySettings = async () => {
  try {
    const res = await axios.post('/api/user/notify_settings', {
      username: props.currentUser.username,
      notify_type: notifyForm.notify_type,
      serverchan_key: notifyForm.serverchan_key
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      emit('reload-all')
    }
  } catch (_) {
    ElMessage.error('保存失败')
  }
}

const testUserNotify = async () => {
  try {
    const res = await axios.post('/api/user/test_notify', { username: props.currentUser.username })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
    }
  } catch (_) {
    ElMessage.error('测试发送失败')
  }
}

const sendTestEmail = async () => {
  if (!testEmailTo.value) return ElMessage.warning('请输入测试收件邮箱')
  testingEmail.value = true
  try {
    const res = await axios.post('/api/admin/test_email', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword,
      test_to: testEmailTo.value
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
    }
  } catch (_) {
    ElMessage.error('发信异常')
  } finally {
    testingEmail.value = false
  }
}

const triggerManualTask = async () => {
  triggeringTask.value = true
  try {
    const res = await axios.post('/api/admin/tasks/trigger', {
      admin_user: props.currentUser.username,
      admin_pwd: props.adminPassword
    })
    if (res.data.code === 200) {
      ElMessage.success(res.data.msg)
      emit('reload-all')
    }
  } catch (_) {
    ElMessage.error('触发扫描任务失败')
  } finally {
    triggeringTask.value = false
  }
}
</script>

<style scoped>
.badge-count {
  margin-left: 6px;
  padding: 2px 8px;
  border-radius: 9999px;
  font-size: 10px;
  background: rgba(16, 185, 129, 0.2);
  color: #34d399;
  border: 1px solid rgba(16, 185, 129, 0.3);
  font-weight: 700;
}

.strategy-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 16px;
  margin: 16px 0;
}

@media (max-width: 900px) {
  .strategy-grid {
    grid-template-columns: 1fr;
  }
}

.strategy-box {
  padding: 14px;
  background: var(--bg-surface);
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
}

.strategy-box label {
  display: block;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
  margin-bottom: 8px;
}

.time-display {
  font-size: 14px;
  font-weight: 600;
  color: var(--accent);
  margin-bottom: 6px;
}

.backup-actions-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  padding-top: 14px;
  border-top: 1px solid var(--border-subtle);
}

.tag-badge {
  display: inline-block;
  padding: 2px 8px;
  border-radius: 4px;
  font-size: 11px;
  font-weight: 600;
}

.tag-blue {
  background: rgba(56, 189, 248, 0.15);
  color: #38bdf8;
  border: 1px solid rgba(56, 189, 248, 0.3);
}

.tag-purple {
  background: rgba(168, 85, 247, 0.15);
  color: #c084fc;
  border: 1px solid rgba(168, 85, 247, 0.3);
}

.tag-green {
  background: rgba(16, 185, 129, 0.15);
  color: #34d399;
  border: 1px solid rgba(16, 185, 129, 0.3);
}

.backup-tips-box {
  padding: 12px 14px;
  background: var(--bg-surface);
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
  font-size: 12px;
  color: var(--text-secondary);
  margin-top: 16px;
  line-height: 1.65;
}

.referral-quick-bar {
  padding: 10px 14px;
  background: var(--badge-purple-bg);
  border: 1px solid var(--badge-purple-border);
  border-radius: 10px;
  margin-bottom: 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.preview-box {
  padding: 16px;
  background: var(--bg-surface);
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
}

.preview-content {
  padding: 12px;
  background: var(--bg-code);
  border-radius: 8px;
  font-size: 12px;
  color: var(--text-secondary);
  line-height: 1.6;
  white-space: pre-wrap;
  border: 1px solid var(--border-subtle);
  margin: 10px 0;
}

.input-with-addon {
  display: flex;
  align-items: center;
  gap: 8px;
}

.input-with-addon .cyber-input {
  flex: 1;
}

.addon-text {
  font-size: 12px;
  color: #94a3b8;
  white-space: nowrap;
}

/* 历史备份表格操作按钮组 (彻底消除默认 3D 边框，统一直角圆角与质感) */
.backup-btn-group {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}

.btn-backup-action {
  appearance: none !important;
  -webkit-appearance: none !important;
  -moz-appearance: none !important;
  box-sizing: border-box !important;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  padding: 6px 13px;
  font-size: 12px;
  font-weight: 600;
  border-radius: 6px;
  cursor: pointer;
  white-space: nowrap;
  line-height: 1.2;
  transition: all 0.2s ease;
  outline: none;
  border-style: solid !important;
  border-width: 1px !important;
}

/* 1. 下载按钮：科技青蓝风格 */
.btn-backup-download {
  background: rgba(14, 165, 233, 0.15) !important;
  border-color: rgba(56, 189, 248, 0.45) !important;
  color: #38bdf8 !important;
}
.btn-backup-download:hover {
  background: rgba(14, 165, 233, 0.32) !important;
  border-color: #38bdf8 !important;
  color: #ffffff !important;
  box-shadow: 0 0 10px rgba(56, 189, 248, 0.3);
  transform: translateY(-1px);
}

/* 2. 一键恢复按钮：高亮极客蓝渐变风格 */
.btn-backup-restore {
  background: linear-gradient(135deg, #0284c7 0%, #2563eb 100%) !important;
  border-color: #38bdf8 !important;
  color: #ffffff !important;
  box-shadow: 0 0 8px rgba(56, 189, 248, 0.25);
}
.btn-backup-restore:hover {
  background: linear-gradient(135deg, #0369a1 0%, #1d4ed8 100%) !important;
  border-color: #7dd3fc !important;
  box-shadow: 0 0 12px rgba(56, 189, 248, 0.4);
  transform: translateY(-1px);
}

/* 3. 删除按钮：警示暗红质感风格 (告别土黄与 3D 凸起) */
.btn-backup-delete {
  background: rgba(239, 68, 68, 0.15) !important;
  border-color: rgba(239, 68, 68, 0.4) !important;
  color: #f87171 !important;
}
.btn-backup-delete:hover {
  background: rgba(239, 68, 68, 0.32) !important;
  border-color: #ef4444 !important;
  color: #ffffff !important;
  box-shadow: 0 0 10px rgba(239, 68, 68, 0.3);
  transform: translateY(-1px);
}

/* 缓存引擎（Redis / SQL Cache）面板样式 */
.badge-cache-redis {
  background: rgba(16, 185, 129, 0.22);
  color: #34d399;
  border-color: rgba(16, 185, 129, 0.4);
}
.badge-cache-sql {
  background: rgba(56, 189, 248, 0.18);
  color: #38bdf8;
  border-color: rgba(56, 189, 248, 0.35);
}
.badge-cache-warn {
  background: rgba(245, 158, 11, 0.22);
  color: #fbbf24;
  border-color: rgba(245, 158, 11, 0.45);
}

.cache-engine-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.cache-engine-card {
  display: block;
  padding: 14px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  cursor: pointer;
  transition: all 0.2s;
}
.cache-engine-card input[type='radio'] {
  display: none;
}
.cache-engine-card.selected {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.cache-engine-title {
  font-size: 13px;
  font-weight: 700;
  color: var(--text-primary);
  margin-bottom: 4px;
}
.cache-engine-desc {
  font-size: 11px;
  color: var(--text-secondary);
  line-height: 1.5;
}

.full-w {
  width: 100% !important;
  min-width: 0 !important;
  max-width: 100% !important;
}

.form-row-3 {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 12px;
}

.cache-action-bar {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 14px;
}

.cache-test-feedback {
  margin-top: 10px;
  padding: 8px 12px;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 600;
}
.cache-test-feedback.ok {
  background: rgba(16, 185, 129, 0.12);
  border: 1px solid rgba(16, 185, 129, 0.35);
  color: #34d399;
}
.cache-test-feedback.err {
  background: rgba(239, 68, 68, 0.12);
  border: 1px solid rgba(239, 68, 68, 0.35);
  color: #f87171;
}

.cache-degraded-box {
  background: rgba(245, 158, 11, 0.14);
  border: 1px solid rgba(245, 158, 11, 0.45);
  color: #fde68a;
}

.cache-metrics-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.cache-metric-item {
  padding: 10px 12px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
}
.cache-metric-label {
  font-size: 11px;
  color: var(--text-muted);
  margin-bottom: 4px;
}
.cache-metric-val {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
  word-break: break-all;
}

@media (max-width: 640px) {
  .cache-engine-grid,
  .form-row-3,
  .cache-metrics-grid {
    grid-template-columns: 1fr;
  }
}

/* MCP / AI Agent 管理样式 */
.badge-mcp-on {
  background: rgba(16, 185, 129, 0.22);
  color: #34d399;
  border-color: rgba(16, 185, 129, 0.4);
}
.badge-mcp-off {
  background: rgba(100, 116, 139, 0.22);
  color: #94a3b8;
  border-color: rgba(148, 163, 184, 0.35);
}
.tag-danger {
  background: rgba(239, 68, 68, 0.16);
  color: #f87171;
  border: 1px solid rgba(239, 68, 68, 0.38);
}
.mcp-danger-box {
  margin-top: 12px;
  padding: 10px 12px;
  border-radius: 8px;
  background: rgba(239, 68, 68, 0.08);
  border: 1px solid rgba(239, 68, 68, 0.3);
}
.mcp-token-box {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--bg-code);
  border: 1px solid var(--border-strong);
  flex-wrap: wrap;
}
.mcp-token-value {
  font-size: 12px;
  color: var(--accent);
  word-break: break-all;
  flex: 1;
  min-width: 180px;
}
.mcp-fresh-tip {
  margin-top: 8px;
  padding: 8px 10px;
  border-radius: 6px;
  font-size: 11.5px;
  color: var(--badge-warn-fg);
  background: var(--badge-warn-bg);
  border: 1px solid var(--badge-warn-border);
}
.mcp-code-pre {
  margin: 0;
  padding: 12px 14px;
  border-radius: 8px;
  background: var(--bg-code);
  border: 1px solid var(--border-subtle);
  color: var(--accent);
  font-size: 12px;
  line-height: 1.6;
  overflow-x: auto;
  white-space: pre;
}
.mcp-tool-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 360px;
  overflow-y: auto;
  padding-right: 4px;
}
.mcp-tool-row {
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
}
.mcp-tool-row.locked {
  opacity: 0.58;
}
.mcp-tool-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 4px;
}
.mcp-tool-name {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
}
.mcp-tool-state {
  font-size: 11px;
  color: #94a3b8;
  white-space: nowrap;
}
.mcp-tool-desc {
  font-size: 11.5px;
  color: #94a3b8;
  line-height: 1.45;
}
</style>