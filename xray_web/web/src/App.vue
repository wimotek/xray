<template>
  <div class="app-shell" :class="resolvedTheme === 'light' ? 'light-theme' : 'dark-theme'">
    <!-- 0. 初始化加载态 -->
    <div v-if="systemLoading" class="boot-loading-panel">
      <div class="brand-logo-box" style="width: 38px; height: 38px; border-radius: 10px;">
        <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>
      </div>
      <span>正在初始化控制台环境...</span>
    </div>

    <!-- 1. 首次运行安装向导（全屏居中画布） -->
    <template v-else-if="setupRequired">
      <header class="app-topbar">
        <div class="topbar-left">
          <div class="brand-link">
            <div class="brand-logo-box">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>
            </div>
            <div class="brand-text-wrap">
              <span class="brand-title">XrayPulse</span>
              <span class="brand-sub">初始化向导</span>
            </div>
          </div>
        </div>
        <div class="topbar-right">
          <button type="button" class="icon-btn" :title="themeTitle" :aria-label="themeTitle" @click="cycleTheme">
            <svg v-if="themeMode === 'system'" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3" width="20" height="14" rx="2"/><line x1="8" y1="21" x2="16" y2="21"/><line x1="12" y1="17" x2="12" y2="21"/></svg>
            <svg v-else-if="themeMode === 'light'" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="5"/><line x1="12" y1="1" x2="12" y2="3"/><line x1="12" y1="21" x2="12" y2="23"/><line x1="4.22" y1="4.22" x2="5.64" y2="5.64"/><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"/><line x1="1" y1="12" x2="3" y2="12"/><line x1="21" y1="12" x2="23" y2="12"/><line x1="4.22" y1="19.78" x2="5.64" y2="18.36"/><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"/></svg>
            <svg v-else width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>
          </button>
        </div>
      </header>
      <main class="user-workspace-main">
        <SetupWizard @completed="onSetupCompleted" />
      </main>
    </template>

    <!-- 2. 未登录：全屏分屏认证视图 -->
    <template v-else-if="!currentUser.username">
      <div style="position: fixed; top: 16px; right: 16px; z-index: 35;">
        <button type="button" class="icon-btn" :title="themeTitle" :aria-label="themeTitle" @click="cycleTheme">
          <svg v-if="themeMode === 'system'" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3" width="20" height="14" rx="2"/><line x1="8" y1="21" x2="16" y2="21"/><line x1="12" y1="17" x2="12" y2="21"/></svg>
          <svg v-else-if="themeMode === 'light'" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="5"/><line x1="12" y1="1" x2="12" y2="3"/><line x1="12" y1="21" x2="12" y2="23"/><line x1="4.22" y1="4.22" x2="5.64" y2="5.64"/><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"/><line x1="1" y1="12" x2="3" y2="12"/><line x1="21" y1="12" x2="23" y2="12"/><line x1="4.22" y1="19.78" x2="5.64" y2="18.36"/><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"/></svg>
          <svg v-else width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>
        </button>
      </div>
      <AuthView
        :systemNotice="systemNotice"
        :isPureAdmin="isPureAdmin"
        :initialCaptcha="prefetchedCaptcha"
        @login-success="onLoginSuccess"
      />
    </template>

    <!-- 3. 普通用户端：顶部导航 + 响应式宽幅工作区 -->
    <template v-else-if="currentUser.role === 'user'">
      <header class="app-topbar">
        <div class="topbar-left">
          <button
            type="button"
            class="btn-logout-icon"
            title="退出登录"
            aria-label="退出登录"
            @click="logout"
          >
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" y1="12" x2="9" y2="12"/></svg>
          </button>
          <div class="brand-link">
            <div class="brand-logo-box">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>
            </div>
            <div class="brand-text-wrap">
              <span class="brand-title">XrayPulse</span>
              <span class="brand-sub">用户中心</span>
            </div>
          </div>
        </div>

        <div class="topbar-right">
          <span class="role-badge user">USER</span>
          <span class="user-name-hide-sm" style="font-size: 13px; font-weight: 600; color: var(--text-primary);">{{ currentUser.username }}</span>
          <button type="button" class="icon-btn" :title="themeTitle" :aria-label="themeTitle" @click="cycleTheme">
            <svg v-if="themeMode === 'system'" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3" width="20" height="14" rx="2"/><line x1="8" y1="21" x2="16" y2="21"/><line x1="12" y1="17" x2="12" y2="21"/></svg>
            <svg v-else-if="themeMode === 'light'" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="5"/><line x1="12" y1="1" x2="12" y2="3"/><line x1="12" y1="21" x2="12" y2="23"/><line x1="4.22" y1="4.22" x2="5.64" y2="5.64"/><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"/><line x1="1" y1="12" x2="3" y2="12"/><line x1="21" y1="12" x2="23" y2="12"/><line x1="4.22" y1="19.78" x2="5.64" y2="18.36"/><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"/></svg>
            <svg v-else width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>
          </button>
          <button type="button" class="btn-logout" @click="logout">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" y1="12" x2="9" y2="12"/></svg>
            <span>退出</span>
          </button>
        </div>
      </header>

      <main class="user-workspace-main">
        <UserDashboard
          :currentUser="currentUser"
          :userToken="userToken"
          :userPassword="adminPassword"
          @copy="copyText"
          @open-qr="openQrModalFromChild"
          @refresh-user="refreshUserInfo"
          @logout="logout"
        />
      </main>
    </template>

    <!-- 4. 管理员端：全屏侧边栏 + 顶部面包屑 + 流体主画布 -->
    <div v-else-if="currentUser.role === 'admin'" class="admin-shell">
      <div v-if="mobileMenuOpen" class="sidebar-backdrop" @click="mobileMenuOpen = false"></div>

      <aside class="app-sidebar" :class="{ open: mobileMenuOpen }">
        <div class="sidebar-brand">
          <div class="sidebar-brand-left">
            <button
              type="button"
              class="btn-logout-icon"
              title="退出登录"
              aria-label="退出登录"
              @click="logout"
            >
              <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" y1="12" x2="9" y2="12"/></svg>
            </button>
            <div class="brand-link">
              <div class="brand-logo-box">
                <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>
              </div>
              <div class="brand-text-wrap">
                <span class="brand-title">XrayPulse</span>
                <span class="brand-sub">集群管理控制台</span>
              </div>
            </div>
          </div>
          <button
            type="button"
            class="icon-btn mobile-menu-btn"
            aria-label="关闭导航"
            @click="mobileMenuOpen = false"
          >
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg>
          </button>
        </div>

        <nav class="sidebar-nav" aria-label="主导航">
          <div class="sidebar-section-label">核心控制台</div>

          <button
            type="button"
            class="sidebar-item"
            :class="{ active: activeTab === 'nodes' }"
            @click="selectAdminTab('nodes')"
          >
            <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="2" width="20" height="8" rx="2"/><rect x="2" y="14" width="20" height="8" rx="2"/><line x1="6" y1="6" x2="6.01" y2="6"/><line x1="6" y1="18" x2="6.01" y2="18"/></svg>
            <span>远程节点集群</span>
            <span class="sidebar-count">{{ !adminDataLoaded && adminDataLoading && adminNodes.length === 0 ? '...' : adminNodes.length }}</span>
          </button>

          <button
            type="button"
            class="sidebar-item"
            :class="{ active: activeTab === 'users' }"
            @click="selectAdminTab('users')"
          >
            <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/></svg>
            <span>用户生命周期</span>
            <span class="sidebar-count">{{ !adminDataLoaded && adminDataLoading && adminUsers.length === 0 ? '...' : adminUsers.length }}</span>
          </button>

          <button
            type="button"
            class="sidebar-item"
            :class="{ active: activeTab === 'cards' }"
            @click="selectAdminTab('cards')"
          >
            <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="1" y="4" width="22" height="16" rx="2"/><line x1="1" y1="10" x2="23" y2="10"/></svg>
            <span>卡密与发卡中心</span>
            <span class="sidebar-count">{{ !adminDataLoaded && adminDataLoading && adminCards.length === 0 ? '...' : adminCards.length }}</span>
          </button>

          <button
            type="button"
            class="sidebar-item"
            :class="{ active: activeTab === 'audit' }"
            @click="selectAdminTab('audit')"
          >
            <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><circle cx="11.5" cy="14.5" r="2.5"/><line x1="13.25" y1="16.25" x2="15.5" y2="18.5"/></svg>
            <span>审计中心</span>
          </button>

          <div class="sidebar-group">
            <button
              type="button"
              class="sidebar-item"
              :class="{ active: activeTab === 'settings' }"
              :aria-expanded="settingsMenuOpen"
              @click="toggleSettingsMenu"
            >
              <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>
              <span>系统运维</span>
              <svg
                class="sidebar-chevron"
                :class="{ open: settingsMenuOpen }"
                width="14"
                height="14"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <polyline points="6 9 12 15 18 9"/>
              </svg>
            </button>

            <div v-show="settingsMenuOpen" class="sidebar-subnav">
              <button
                v-for="item in settingsSubNavItems"
                :key="item.id"
                type="button"
                class="sidebar-subitem"
                :class="{ active: activeTab === 'settings' && settingsSubTab === item.id }"
                @click="selectSettingsSubTab(item.id)"
              >
                <span class="sidebar-subitem-left">{{ item.label }}</span>
              </button>
            </div>
          </div>
        </nav>

        <div class="sidebar-footer">
          <div class="sidebar-avatar">{{ (currentUser.username || 'A').slice(0, 1).toUpperCase() }}</div>
          <div class="sidebar-user-meta">
            <div class="sidebar-user-name">{{ currentUser.username }}</div>
            <div class="sidebar-user-role">系统管理员</div>
          </div>
          <button type="button" class="icon-btn" title="退出登录" aria-label="退出登录" @click="logout">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" y1="12" x2="9" y2="12"/></svg>
          </button>
        </div>
      </aside>

      <div class="admin-main-column">
        <header class="app-topbar">
          <div class="topbar-left">
            <button
              type="button"
              class="btn-logout-icon mobile-menu-btn"
              title="退出登录"
              aria-label="退出登录"
              @click="logout"
            >
              <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" y1="12" x2="9" y2="12"/></svg>
            </button>
            <button
              type="button"
              class="icon-btn mobile-menu-btn"
              aria-label="打开导航"
              @click="mobileMenuOpen = true"
            >
              <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="3" y1="6" x2="21" y2="6"/><line x1="3" y1="12" x2="21" y2="12"/><line x1="3" y1="18" x2="21" y2="18"/></svg>
            </button>
            <div class="topbar-breadcrumb">
              <span class="topbar-crumb-muted">控制台</span>
              <span class="topbar-crumb-muted">/</span>
              <template v-if="activeTab === 'settings'">
                <span class="topbar-crumb-muted">系统运维</span>
                <span class="topbar-crumb-muted">/</span>
                <span class="topbar-crumb-current">{{ activeSettingsSubMeta.label }}</span>
              </template>
              <span v-else class="topbar-crumb-current">{{ activeTabTitle }}</span>
            </div>
          </div>

          <div class="topbar-right">
            <button type="button" class="btn-cyber-refresh" :disabled="adminDataLoading" @click="reloadAllAdminData">
              <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="23 4 23 10 17 10"/><polyline points="1 20 1 14 7 14"/><path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15"/></svg>
              <span class="user-name-hide-sm">{{ adminDataLoading ? '同步中...' : '刷新数据' }}</span>
            </button>
            <button type="button" class="icon-btn" :title="themeTitle" :aria-label="themeTitle" @click="cycleTheme">
              <svg v-if="themeMode === 'system'" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3" width="20" height="14" rx="2"/><line x1="8" y1="21" x2="16" y2="21"/><line x1="12" y1="17" x2="12" y2="21"/></svg>
              <svg v-else-if="themeMode === 'light'" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="5"/><line x1="12" y1="1" x2="12" y2="3"/><line x1="12" y1="21" x2="12" y2="23"/><line x1="4.22" y1="4.22" x2="5.64" y2="5.64"/><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"/><line x1="1" y1="12" x2="3" y2="12"/><line x1="21" y1="12" x2="23" y2="12"/><line x1="4.22" y1="19.78" x2="5.64" y2="18.36"/><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"/></svg>
              <svg v-else width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>
            </button>
          </div>
        </header>

        <main class="admin-content-area">
          <div class="admin-page-header">
            <div>
              <h1 class="admin-page-title">{{ activeTabTitle }}</h1>
              <p class="admin-page-desc">{{ activeTabDesc }}</p>
            </div>
          </div>

          <div v-if="adminDataLoading && !adminDataLoaded && adminUsers.length === 0" class="admin-sync-hint">
            正在同步全站用户、节点与卡密数据...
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
              :activeSubTab="settingsSubTab"
              @copy="copyText"
              @open-qr="openQrModalFromChild"
              @reload-all="reloadAllAdminData"
            />
          </keep-alive>
        </main>
      </div>
    </div>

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
  render: () => h('div', { class: 'boot-loading-panel' }, '正在加载功能模块...')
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
const AdminAuditCenter = lazyView(() => import('./components/admin/AdminAuditCenter.vue'))
const AdminSettings = lazyView(() => import('./components/admin/AdminSettings.vue'))

