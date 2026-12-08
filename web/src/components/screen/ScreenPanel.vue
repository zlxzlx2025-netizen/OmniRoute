<template>
  <section :class="['panel', { focused, dimmed }]" :aria-label="title">
    <header class="ph">
      <h2>{{ title }}</h2>
      <span v-if="hint" class="hint">{{ hint }}</span>
      <div class="tools"><slot name="tools" /></div>
    </header>
    <div class="pb"><slot /></div>
  </section>
</template>

<script setup lang="ts">
defineProps<{ title: string; hint?: string; focused?: boolean; dimmed?: boolean }>()
</script>

<style scoped>
.panel {
  position: relative;
  display: flex;
  flex-direction: column;
  min-height: 0;
  min-width: 0;
  background: linear-gradient(180deg, rgba(20, 48, 74, 0.55), rgba(16, 36, 56, 0.55));
  border: 1px solid var(--line);
  border-radius: var(--r-m);
  transition: opacity 0.5s, border-color 0.5s, box-shadow 0.5s;
}
.panel.focused {
  border-color: rgba(63, 208, 224, 0.75);
  box-shadow: 0 0 0 1px rgba(63, 208, 224, 0.25), 0 0 32px rgba(63, 208, 224, 0.18);
}
.panel.dimmed {
  opacity: 0.5;
}
.ph {
  display: flex;
  align-items: baseline;
  gap: 10px;
  padding: 12px 16px 6px;
}
h2 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  letter-spacing: 0.02em;
}
.hint {
  color: var(--text-3);
  font-size: 12.5px;
}
.tools {
  margin-left: auto;
  display: flex;
  gap: 6px;
  align-items: center;
}
.pb {
  flex: 1;
  min-height: 0;
  padding: 4px 16px 14px;
  position: relative;
  overflow: hidden;
}
</style>
