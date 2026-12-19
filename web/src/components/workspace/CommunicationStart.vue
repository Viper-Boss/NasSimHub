<script setup lang="ts">
defineProps<{
  title: string
  stats?: { label: string; value: number }[]
}>()
</script>

<template>
  <section class="communication-start">
    <div>
      <span class="start-icon"><slot name="icon" /></span>
      <h2>{{ title }}</h2>
      <dl v-if="stats?.length">
        <div v-for="item in stats" :key="item.label">
          <dt>{{ item.label }}</dt><dd>{{ item.value }}</dd>
        </div>
      </dl>
      <footer v-if="$slots.default"><slot /></footer>
    </div>
  </section>
</template>

<style scoped>
.communication-start {
  display: flex;
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  text-align: center;
  padding: 24px;
  background: radial-gradient(ellipse at 50% 38%, var(--accent-soft), transparent 55%), var(--background);
}
.communication-start > div { width: min(100%, 380px); margin: auto; }
.start-icon {
  display: inline-grid;
  width: 66px;
  height: 66px;
  place-items: center;
  color: var(--accent-strong);
  border-radius: 23px;
  background: var(--surface);
  box-shadow: 0 0 0 9px var(--accent-soft);
  border: 1px solid var(--accent-border);
}
h2 { margin: 26px 0 0; font-size: clamp(1rem, 1.6vw, 1.2rem); }
dl { display: flex; margin: 24px 0 0; }
dl div { display: flex; flex: 1; flex-direction: column-reverse; gap: 4px; }
dl div + div { border-inline-start: 1px solid var(--border); }
dt { font-size: .8rem; color: var(--muted); }
dd { margin: 0; font-size: 1.35rem; font-weight: 650; font-variant-numeric: tabular-nums; }
footer { display: flex; flex-wrap: wrap; justify-content: center; gap: 10px; margin-top: 24px; }
footer:empty { display: none; }
</style>