const setupRequired = ref(false)
const systemLoading = ref(true)
const adminDataLoading = ref(false)
const adminDataLoaded = ref(false)
const isPureAdmin = ref(false)
const systemNotice = ref('')
const prefetchedCaptcha = ref(null)
const ADMIN_TAB_STORAGE_KEY = 'xray_admin_active_tab'
const ADMIN_SUBTAB_STORAGE_KEY = 'xray_admin_settings_subtab'
const VALID_ADMIN_TABS = new Set(['nodes', 'users', 'cards', 'audit', 'settings'])
const VALID_SETTINGS_SUBTABS = new Set(['backup', 'system', 'referral', 'notify', 'cache', 'cert', 'mcp'])

const getSavedTab = () => {
  try {
    const saved = sessionStorage.getItem(ADMIN_TAB_STORAGE_KEY)
    if (saved && VALID_ADMIN_TABS.has(saved)) return saved
  } catch (_) {}
  return 'nodes'
}

const getSavedSettingsSubTab = () => {
  try {
    const saved = sessionStorage.getItem(ADMIN_SUBTAB_STORAGE_KEY)
    if (saved && VALID_SETTINGS_SUBTABS.has(saved)) return saved
  } catch (_) {}
  return 'backup'
}

const activeTab = ref(getSavedTab())
const settingsSubTab = ref(getSavedSettingsSubTab())
const settingsMenuOpen = ref(activeTab.value === 'settings')
const mobileMenuOpen = ref(false)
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

