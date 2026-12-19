<script setup lang="ts">
withDefaults(
  defineProps<{
    hasSelection?: boolean
    batchSelecting?: boolean
    embedded?: boolean
    listClass?: string
  }>(),
  {
    hasSelection: false,
    batchSelecting: false,
    embedded: false,
    listClass: ''
  }
)
</script>

<template>
  <section
    class="workspace workspace-master-detail"
    :class="{
      'has-selection': hasSelection,
      'is-batch-selecting': batchSelecting,
      'is-embedded': embedded
    }"
  >
    <slot v-if="!embedded" name="before-list" />
    <aside v-if="!embedded" class="list-pane" :class="listClass">
      <slot name="list" />
    </aside>
    <slot name="detail" />
  </section>
</template>

<style scoped>
/* Keep the activity dashboard and its embedded detail views independent. */
.workspace-master-detail:not(.dashboard-workspace, .is-embedded) {
  --inbox-width: clamp(330px, 28vw, 404px);
  background: var(--background);
}
.workspace-master-detail:not(.dashboard-workspace, .is-embedded) > .list-pane {
  border-radius: 0 !important;
}
.workspace-master-detail:not(.dashboard-workspace, .is-embedded) > :deep(.detail-pane) {
  border-radius: 0 !important;
}
.workspace-master-detail:not(.dashboard-workspace) :deep(.pane-create-button span) { color: inherit; }
.workspace-master-detail:not(.dashboard-workspace) :deep(.list-item) { padding-block: 10px; min-height: 74px; }
.workspace-master-detail:not(.dashboard-workspace) :deep(.list-item__content strong) { font-size: .94rem; }
.workspace-master-detail:not(.dashboard-workspace) :deep(.list-item__content small) { font-size: .82rem; }
@media (min-width: 861px) {
  .workspace-master-detail:not(.dashboard-workspace, .is-embedded) { grid-template-columns: var(--inbox-width) minmax(0, 1fr); }
  .workspace-master-detail:not(.dashboard-workspace) :deep(.workspace-list-header) { min-height: 60px; flex-basis: 60px; padding-inline: 14px; }
  .workspace-master-detail:not(.dashboard-workspace) :deep(.workspace-list-header h1) { font-size: 1.1rem; }
}
@media (max-height: 480px) {
  .workspace-master-detail:not(.dashboard-workspace) > .list-pane { overflow-y: auto; }
  .workspace-master-detail:not(.dashboard-workspace) > .list-pane :deep(.item-list) { flex: 1 0 auto; overflow: visible; }
}
@media (max-width: 860px) {
  .workspace-master-detail:is(.messages-workspace, .contacts-workspace) > .list-pane :deep(.item-list) { padding-bottom: 68px; }
}
</style>
