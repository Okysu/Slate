// Typed bridge to Wails v2 Go bindings (`window.go.main.App`).
// Falls back cleanly to a browser mock when running standalone in Vite dev / Playwright.

export interface WorkspaceState {
  active_project: string
  open_projects: string[]
}

export interface LocaleCatalog {
  language: string
  mode: string
  messages: Record<string, string>
}

export interface TargetStatus {
  env: string
  target: string
  network?: string
  group?: string
  reachability: 'reachable' | 'unreachable' | 'auth_failed'
  current: string
  stale: boolean
  cached_at?: string
  last_publisher?: string
  last_time?: string
  drift?: string[]
  auth_error?: string
}

export interface StatusResult {
  reachable_networks: string[]
  targets: TargetStatus[]
}

export interface TagSummary {
  name: string
  sha: string
  subject: string
  date: string
}

export interface PromptRequest {
  kind: string
  title: string
  message: string
  details?: string[]
  require_env_name?: string
  danger: boolean
}

export interface ServiceEvent {
  timestamp: string
  kind: string
  target?: string
  network?: string
  step?: string
  cancellable: boolean
  message?: string
  payload?: any
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: Record<string, (...args: any[]) => Promise<any>>
      }
    }
    runtime?: {
      EventsOn: (name: string, cb: (...data: any[]) => void) => () => void
    }
  }
}

function appBinding() {
  return window.go?.main?.App
}

export const bridge = {
  async getLocaleCatalog(): Promise<LocaleCatalog> {
    const app = appBinding()
    if (app) return app.GetLocaleCatalog()
    return {
      language: 'zh-CN',
      mode: 'auto',
      messages: {
        'ui.nav.dashboard': '仪表盘',
        'ui.nav.release': '发布',
        'ui.nav.history': '历史与回滚',
        'ui.nav.check_host': '主机检查',
        'ui.nav.settings': '设置与诊断',
        'ui.dashboard.title': '仪表盘',
        'ui.dashboard.reachable_networks': '当前可达网络',
        'ui.dashboard.stale_badge': '非实时',
        'ui.dashboard.auth_failed_badge': '认证失败',
        'ui.dashboard.unreachable_badge': '未连接（当前网络不可达）',
        'ui.dashboard.redeploy_hint': '连接 {network} 网络后可补发',
        'ui.settings.title': '设置与诊断',
        'ui.settings.language_label': '界面语言',
        'ui.settings.language_auto': '跟随系统',
        'ui.settings.language_zh': '简体中文',
        'ui.settings.language_en': 'English',
        'ui.settings.clear_cache': '清除本地状态缓存',
        'ui.onboarding.title': '欢迎使用 Git Slate',
        'ui.onboarding.select_language': '选择语言',
        'ui.onboarding.check_env': '检测 Git / SSH 与署名',
        'ui.onboarding.select_repo': '选择项目目录',
      },
    }
  },
  async setLanguage(mode: string): Promise<LocaleCatalog> {
    const app = appBinding()
    if (app) return app.SetLanguage(mode)
    const isEn = mode === 'en'
    return {
      language: isEn ? 'en' : 'zh-CN',
      mode,
      messages: isEn
        ? {
            'ui.nav.dashboard': 'Dashboard',
            'ui.nav.release': 'Release',
            'ui.nav.history': 'History & Rollback',
            'ui.nav.check_host': 'Host Check',
            'ui.nav.settings': 'Settings & Doctor',
            'ui.dashboard.title': 'Dashboard',
            'ui.dashboard.reachable_networks': 'Reachable Networks',
            'ui.dashboard.stale_badge': 'Stale',
            'ui.dashboard.auth_failed_badge': 'Auth Failed',
            'ui.dashboard.unreachable_badge': 'Disconnected (Network Unreachable)',
            'ui.dashboard.redeploy_hint': 'Connect to {network} to deploy',
            'ui.settings.title': 'Settings & Doctor',
            'ui.settings.language_label': 'Language',
            'ui.settings.language_auto': 'Follow System',
            'ui.settings.language_zh': '简体中文',
            'ui.settings.language_en': 'English',
            'ui.settings.clear_cache': 'Clear Local Status Cache',
            'ui.onboarding.title': 'Welcome to Git Slate',
            'ui.onboarding.select_language': 'Choose Language',
            'ui.onboarding.check_env': 'Check Git / SSH & Identity',
            'ui.onboarding.select_repo': 'Select Project Folder',
          }
        : (await bridge.getLocaleCatalog()).messages,
    }
  },
  async selectProjectDir(): Promise<WorkspaceState> {
    const app = appBinding()
    if (app) return app.SelectProjectDir()
    return { active_project: '/demo/robot-app', open_projects: ['/demo/robot-app'] }
  },
  async getWorkspaceState(): Promise<WorkspaceState> {
    const app = appBinding()
    if (app) return app.GetWorkspaceState()
    return { active_project: '', open_projects: [] }
  },
  async switchProjectTab(dir: string): Promise<WorkspaceState> {
    const app = appBinding()
    if (app) return app.SwitchProjectTab(dir)
    return { active_project: dir, open_projects: [dir] }
  },
  async closeProjectTab(dir: string): Promise<WorkspaceState> {
    const app = appBinding()
    if (app) return app.CloseProjectTab(dir)
    return { active_project: '', open_projects: [] }
  },
  async getStatus(env = ''): Promise<StatusResult> {
    const app = appBinding()
    if (app) return app.GetStatus(env)
    return { reachable_networks: [], targets: [] }
  },
  async listTags(limit = 30): Promise<TagSummary[]> {
    const app = appBinding()
    if (app) return app.ListTags(limit)
    return []
  },
  async startRelease(req: Record<string, any>): Promise<any> {
    const app = appBinding()
    if (app) return app.StartRelease(req)
    return null
  },
  async cancelActiveTask(): Promise<void> {
    const app = appBinding()
    if (app) return app.CancelActiveTask()
  },
  async respondPrompt(approved: boolean, input = ''): Promise<void> {
    const app = appBinding()
    if (app) return app.RespondPrompt(approved, input)
  },
  async getLog(env: string, target: string): Promise<any[]> {
    const app = appBinding()
    if (app) return app.GetLog(env, target)
    return []
  },
  async rollback(req: { env: string; target: string; release_tag: string; yes: boolean }): Promise<void> {
    const app = appBinding()
    if (app) return app.Rollback(req)
  },
  async checkHost(env: string, target: string): Promise<any> {
    const app = appBinding()
    if (app) return app.CheckHost(env, target)
    return { target, findings: [], skipped: [], rotation_warning: false }
  },
  async doctor(): Promise<any> {
    const app = appBinding()
    if (app) return app.Doctor()
    return { version: { version: '0.1.0-dev', commit: 'dev' }, checks: [] }
  },
  async initConfig(force = false): Promise<string> {
    const app = appBinding()
    if (app) return app.InitConfig(force)
    return '/demo/robot-app/git-slate.toml'
  },
  async clearStatusCache(): Promise<void> {
    const app = appBinding()
    if (app) return app.ClearStatusCache()
  },
  onEvent(cb: (ev: ServiceEvent) => void): () => void {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn('slate:event', cb)
    }
    return () => {}
  },
  onPrompt(cb: (req: PromptRequest) => void): () => void {
    if (window.runtime?.EventsOn) {
      return window.runtime.EventsOn('slate:prompt', cb)
    }
    return () => {}
  },
}