const settingsSubNavItems = [
  { id: 'backup', label: '备份与恢复', title: '数据库热备份与灾难恢复', desc: 'SQLite WAL 无锁热备与 MySQL 逻辑快照导入导出、定时轮替清理' },
  { id: 'system', label: '系统公告', title: '系统公告与新用户配额', desc: '配置登录页实时运行通告与新注册用户默认赠送流量与有效天数' },
  { id: 'referral', label: '推荐返利', title: '新用户注册推荐奖励', desc: '双向邀请流量与时长激励配置，支持防刷次数上限与一键同步公告' },
  { id: 'notify', label: '消息推送', title: '发信服务与通知推送中枢', desc: '全站与定向用户消息投递、SMTP 发信参数、定时巡检与每月重置' },
  { id: 'cache', label: '缓存引擎', title: '缓存引擎 (Redis / SQL)', desc: 'SQL Cache 与 Redis 加速模式热切换，实时探针延迟、版本、内存与连接状态' },
  { id: 'cert', label: 'HTTPS 证书', title: 'HTTPS 证书与安全凭据', desc: '检查运行期 TLS/HTTPS 证书状态、外部权威证书挂载与自签名重建' },
  { id: 'mcp', label: 'MCP / AI Agent', title: 'MCP / AI Agent 接入中枢', desc: '管理 Streamable HTTP 接入开关、读写权限边界与独立 Bearer 访问令牌' }
]

