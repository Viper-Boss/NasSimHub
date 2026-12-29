<script setup lang="ts">
import { useCommunicationLabels } from './workspace/communicationLabels'
import type { MessageThread } from '../api/types'
import type { LineTagLine } from '../utils/lineIdentity'
import { formatRelativeDate } from '../utils/format'
import CommunicationAvatar from './CommunicationAvatar.vue'
import LineTag from './LineTag.vue'
import ListItemAvatarStatus from './ListItemAvatarStatus.vue'
import ListItemStatusRail from './ListItemStatusRail.vue'
import { useI18n } from 'vue-i18n'
import { Star } from '@lucide/vue'
import { computed } from 'vue'
import { analyzeSms } from '../utils/smsInsight'

const copy = useCommunicationLabels()
const props = withDefaults(
  defineProps<{
    thread: MessageThread
    hasDraft?: boolean
    name: string
    peer: string
    showSender?: boolean
    avatar?: string
    contactBound?: boolean
    line: LineTagLine
    lineFallback?: string
    selected?: boolean
    showFavorite?: boolean
    favoriteInteractive?: boolean
  }>(),
  {
    avatar: '',
    contactBound: false,
    lineFallback: '',
    selected: false,
    showFavorite: true,
    favoriteInteractive: false
  }
)

const emit = defineEmits<{
  select: [threadKey: string]
  favorite: [thread: MessageThread]
}>()
const { t } = useI18n()
const insight = computed(() => analyzeSms(props.thread.last_type === 2 ? '' : props.thread.last_content || ''))
</script>

<template>
  <div
    class="list-item list-item--thread"
    :class="{
      'is-selected': selected
    }"
    role="button"
    tabindex="0"
    @click="emit('select', props.thread.key)"
    @keydown.enter.prevent="emit('select', props.thread.key)"
    @keydown.space.prevent="emit('select', props.thread.key)"
  >
    <ListItemAvatarStatus
      :unread-label="
        thread.unread_count > 0
          ? t('messages.unreadCount', { count: thread.unread_count })
          : thread.marked_unread
            ? t('messages.unread')
            : undefined
      "
    >
      <CommunicationAvatar
        channel="message"
        :name="name"
        :address="peer"
        :src="avatar"
        :contact-bound="contactBound"
      />
    </ListItemAvatarStatus>
    <span class="list-item__content">
      <span class="thread-label">
        <strong>{{ name }}</strong>
        <span v-if="insight.category !== 'normal'" class="homesim-sms-category" :title="t('homesim.localAnalysis')">
          {{ t('homesim.category.' + insight.category) }}
        </span>
      </span>
      <span v-if="showSender && name !== peer" class="thread-sender" dir="ltr">{{ thread.peer }}</span>
      <span class="message-thread-meta">
        <LineTag :line="line" :fallback="lineFallback" />
        <small><b v-if="hasDraft" class="draft-flag">{{ copy.draft }} · </b>{{ thread.last_content || peer }}</small>
      </span>
    </span>
    <ListItemStatusRail
      :date="formatRelativeDate(thread.last_timestamp)"
      :date-time="thread.last_timestamp"
    >
      <template #favorite>
        <button
          v-if="showFavorite && favoriteInteractive"
          class="message-thread-favorite"
          type="button"
          :class="{ 'is-active': thread.favorite }"
          :title="
            thread.favorite
              ? t('messages.unfavorite')
              : t('messages.favorite')
          "
          :aria-label="
            thread.favorite
              ? t('messages.unfavorite')
              : t('messages.favorite')
          "
          :aria-pressed="thread.favorite"
          @click.stop="emit('favorite', thread)"
        >
          <Star
            :size="15"
            :fill="thread.favorite ? 'currentColor' : 'none'"
            aria-hidden="true"
          />
        </button>
        <Star
          v-else-if="showFavorite && thread.favorite"
          class="message-thread-favorite-mark"
          :size="15"
          fill="currentColor"
          :aria-label="t('messages.favorite')"
        />
      </template>
    </ListItemStatusRail>
  </div>
</template>

<style scoped>
.thread-sender { font-size: .82rem; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.thread-label { display: flex; gap: 7px; align-items: center; min-width: 0; }
.thread-label strong { min-width: 0; white-space: nowrap; text-overflow: ellipsis; overflow: hidden; }
.thread-label .homesim-sms-category { flex: 0 0 auto; max-width: 42%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.message-thread-meta {
  display: flex;
  width: 100%;
  min-width: 0;
  align-items: center;
  gap: 6px;
  overflow: hidden;
}

.message-thread-meta small {
  min-width: 0;
  flex: 1 1 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.message-thread-favorite {
  display: inline-grid;
  width: 24px;
  height: 24px;
  place-items: center;
  color: var(--faint);
  background: transparent;
}

.message-thread-favorite:hover,
.message-thread-favorite.is-active,
.message-thread-favorite-mark {
  color: var(--favorite);
  background: transparent;
}

.message-thread-favorite-mark {
  flex: 0 0 auto;
}
</style>

<style scoped>
.draft-flag { color: var(--accent-strong); }
</style>
