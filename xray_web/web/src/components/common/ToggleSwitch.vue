<template>
  <button
    type="button"
    role="switch"
    :aria-checked="Boolean(modelValue)"
    :aria-label="label"
    :disabled="disabled"
    class="ui-toggle"
    :class="{ checked: Boolean(modelValue), disabled: Boolean(disabled) }"
    @click="toggle"
  >
    <span class="ui-toggle-thumb"></span>
  </button>
</template>

<script setup>
const props = defineProps({
  modelValue: { type: Boolean, default: false },
  disabled: { type: Boolean, default: false },
  label: { type: String, default: '切换开关' }
})

const emit = defineEmits(['update:modelValue', 'change'])

const toggle = () => {
  if (props.disabled) return
  const next = !props.modelValue
  emit('update:modelValue', next)
  emit('change', next)
}
</script>