const activeTabMeta = {
  nodes: {
    title: '远程节点集群',
    desc: '多节点 Ed25519 公钥监管、实时心跳测活、SNI/Hy2 策略与 Docker 接入部署'
  },
  users: {
    title: '用户生命周期管理',
    desc: '配额与到期治理、重置 UUID 与登录密码、查看用户专属订阅与连接凭证'
  },
  cards: {
    title: '卡密与发卡中心',
    desc: '批量制卡、规格预览、按日期导出库存、清理已核销记录与 API 自动发卡对接'
  },
  audit: {
    title: '全局审计中心',
    desc: '跨用户登录记录、流量结算、卡密充值、安全变动与节点集群事件统一审计（普通用户严格按账号权限隔离）'
  },
  settings: {
    title: '系统运维',
    desc: '双引擎热备份与恢复、前台系统公告、推荐返利、SMTP 通知、缓存引擎与 HTTPS 凭据'
  }
}

const activeSettingsSubMeta = computed(() =>
  settingsSubNavItems.find((item) => item.id === settingsSubTab.value) || settingsSubNavItems[0]
)

const activeTabTitle = computed(() => {
  if (activeTab.value === 'settings') return activeSettingsSubMeta.value.title
  return activeTabMeta[activeTab.value]?.title || '控制台'
})
const activeTabDesc = computed(() => {
  if (activeTab.value === 'settings') return activeSettingsSubMeta.value.desc
  return activeTabMeta[activeTab.value]?.desc || ''
})

