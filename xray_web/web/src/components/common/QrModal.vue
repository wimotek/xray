<template>
  <div v-if="visible" class="modal-backdrop" @click="$emit('close')">
    <div
      class="cyber-modal"
      style="max-width: 440px; padding: 0; overflow: hidden;"
      role="dialog"
      aria-modal="true"
      @click.stop
    >
      <div style="display: flex; align-items: center; justify-content: space-between; padding: 16px 20px; border-bottom: 1px solid var(--border-subtle); background: var(--bg-subtle);">
        <div style="display: flex; align-items: center; gap: 10px; min-width: 0;">
          <div style="width: 34px; height: 34px; border-radius: 8px; background: var(--accent-soft); color: var(--accent); display: flex; align-items: center; justify-content: center; flex-shrink: 0;">
            <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="7" height="7"/><rect x="14" y="3" width="7" height="7"/><rect x="14" y="14" width="7" height="7"/><rect x="3" y="14" width="7" height="7"/></svg>
          </div>
          <div style="min-width: 0;">
            <h3 style="margin: 0; font-size: 14px; font-weight: 600; color: var(--text-primary); white-space: nowrap; overflow: hidden; text-overflow: ellipsis;">
              {{ title }} · 连接凭证
            </h3>
            <p style="margin: 2px 0 0; font-size: 12px; color: var(--text-muted);">
              使用手机相机或兼容客户端扫码导入
            </p>
          </div>
        </div>
        <button type="button" class="icon-btn" style="width: 30px; height: 30px;" aria-label="关闭弹窗" @click="$emit('close')">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg>
        </button>
      </div>

      <div style="padding: 20px; display: flex; flex-direction: column; align-items: center; gap: 16px;">
        <div style="padding: 12px; background: #ffffff; border-radius: 12px; border: 1px solid #e2e8f0; box-shadow: 0 2px 8px rgba(15, 23, 42, 0.06);">
          <img
            :src="qrCodeImgUrl"
            :alt="title + ' 二维码'"
            style="width: 216px; height: 216px; display: block; border-radius: 6px;"
          />
        </div>

        <div style="width: 100%;">
          <div style="font-size: 11px; font-weight: 500; color: var(--text-muted); margin-bottom: 6px;">
            节点 URI / 订阅链接
          </div>
          <div class="code-display" style="max-height: 92px; overflow-y: auto; line-height: 1.55; user-select: all;">
            {{ link }}
          </div>
        </div>
      </div>

      <div style="padding: 14px 20px; border-top: 1px solid var(--border-subtle); background: var(--bg-subtle); display: flex; justify-content: flex-end; gap: 10px;">
        <button type="button" class="btn-cyber-action" @click="$emit('close')">关闭</button>
        <button type="button" class="btn-cyber-primary" @click="$emit('copy', link)">复制链接</button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted } from 'vue'

const props = defineProps({
  visible: { type: Boolean, default: false },
  title: { type: String, default: '' },
  link: { type: String, default: '' }
})

const emit = defineEmits(['close', 'copy'])

const qrCodeImgUrl = computed(() => {
  if (!props.link) return ''
  return '/api/qrcode?text=' + encodeURIComponent(props.link)
})

const onKeyDown = (e) => {
  if (props.visible && e.key === 'Escape') {
    emit('close')
  }
}

onMounted(() => window.addEventListener('keydown', onKeyDown))
onUnmounted(() => window.removeEventListener('keydown', onKeyDown))
</script>