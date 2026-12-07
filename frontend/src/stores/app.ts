import { defineStore } from 'pinia'
import { ref } from 'vue'
import { bridge, type PromptRequest, type ServiceEvent, type StatusResult } from '@/lib/bridge'

export const useAppStore = defineStore('app', () => {
  const language = ref('zh-CN')
  const languageMode = ref('auto')
  const messages = ref<Record<string, string>>({})
  const projectDir = ref('')
  const openProjects = ref<string[]>([])
  const doctorReport = ref<any>(null)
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

  async function applyWorkspace(ws: { active_project?: string; open_projects?: string[] } | null) {
    openProjects.value = ws?.open_projects ?? []
    projectDir.value = ws?.active_project ?? ''
    doctorReport.value = await bridge.doctor()
    if (projectDir.value) {
      if (activeTab.value === 'onboarding') {
        activeTab.value = 'dashboard'
      }
      await refreshStatus()
    } else {
      status.value = { reachable_networks: [], targets: [] }
      activeTab.value = 'onboarding'
    }
  }

  async function init() {
    const cat = await bridge.getLocaleCatalog()
    language.value = cat.language
    languageMode.value = cat.mode
    messages.value = cat.messages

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

    const ws = await bridge.getWorkspaceState()
    await applyWorkspace(ws)
  }

  async function switchLanguage(mode: string) {
    const cat = await bridge.setLanguage(mode)
    language.value = cat.language
    languageMode.value = cat.mode
    messages.value = cat.messages
  }

  async function pickProject() {
    const ws = await bridge.selectProjectDir()
    await applyWorkspace(ws)
  }

  async function switchProject(dir: string) {
    if (dir === projectDir.value) return
    const ws = await bridge.switchProjectTab(dir)
    await applyWorkspace(ws)
  }

  async function closeProject(dir: string) {
    const ws = await bridge.closeProjectTab(dir)
    await applyWorkspace(ws)
  }

  async function refreshDoctor() {
    doctorReport.value = await bridge.doctor()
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
    openProjects,
    doctorReport,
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
    switchProject,
    closeProject,
    refreshStatus,
    refreshDoctor,
    answerPrompt,
  }
})