const persistAdminNav = (tab, subTab) => {
  try {
    sessionStorage.setItem(ADMIN_TAB_STORAGE_KEY, tab)
    if (subTab) sessionStorage.setItem(ADMIN_SUBTAB_STORAGE_KEY, subTab)
  } catch (_) {}
}

const selectAdminTab = (tab) => {
  activeTab.value = tab
  persistAdminNav(tab, settingsSubTab.value)
  mobileMenuOpen.value = false
}

const toggleSettingsMenu = () => {
  if (activeTab.value !== 'settings') {
    activeTab.value = 'settings'
    settingsMenuOpen.value = true
    persistAdminNav('settings', settingsSubTab.value)
  } else {
    settingsMenuOpen.value = !settingsMenuOpen.value
  }
}

const selectSettingsSubTab = (subId) => {
  activeTab.value = 'settings'
  settingsSubTab.value = subId
  settingsMenuOpen.value = true
  persistAdminNav('settings', subId)
  mobileMenuOpen.value = false
}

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
  if (activeTab.value === 'audit') return AdminAuditCenter
  return AdminSettings
})

const onLoginSuccess = ({ user, password, userToken: tok }) => {
  Object.assign(currentUser, user)
  userToken.value = tok || ''
  if (user?.role === 'admin') {
    adminPassword.value = password
    localStorage.setItem('xray_auth_session', JSON.stringify({ user, password, user_token: userToken.value }))
  } else {
    adminPassword.value = userToken.value ? '' : (password || '')
    localStorage.setItem('xray_auth_session', JSON.stringify({
      user,
      user_token: userToken.value,
      ...(userToken.value ? {} : { password })
    }))
  }

  if (currentUser.role === 'admin') {
    loadAdminData()
  }
}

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