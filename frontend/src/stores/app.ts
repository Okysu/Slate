import { defineStore } from 'pinia'
import { ref } from 'vue'
import { bridge, type PromptRequest, type ServiceEvent, type StatusResult } from '@/lib/bridge'

export const useAppStore = defineStore('app', () => {
  const language = ref('zh-CN')
  const languageMode = ref('auto')
  const messages = ref<Record<string, string>>({})
  const projectDir = ref('')
  const activeTab = ref<'onboarding' | 'dashboard' | 'release' | 'history' | 'check_host' | 'settings'>('onboarding')
  const status = ref<StatusResult>({ reachable_networks: [], targets: [] })
  const events = ref<ServiceEvent[]>([])
  const running = ref(false)
  const cancellable = ref(true)
  const activePrompt = ref<PromptRequest | null>(null)
  const lastError = ref('')

  // Plain-text placeholder substitution (never renders HTML; prevents XSS/injection).
  function t(key: string, params?: Record<string, string | number>): string {
    const tmpl = messages.value[key] ?? key
    if (!params) return tmpl
    return tmpl.replace(/\{([A-Za-z0-9_]+)\}/g, (m, name) =>
      params[name] !== undefined ? String(params[name]) : m,
    )
  }

  async function init() {
    const cat = await bridge.getLocaleCatalog()
    language.value = cat.language
    languageMode.value = cat.mode
    messages.value = cat.messages

    const dir = await bridge.getProjectDir()
    if (dir) {
      projectDir.value = dir
      activeTab.value = 'dashboard'
    }

    bridge.onEvent((ev) => {
      if (running.value) {
        events.value.push(ev)
      }
      if (ev.kind === 'step_start') {
        cancellable.value = ev.cancellable
      }
    })
    bridge.onPrompt((req) => {
      activePrompt.value = req
    })
  }

  async function switchLanguage(mode: string) {
    const cat = await bridge.setLanguage(mode)
    language.value = cat.language
    languageMode.value = cat.mode
    messages.value = cat.messages
  }

  async function pickProject() {
    const dir = await bridge.selectProjectDir()
    if (dir) {
      projectDir.value = dir
      activeTab.value = 'dashboard'
      await refreshStatus()
    }
  }

  async function refreshStatus(env = '') {
    lastError.value = ''
    try {
      const res = await bridge.getStatus(env)
      status.value = {
        reachable_networks: res?.reachable_networks ?? [],
        targets: res?.targets ?? [],
      }
    } catch (e: any) {
      lastError.value = e?.message ?? String(e)
    }
  }

  async function answerPrompt(approved: boolean, input = '') {
    activePrompt.value = null
    await bridge.respondPrompt(approved, input)
  }

  return {
    language,
    languageMode,
    messages,
    projectDir,
    activeTab,
    status,
    events,
    running,
    cancellable,
    activePrompt,
    lastError,
    t,
    init,
    switchLanguage,
    pickProject,
    refreshStatus,
    answerPrompt,
  }
})
