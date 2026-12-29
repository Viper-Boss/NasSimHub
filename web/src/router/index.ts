import { createRouter, createWebHistory } from 'vue-router'
import { routeSection, workspacePath } from '../components/settings/settingsNavigation'
import AppShell from '../components/AppShell.vue'
import { ensureSession, sessionState } from '../state/session'
import {
  messageComposeContextFromReference,
  messageThreadKeyFromReference
} from './messageRoute'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/login',
      name: 'login',
      component: () => import('../views/LoginView.vue')
    },
    {
      path: '/',
      component: AppShell,
      children: [
        {
          path: '',
          name: 'dashboard',
          component: () => import('../views/DashboardView.vue'),
          meta: { communication: true }
        },
        {
          path: 'contacts/:contactId?',
          name: 'contacts',
          component: () => import('../views/ContactsView.vue'),
          meta: { communication: true }
        },
        {
          path: 'messages/:threadRef?',
          name: 'messages',
          component: () => import('../views/MessagesView.vue'),
          meta: { communication: true }
        },
        {
          path: 'calls',
          name: 'calls',
          component: () => import('../views/CallsView.vue'),
          meta: { communication: true }
        },
        {
          path: 'recordings',
          name: 'recordings',
          component: () => import('../views/RecordingsView.vue'),
          meta: { communication: true }
        },
        {
          path: 'assistant',
          name: 'assistant',
          component: () => import('../views/AssistantView.vue'),
          meta: { communication: true }
        },
        {
          path: 'center/:tab?',
          name: 'center',
          component: () => import('../views/HubCenter.vue')
        },
        {
          path: 'traffic',
          name: 'traffic',
          component: () => import('../views/TrafficView.vue')
        },
        {
          path: 'sim-nodes',
          name: 'sim-nodes',
          redirect: to => ({ name: 'settings', params: { section: 'node-pairing' }, query: to.query, hash: to.hash })
        },
        {
          path: 'nmobile',
          name: 'nmobile',
          component: () => import('../views/NMobileChatView.vue')
        },
        {
          path: 'links',
          redirect: { name: 'dashboard' }
        },
        {
          path: 'devices',
          name: 'device-home',
          component: () => import('../views/SettingsView.vue')
        },
        { path: 'network', redirect: { name: 'traffic' } },
        { path: 'communication', redirect: { name: 'messages' } },
        {
          path: 'settings/:section?',
          name: 'settings',
          alias: ['devices/:section?', 'network/:section?', 'communication/:section?'],
          component: () => import('../views/SettingsView.vue')
        }
      ]
    },
    { path: '/:pathMatch(.*)*', redirect: '/' }
  ]
})

router.beforeEach(async to => {
  if (to.name === 'settings' && ['telegram', 'bark', 'sms-forward'].includes(String(to.params.section))) {
    return { name: 'settings', params: { section: 'forwarding' }, query: to.query.from === 'messages' ? { from: 'messages' } : {}, replace: true }
  }
  if (to.name === 'settings') {
    const section = routeSection(to)
    const canonical = workspacePath(section)
    if (canonical && to.path !== canonical) return { path: canonical, query: to.query, hash: to.hash, replace: true }
    if (!canonical && !to.path.startsWith('/settings')) return { name: 'settings', replace: true }
  }
  if (to.name === 'messages') {
    const threadReference = to.params.threadRef
    const hasCompose = Object.prototype.hasOwnProperty.call(
      to.query,
      'compose'
    )
    const invalidThread =
      typeof threadReference === 'string' &&
      !messageThreadKeyFromReference(threadReference)
    const invalidCompose =
      hasCompose && !messageComposeContextFromReference(to.query.compose)
    if (invalidThread || invalidCompose) {
      const query = { ...to.query }
      if (invalidCompose) delete query.compose
      return { name: 'messages', query, replace: true }
    }
  }

  if (
    to.name === 'dashboard' &&
    typeof to.query.item === 'string' &&
    to.query.item.startsWith('message:') &&
    !messageThreadKeyFromReference(to.query.item.slice('message:'.length))
  ) {
    const query = { ...to.query }
    delete query.item
    return { name: 'dashboard', query, replace: true }
  }

  const authenticated = await ensureSession()

  if (to.name === 'login') {
    return authenticated ? { name: 'dashboard' } : true
  }
  if (!authenticated) {
    return {
      name: 'login',
      query: { redirect: to.fullPath }
    }
  }
  // These pages are backed only by administrator routes; a member would see
  // nothing but refusals.
  if (
    (to.name === 'nmobile' || (to.name === 'settings' && to.params.section === 'node-pairing')) &&
    sessionState.role !== 'admin'
  ) {
    return { name: 'dashboard', replace: true }
  }
  return true
})

export default router
