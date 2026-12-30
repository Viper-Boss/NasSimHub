<script setup lang="ts">
import ApplicationUpdateBar from './components/ApplicationUpdateBar.vue'
import { defineAsyncComponent } from 'vue'
import { answerConfirmation, confirmationState } from './state/confirmation'
import FeedbackHost from './components/FeedbackHost.vue'

// The confirmation UI is only needed for an explicit request. A missing
// chunk after an update must leave the requested operation unapproved.
const ConfirmationDialog = defineAsyncComponent({
  loader: () => import('./components/ConfirmationDialog.vue'),
  onError(_error, _retry, fail) {
    answerConfirmation(false)
    fail()
  }
})
</script>

<template>
  <RouterView v-slot="{ Component, route }">
    <Transition name="application-surface">
      <component
        :is="Component"
        :key="route.name === 'login' ? 'login' : 'application'"
      />
    </Transition>
  </RouterView>
  <ApplicationUpdateBar />
  <template v-if="confirmationState.request">
    <ConfirmationDialog />
  </template>
  <FeedbackHost />
</template>
