import { readFileSync } from 'node:fs'
import { defineConfig, loadEnv } from 'vite'
import vue from '@vitejs/plugin-vue'
import { lucideDirectImports } from './scripts/lucide-direct-imports.mjs'

function repositoryVersion(): string {
  return `v${readFileSync(new URL('../VERSION', import.meta.url), 'utf8').trim()}`
}

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '')
  const apiProxyTarget = env.VITE_API_PROXY_TARGET || 'http://127.0.0.1:8080'
  const applicationVersion =
    process.env.VITE_MODEMDECK_BUILD_ID?.trim() ||
    env.VITE_MODEMDECK_BUILD_ID?.trim() ||
    repositoryVersion()

  return {
    plugins: [
      lucideDirectImports(),
      vue(),
      {
        name: 'modemdeck-build-identity',
        generateBundle() {
          this.emitFile({
            type: 'asset',
            fileName: 'modemdeck-build.json',
            source: `${JSON.stringify({ version: applicationVersion })}\n`
          })
        }
      }
    ],
    define: {
      // All components use the composition API. Omit the legacy runtime.
      __VUE_I18N_LEGACY_API__: 'false',
      'import.meta.env.VITE_MODEMDECK_BUILD_ID': JSON.stringify(applicationVersion)
    },
    optimizeDeps: {
      // Direct icon imports are discovered as lazy views open. Keeping those
      // imports outside the optimizer avoids reloads during route transitions.
      exclude: ['@lucide/vue']
    },
    build: {
      cssCodeSplit: true,
      // The console's CSP allows fonts from its own origin only, never data: URLs.
      assetsInlineLimit: (file: string) => (file.endsWith('.woff2') ? false : undefined),
      rolldownOptions: {
        output: {
          strictExecutionOrder: true,
          codeSplitting: {
            groups: [
              {
                name: 'vue-vendor',
                test: /node_modules[\\/](?:vue|@vue|vue-router|vue-i18n|@intlify)[\\/]/,
                priority: 30
              },
              {
                name: 'phone-vendor',
                test: /node_modules[\\/]libphonenumber-js[\\/]/,
                priority: 20
              },
              {
                name: 'icons',
                test: /node_modules[\\/]@lucide[\\/]vue[\\/]/,
                // Only the icons the startup shell itself draws. Icons used
                // only by lazily loaded views stay in those views' chunks --
                // which works only because scripts/lucide-direct-imports.mjs
                // keeps the re-export-everything barrel out of the graph.
                tags: ['$initial'],
                priority: 10
              },
              {
                // Every other icon, in one chunk that the first lazily loaded
                // view fetches, rather than one tiny file per shared icon.
                name: 'icons-lazy',
                test: /node_modules[\\/]@lucide[\\/]vue[\\/]/,
                priority: 9
              },
              {
                // Browser preferences have no dependency on gateway state.
                name: 'browser-preferences',
                test: /src[\\/]state[\\/](?:companion|hubLayout)\.ts$/,
                priority: 8
              },
              {
                // Call media recovery state stays separate from the main shell chunk.
                name: 'call-media',
                test: /src[\\/]state[\\/]callMedia\.ts$/,
                priority: 7
              },
              {
                name: 'app-shell',
                test: /web[\\/]src[\\/]/,
                tags: ['$initial'],
                priority: 5
              }
            ]
          }
        }
      }
    },
    server: {
      https: false,
      host: env.VITE_DEV_HOST || '127.0.0.1',
      port: 5173,
      strictPort: false,
      proxy: env.VITE_MODEMDECK_FIXTURE === '1' ? undefined : {
        '/api': {
          target: apiProxyTarget,
          changeOrigin: true,
          timeout: 120000,
          proxyTimeout: 120000
        }
      }
    }
  }
})
