import { ref } from 'vue'

export const panel = ref<'search' | 'notices' | ''>('')
export const noticesLabel = (locale:string) => locale.startsWith('zh') ? '通知中心' : 'Notifications'
