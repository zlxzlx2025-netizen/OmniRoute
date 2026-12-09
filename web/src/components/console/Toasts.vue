<template>
  <div class="toasts" aria-live="polite">
    <div v-for="t in toasts" :key="t.id" :class="['toast', t.kind]">{{ t.text }}</div>
  </div>
</template>

<script setup lang="ts">
import { toasts } from '../../lib/toast'
</script>

<style scoped>
.toasts {
  position: fixed;
  right: 24px;
  bottom: 24px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  z-index: 100;
}
.toast {
  max-width: 420px;
  padding: 10px 14px;
  border-radius: 10px;
  font-size: 13.5px;
  color: #fff;
  background: #14213d;
  box-shadow: 0 8px 24px rgba(20, 33, 61, 0.22);
  animation: in 0.2s ease-out;
}
.toast.ok {
  background: #0f7a55;
}
.toast.bad {
  background: #b4282d;
}
@keyframes in {
  from {
    transform: translateY(8px);
    opacity: 0;
  }
}
</style>
