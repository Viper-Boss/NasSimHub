import { reactive } from 'vue'
import type { CallSession } from '../api/types'

export type Stage = 'idle' | 'creating' | 'waiting' | 'invited' | 'connecting' | 'accepted' | 'expired' | 'failed'
export const handoff = reactive({
  id: '', stage: 'idle' as Stage, code: '', expiresAt: 0
})

// Keep polling and negotiation in the on-demand transfer panel. Once a
// ticket is requested the call runtime still reconciles it while minimized.
export const handoffRuntime: { reconcile?: (session: CallSession | null) => boolean } = {}
