<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  AlertTriangle,
  CheckCircle2,
  Folder,
  FolderOpen,
  History,
  LayoutDashboard,
  Plus,
  RefreshCw,
  Rocket,
  Server,
  Settings,
  ShieldAlert,
  ShieldCheck,
  Terminal,
  Wifi,
  WifiOff,
  X,
} from 'lucide-vue-next'
import { useAppStore } from '@/stores/app'
import { bridge, type TagSummary } from '@/lib/bridge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Separator } from '@/components/ui/separator'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbList,
  BreadcrumbPage,
} from '@/components/ui/breadcrumb'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
} from '@/components/ui/sidebar'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

const store = useAppStore()

const releaseEnv = ref('prod')
const releaseTag = ref('')
const tags = ref<TagSummary[]>([])
const onlyPending = ref(false)
const breakLock = ref(false)

const selectedTarget = ref('')
const historyRows = ref<any[]>([])
const auditReport = ref<any>(null)
const promptEnvInput = ref('')

function baseName(p: string): string {
  const norm = p.replace(/\\/g, '/').replace(/\/+$/, '')
  const parts = norm.split('/')
  return parts[parts.length - 1] || p
}

const navItems = computed(() => [
  { id: 'dashboard' as const, label: store.t('ui.nav.dashboard'), icon: LayoutDashboard },
  { id: 'release' as const, label: store.t('ui.nav.release'), icon: Rocket },
  { id: 'history' as const, label: store.t('ui.nav.history'), icon: History },
  { id: 'check_host' as const, label: store.t('ui.nav.check_host'), icon: ShieldCheck },
  { id: 'settings' as const, label: store.t('ui.nav.settings'), icon: Settings },
])

const activePageTitle = computed(() => {
  if (store.activeTab === 'onboarding') return store.t('ui.onboarding.title')
  const found = navItems.value.find((n) => n.id === store.activeTab)
  return found ? found.label : 'Git Slate'
})

const targetNames = computed(() => store.status.targets.map((t) => t.target))

const kpi = computed(() => {
  let reachable = 0
  let unreachable = 0
  let authFailed = 0
  for (const t of store.status.targets) {
    if (t.reachability === 'reachable') reachable++
    else if (t.reachability === 'auth_failed') authFailed++
    else unreachable++
  }
  return {
    reachable,
    unreachable,
    authFailed,
    networks: store.status.reachable_networks.length,
  }
})

const groupedTargets = computed(() => {
  const map: Record<string, typeof store.status.targets> = {}
  for (const item of store.status.targets) {
    const net = item.network || 'default'
    if (!map[net]) map[net] = []
    map[net].push(item)
  }
  return map
})

const promptCanApprove = computed(() => {
  const p = store.activePrompt
  if (!p) return false
  if (p.require_env_name) {
    return promptEnvInput.value.trim() === p.require_env_name
  }
  return true
})

function statusBadgeClass(status: string): string {
  switch (status.toLowerCase()) {
    case 'ok':
    case 'reachable':
    case 'success':
      return 'border-emerald-500/30 bg-emerald-500/15 text-emerald-700 hover:bg-emerald-500/20'
    case 'warn':
    case 'medium':
    case 'failed-before-switch':
    case 'failed-after-switch-rolled-back':
      return 'border-amber-500/30 bg-amber-500/15 text-amber-700 hover:bg-amber-500/20'
    case 'high':
      return 'border-orange-500/30 bg-orange-500/15 text-orange-700 hover:bg-orange-500/20'
    case 'info':
      return 'border-sky-500/30 bg-sky-500/15 text-sky-700 hover:bg-sky-500/20'
    case 'unreachable':
      return 'border-border bg-muted text-muted-foreground'
    default:
      return ''
  }
}

function isErrorStatus(status: string): boolean {
  const s = status.toLowerCase()
  return s === 'error' || s === 'critical' || s === 'auth_failed' || s === 'rollback-failed'
}

function formatEventLine(ev: { kind: string; target?: string; message?: string; payload?: any }): string {
  if (ev.message) return ev.message
  const p = ev.payload
  if (!p) return ''
  if (ev.kind === 'probe_result') {
    const st = p.status === 'reachable' ? store.t('status.reachable') : p.status === 'auth_failed' ? store.t('status.auth_failed') : store.t('status.unreachable')
    return `${st}${p.reason ? ' — ' + p.reason : ''}`
  }
  if (ev.kind === 'target_done') {
    return `${p.outcome ?? ''}${p.detail ? ' — ' + p.detail : ''}`
  }
  if (ev.kind === 'summary') {
    if (Array.isArray(p.skipped_unreachable) && p.skipped_unreachable.length > 0) {
      return `skipped: ${p.skipped_unreachable.join(', ')}`
    }
    return `exit_code=${p.exit_code ?? 0}`
  }
  return JSON.stringify(p)
}

onMounted(async () => {
  await store.init()
})

async function navigateTo(tab: 'dashboard' | 'release' | 'history' | 'check_host' | 'settings') {
  store.lastError = ''
  store.activeTab = tab
  if (tab === 'dashboard') {
    if (store.projectDir) await store.refreshStatus()
  } else if (tab === 'release') {
    if (store.projectDir) {
      try {
        tags.value = (await bridge.listTags(30)) ?? []
      } catch {
        tags.value = []
      }
      if (tags.value.length > 0 && !releaseTag.value) {
        releaseTag.value = tags.value[0].name
      }
    }
  } else if (tab === 'history' || tab === 'check_host') {
    if (!selectedTarget.value && targetNames.value.length > 0) {
      selectedTarget.value = targetNames.value[0]
    }
  } else if (tab === 'settings') {
    await runDoctor()
  }
}

async function runRelease() {
  if (!releaseEnv.value || !releaseTag.value) return
  store.events = []
  store.running = true
  store.cancellable = true
  store.lastError = ''
  try {
    await bridge.startRelease({
      Env: releaseEnv.value,
      Tag: releaseTag.value,
      OnlyPending: onlyPending.value,
      BreakLock: breakLock.value,
      Yes: false,
    })
    await store.refreshStatus()
  } catch (e: any) {
    store.lastError = e?.message ?? String(e)
  } finally {
    store.running = false
    store.cancellable = true
  }
}

async function loadHistory() {
  if (!selectedTarget.value) return
  store.lastError = ''
  try {
    historyRows.value = await bridge.getLog('', selectedTarget.value)
  } catch (e: any) {
    store.lastError = e?.message ?? String(e)
  }
}

async function triggerRollback(tag: string) {
  if (!selectedTarget.value) return
  store.lastError = ''
  try {
    await bridge.rollback({ env: '', target: selectedTarget.value, release_tag: tag, yes: false })
    await loadHistory()
    await store.refreshStatus()
  } catch (e: any) {
    store.lastError = e?.message ?? String(e)
  }
}

async function runCheckHost() {
  if (!selectedTarget.value) return
  store.lastError = ''
  try {
    auditReport.value = await bridge.checkHost('', selectedTarget.value)
  } catch (e: any) {
    store.lastError = e?.message ?? String(e)
  }
}

async function runDoctor() {
  await store.refreshDoctor()
}

async function confirmPrompt(approved: boolean) {
  const inp = promptEnvInput.value
  promptEnvInput.value = ''
  await store.answerPrompt(approved, inp)
}
</script>

<template>
  <SidebarProvider class="h-screen overflow-hidden">
    <!-- Official shadcn-vue Inset Sidebar AppShell -->
    <Sidebar variant="inset" collapsible="icon">
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton size="lg" @click="store.pickProject">
              <img src="/icon.svg" alt="Git Slate" class="h-8 w-8 rounded-lg object-cover shadow-sm" />
              <div class="grid flex-1 text-left text-sm leading-tight">
                <span class="truncate font-semibold">Git Slate</span>
                <span class="truncate text-xs text-muted-foreground">
                  {{ store.projectDir || store.t('ui.onboarding.select_repo') }}
                </span>
              </div>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>

      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupLabel>Git Slate</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              <SidebarMenuItem v-for="item in navItems" :key="item.id">
                <SidebarMenuButton
                  :is-active="store.activeTab === item.id"
                  :tooltip="item.label"
                  @click="navigateTo(item.id)"
                >
                  <component :is="item.icon" />
                  <span>{{ item.label }}</span>
                </SidebarMenuButton>
              </SidebarMenuItem>
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>

      <SidebarFooter>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton :tooltip="store.t('ui.onboarding.select_repo')" @click="store.pickProject">
              <FolderOpen />
              <span>{{ store.t('ui.onboarding.select_repo') }}</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>

    <!-- Elevated Main Canvas -->
    <SidebarInset class="flex min-h-0 flex-1 flex-col overflow-hidden">
      <!-- Browser-Style Multi-Project Tab Strip -->
      <div class="flex h-10 shrink-0 items-end gap-1 border-b bg-muted/40 px-3 pt-1.5">
        <div
          v-for="dir in store.openProjects"
          :key="dir"
          :title="dir"
          class="group flex max-w-[200px] cursor-pointer items-center gap-1.5 rounded-t-md border border-b-0 px-3 py-1.5 text-xs transition-colors"
          :class="
            dir === store.projectDir
              ? 'bg-background font-medium text-foreground shadow-sm'
              : 'border-transparent bg-transparent text-muted-foreground hover:bg-muted/70 hover:text-foreground'
          "
          @click="store.switchProject(dir)"
        >
          <Folder class="h-3.5 w-3.5 shrink-0 text-sky-600" />
          <span class="truncate">{{ baseName(dir) }}</span>
          <button
            type="button"
            class="ml-1 rounded p-0.5 opacity-60 hover:bg-muted hover:opacity-100"
            @click.stop="store.closeProject(dir)"
          >
            <X class="h-3 w-3" />
          </button>
        </div>
        <Button
          variant="ghost"
          size="icon"
          class="mb-1 h-7 w-7 shrink-0 text-muted-foreground hover:text-foreground"
          :title="store.t('ui.onboarding.select_repo')"
          @click="store.pickProject"
        >
          <Plus class="h-4 w-4" />
        </Button>
      </div>

      <header class="flex h-12 shrink-0 items-center justify-between gap-2 border-b px-5">
        <div class="flex items-center gap-2">
          <SidebarTrigger class="-ml-1" />
          <Separator orientation="vertical" class="mr-2 h-4" />
          <Breadcrumb>
            <BreadcrumbList>
              <BreadcrumbItem>
                <BreadcrumbPage class="font-medium">{{ activePageTitle }}</BreadcrumbPage>
              </BreadcrumbItem>
            </BreadcrumbList>
          </Breadcrumb>
        </div>
        <div class="flex items-center gap-2">
          <Badge v-for="net in store.status.reachable_networks" :key="net" variant="secondary" class="gap-1">
            <Wifi class="h-3 w-3 text-emerald-600" />{{ net }}
          </Badge>
          <Button v-if="store.activeTab === 'dashboard' && store.projectDir" variant="outline" size="sm" class="gap-1.5" @click="store.refreshStatus()">
            <RefreshCw class="h-3.5 w-3.5" />
            {{ store.t('ui.common.refresh') }}
          </Button>
        </div>
      </header>

      <ScrollArea class="min-h-0 flex-1">
        <main class="mx-auto max-w-6xl space-y-6 p-6">
          <Alert v-if="store.lastError" variant="destructive">
            <AlertTriangle class="h-4 w-4" />
            <AlertTitle>{{ store.t('ui.common.error_title') }}</AlertTitle>
            <AlertDescription class="whitespace-pre-wrap">{{ store.lastError }}</AlertDescription>
          </Alert>

          <!-- 1. Onboarding -->
          <section v-if="store.activeTab === 'onboarding'" class="mx-auto max-w-2xl space-y-6 py-4">
            <div class="flex items-center gap-3.5">
              <img src="/icon.svg" alt="Git Slate" class="h-12 w-12 rounded-xl object-cover shadow" />
              <div>
                <h1 class="text-2xl font-bold tracking-tight">{{ store.t('ui.onboarding.title') }}</h1>
                <p class="text-sm text-muted-foreground">{{ store.t('ui.common.empty_project_desc') }}</p>
              </div>
            </div>
            <Card>
              <CardHeader>
                <CardTitle class="text-base">1. {{ store.t('ui.onboarding.select_language') }}</CardTitle>
                <CardDescription>{{ store.t('ui.settings.language_desc') }}</CardDescription>
              </CardHeader>
              <CardContent class="flex flex-wrap gap-2">
                <Button :variant="store.languageMode === 'auto' ? 'default' : 'outline'" size="sm" @click="store.switchLanguage('auto')">
                  {{ store.t('ui.settings.language_auto') }}
                </Button>
                <Button :variant="store.languageMode === 'zh-CN' ? 'default' : 'outline'" size="sm" @click="store.switchLanguage('zh-CN')">
                  {{ store.t('ui.settings.language_zh') }}
                </Button>
                <Button :variant="store.languageMode === 'en' ? 'default' : 'outline'" size="sm" @click="store.switchLanguage('en')">
                  {{ store.t('ui.settings.language_en') }}
                </Button>
              </CardContent>
            </Card>
            <Card>
              <CardHeader>
                <CardTitle class="text-base">2. {{ store.t('ui.onboarding.check_env') }}</CardTitle>
              </CardHeader>
              <CardContent class="divide-y text-sm">
                <div v-for="c in store.doctorReport?.checks || []" :key="c.name" class="flex items-center justify-between py-2.5 first:pt-0 last:pb-0">
                  <div>
                    <div class="font-medium">{{ c.name }}</div>
                    <div class="text-xs text-muted-foreground">{{ c.detail }}</div>
                  </div>
                  <Badge
                    :variant="isErrorStatus(c.status) ? 'destructive' : 'outline'"
                    :class="isErrorStatus(c.status) ? '' : statusBadgeClass(c.status)"
                  >
                    {{ c.status.toUpperCase() }}
                  </Badge>
                </div>
              </CardContent>
              <CardFooter class="border-t pt-4">
                <Button class="gap-2" @click="store.pickProject">
                  <FolderOpen class="h-4 w-4" />
                  {{ store.t('ui.onboarding.select_repo') }}
                </Button>
              </CardFooter>
            </Card>
          </section>

          <!-- 2. Dashboard (shadcn-vue dashboard-01 style: 4 KPI cards + Network card grids) -->
          <section v-else-if="store.activeTab === 'dashboard'" class="space-y-6">
            <Card v-if="!store.projectDir" class="border-dashed py-10 text-center">
              <CardContent class="flex flex-col items-center gap-3">
                <div class="flex h-12 w-12 items-center justify-center rounded-full bg-muted">
                  <FolderOpen class="h-6 w-6 text-muted-foreground" />
                </div>
                <div class="space-y-1">
                  <h3 class="text-base font-semibold">{{ store.t('ui.common.empty_project_title') }}</h3>
                  <p class="max-w-md text-sm text-muted-foreground">{{ store.t('ui.common.empty_project_desc') }}</p>
                </div>
                <div class="mt-2 flex flex-wrap justify-center gap-2">
                  <Button class="gap-2" @click="store.pickProject">
                    <FolderOpen class="h-4 w-4" />
                    {{ store.t('ui.onboarding.select_repo') }}
                  </Button>
                  <Button variant="outline" @click="bridge.initConfig(false).then(() => store.refreshStatus()).catch((e: any) => (store.lastError = e?.message ?? String(e)))">
                    {{ store.t('cmd.init.short') }}
                  </Button>
                </div>
              </CardContent>
            </Card>

            <template v-else>
              <!-- 4 KPI Stat Cards -->
              <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                <Card>
                  <CardHeader class="flex flex-row items-center justify-between space-y-0 pb-2">
                    <CardTitle class="truncate text-sm font-medium">{{ store.t('ui.dashboard.kpi_reachable') }}</CardTitle>
                    <CheckCircle2 class="h-4 w-4 shrink-0 text-emerald-600" />
                  </CardHeader>
                  <CardContent>
                    <div class="text-2xl font-bold text-emerald-600">{{ kpi.reachable }}</div>
                  </CardContent>
                </Card>
                <Card>
                  <CardHeader class="flex flex-row items-center justify-between space-y-0 pb-2">
                    <CardTitle class="truncate text-sm font-medium">{{ store.t('ui.dashboard.kpi_unreachable') }}</CardTitle>
                    <WifiOff class="h-4 w-4 shrink-0 text-muted-foreground" />
                  </CardHeader>
                  <CardContent>
                    <div class="text-2xl font-bold text-muted-foreground">{{ kpi.unreachable }}</div>
                  </CardContent>
                </Card>
                <Card>
                  <CardHeader class="flex flex-row items-center justify-between space-y-0 pb-2">
                    <CardTitle class="truncate text-sm font-medium">{{ store.t('ui.dashboard.kpi_auth_failed') }}</CardTitle>
                    <ShieldAlert class="h-4 w-4 shrink-0 text-destructive" />
                  </CardHeader>
                  <CardContent>
                    <div class="text-2xl font-bold text-destructive">{{ kpi.authFailed }}</div>
                  </CardContent>
                </Card>
                <Card>
                  <CardHeader class="flex flex-row items-center justify-between space-y-0 pb-2">
                    <CardTitle class="truncate text-sm font-medium">{{ store.t('ui.dashboard.kpi_networks') }}</CardTitle>
                    <Wifi class="h-4 w-4 shrink-0 text-sky-600" />
                  </CardHeader>
                  <CardContent>
                    <div class="text-2xl font-bold">{{ kpi.networks }}</div>
                  </CardContent>
                </Card>
              </div>

              <!-- Network Partitioned Target Cards -->
              <div v-for="(list, netName) in groupedTargets" :key="netName" class="space-y-3">
                <div class="flex items-center gap-2">
                  <Server class="h-4 w-4 text-muted-foreground" />
                  <h2 class="text-sm font-semibold tracking-tight">{{ netName }}</h2>
                </div>
                <div class="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
                  <Card
                    v-for="t in list"
                    :key="t.env + ':' + t.target"
                    :class="t.reachability === 'unreachable' ? 'bg-muted/30 opacity-75' : ''"
                  >
                    <CardHeader class="pb-3">
                      <div class="flex items-center justify-between gap-2">
                        <CardTitle class="text-base">{{ t.target }}</CardTitle>
                        <Badge v-if="t.reachability === 'reachable'" variant="outline" :class="statusBadgeClass('reachable')">
                          <span class="mr-1.5 inline-block h-1.5 w-1.5 rounded-full bg-emerald-500" />
                          {{ store.t('status.reachable') }}
                        </Badge>
                        <Badge v-else-if="t.reachability === 'auth_failed'" variant="destructive">{{ store.t('ui.dashboard.auth_failed_badge') }}</Badge>
                        <Badge v-else variant="outline" :class="statusBadgeClass('unreachable')" class="gap-1">
                          <WifiOff class="h-3 w-3" />{{ store.t('ui.dashboard.stale_badge') }}
                        </Badge>
                      </div>
                      <CardDescription>{{ t.env }} {{ t.group ? '· ' + t.group : '' }}</CardDescription>
                    </CardHeader>
                    <CardContent class="space-y-1.5 text-sm">
                      <div class="rounded-md bg-muted/50 px-2.5 py-1.5 font-mono text-xs font-medium">{{ t.current }}</div>
                      <div v-if="t.reachability === 'unreachable'" class="space-y-0.5 text-xs text-muted-foreground">
                        <div>{{ store.t('ui.dashboard.unreachable_badge') }}</div>
                        <div v-if="t.network">{{ store.t('ui.dashboard.redeploy_hint', { network: t.network }) }}</div>
                        <div v-if="t.cached_at">{{ t.cached_at }}</div>
                      </div>
                      <div v-else-if="t.reachability === 'auth_failed'" class="text-xs text-destructive">
                        {{ t.auth_error }}
                      </div>
                      <div v-else-if="t.last_publisher" class="text-xs text-muted-foreground">
                        {{ t.last_publisher }} · {{ t.last_time }}
                      </div>
                    </CardContent>
                  </Card>
                </div>
              </div>
            </template>
          </section>

          <!-- 3. Release Wizard (2-column Card Layout) -->
          <section v-else-if="store.activeTab === 'release'" class="grid gap-6 lg:grid-cols-12">
            <Card class="lg:col-span-5">
              <CardHeader>
                <CardTitle>{{ store.t('ui.release.config_title') }}</CardTitle>
                <CardDescription>{{ store.t('ui.release.config_desc') }}</CardDescription>
              </CardHeader>
              <CardContent class="space-y-5">
                <div class="space-y-2">
                  <Label for="rel-env">{{ store.t('cmd.status.col_env') }}</Label>
                  <Input id="rel-env" v-model="releaseEnv" placeholder="prod" />
                </div>
                <div class="space-y-2">
                  <Label>{{ store.t('cmd.log.col_tag') }}</Label>
                  <Select v-if="tags.length > 0" v-model="releaseTag">
                    <SelectTrigger>
                      <SelectValue placeholder="v1.0.0" />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="tg in tags" :key="tg.name" :value="tg.name">
                        {{ tg.name }} {{ tg.subject ? '— ' + tg.subject : '' }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <Input v-else v-model="releaseTag" placeholder="v1.0.0" />
                </div>

                <Separator />

                <div class="flex items-center justify-between gap-4">
                  <div class="space-y-0.5">
                    <Label for="sw-pending">--only-pending</Label>
                    <p class="text-xs text-muted-foreground">{{ store.t('ui.release.only_pending_desc') }}</p>
                  </div>
                  <Switch id="sw-pending" :checked="onlyPending" @update:checked="(v) => (onlyPending = v)" />
                </div>

                <div class="flex items-center justify-between gap-4">
                  <div class="space-y-0.5">
                    <Label for="sw-break">--break-lock</Label>
                    <p class="text-xs text-muted-foreground">{{ store.t('ui.release.break_lock_desc') }}</p>
                  </div>
                  <Switch id="sw-break" :checked="breakLock" @update:checked="(v) => (breakLock = v)" />
                </div>
              </CardContent>
              <CardFooter class="flex gap-2 border-t pt-4">
                <Button :disabled="store.running" class="flex-1 gap-2" @click="runRelease">
                  <Rocket class="h-4 w-4" />
                  {{ store.t('ui.nav.release') }}
                </Button>
                <Button
                  v-if="store.running"
                  variant="destructive"
                  :disabled="!store.cancellable"
                  @click="bridge.cancelActiveTask()"
                >
                  {{ store.t('ui.common.cancel') }}
                </Button>
              </CardFooter>
            </Card>

            <Card class="flex flex-col lg:col-span-7">
              <CardHeader>
                <CardTitle class="flex items-center gap-2">
                  <Terminal class="h-4 w-4" />
                  {{ store.t('ui.release.log_title') }}
                </CardTitle>
                <CardDescription>{{ store.t('ui.release.log_desc') }}</CardDescription>
              </CardHeader>
              <CardContent class="flex-1 min-w-0">
                <ScrollArea class="h-80 w-full rounded-md border bg-muted/30 p-4 font-mono text-xs [&_[data-radix-scroll-area-viewport]>div]:!block">
                  <div v-if="store.events.length === 0" class="flex h-64 items-center justify-center text-center font-sans text-sm text-muted-foreground">
                    {{ store.t('ui.common.empty_log') }}
                  </div>
                  <div class="w-full space-y-1">
                    <div v-for="(ev, idx) in store.events" :key="idx" class="break-all whitespace-pre-wrap leading-relaxed">
                      <span
                        :class="
                          ev.kind === 'step_start'
                            ? 'text-sky-600 font-semibold'
                            : ev.kind === 'target_done'
                              ? 'text-emerald-600 font-semibold'
                              : ev.kind === 'probe_result'
                                ? 'text-indigo-600'
                                : 'text-muted-foreground'
                        "
                      >[{{ ev.kind }}]</span>
                      {{ ev.target ? ' ' + ev.target + ': ' : ' ' }}{{ formatEventLine(ev) }}
                    </div>
                  </div>
                </ScrollArea>
              </CardContent>
            </Card>
          </section>

          <!-- 4. History & Rollback (Full Card + Target Select + Bordered Table) -->
          <section v-else-if="store.activeTab === 'history'">
            <Card>
              <CardHeader class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
                <div>
                  <CardTitle>{{ store.t('ui.history.title') }}</CardTitle>
                  <CardDescription>{{ store.t('ui.history.desc') }}</CardDescription>
                </div>
                <div class="flex items-center gap-2">
                  <Select v-if="targetNames.length > 0" v-model="selectedTarget">
                    <SelectTrigger class="w-48">
                      <SelectValue :placeholder="store.t('ui.common.select_target')" />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="name in targetNames" :key="name" :value="name">{{ name }}</SelectItem>
                    </SelectContent>
                  </Select>
                  <Input v-else v-model="selectedTarget" class="w-48" :placeholder="store.t('ui.common.select_target')" />
                  <Button @click="loadHistory">{{ store.t('ui.common.load') }}</Button>
                </div>
              </CardHeader>
              <CardContent>
                <div class="rounded-md border">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{{ store.t('cmd.log.col_time') }}</TableHead>
                        <TableHead>{{ store.t('cmd.log.col_publisher') }}</TableHead>
                        <TableHead>{{ store.t('cmd.log.col_tag') }}</TableHead>
                        <TableHead>{{ store.t('cmd.log.col_result') }}</TableHead>
                        <TableHead class="text-right"></TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      <TableRow v-if="historyRows.length === 0">
                        <TableCell colspan="5" class="h-28 text-center text-sm text-muted-foreground">
                          {{ store.t('ui.common.empty_history') }}
                        </TableCell>
                      </TableRow>
                      <TableRow v-for="(r, idx) in historyRows" :key="idx">
                        <TableCell class="font-mono text-xs">{{ r.time }}</TableCell>
                        <TableCell>{{ r.publisher }}</TableCell>
                        <TableCell class="font-mono font-medium">{{ r.tag }}</TableCell>
                        <TableCell>
                          <Badge
                            :variant="isErrorStatus(r.result) ? 'destructive' : 'outline'"
                            :class="isErrorStatus(r.result) ? '' : statusBadgeClass(r.result)"
                          >
                            {{ r.result }}
                          </Badge>
                        </TableCell>
                        <TableCell class="text-right">
                          <Button size="sm" variant="outline" @click="triggerRollback(r.tag)">
                            {{ store.t('ui.common.rollback') }}
                          </Button>
                        </TableCell>
                      </TableRow>
                    </TableBody>
                  </Table>
                </div>
              </CardContent>
            </Card>
          </section>

          <!-- 5. Read-Only Host Check (Card Layout + Target Select + Finding Cards) -->
          <section v-else-if="store.activeTab === 'check_host'" class="space-y-4">
            <Card>
              <CardHeader class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
                <div>
                  <CardTitle>{{ store.t('ui.check_host.title') }}</CardTitle>
                  <CardDescription>{{ store.t('ui.check_host.desc') }}</CardDescription>
                </div>
                <div class="flex items-center gap-2">
                  <Select v-if="targetNames.length > 0" v-model="selectedTarget">
                    <SelectTrigger class="w-48">
                      <SelectValue :placeholder="store.t('ui.common.select_target')" />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="name in targetNames" :key="name" :value="name">{{ name }}</SelectItem>
                    </SelectContent>
                  </Select>
                  <Input v-else v-model="selectedTarget" class="w-48" :placeholder="store.t('ui.common.select_target')" />
                  <Button @click="runCheckHost">{{ store.t('ui.common.check') }}</Button>
                </div>
              </CardHeader>
              <CardContent>
                <div v-if="!auditReport" class="flex h-36 flex-col items-center justify-center rounded-md border border-dashed text-center text-sm text-muted-foreground">
                  <ShieldCheck class="mb-2 h-8 w-8 opacity-40" />
                  {{ store.t('ui.common.empty_audit') }}
                </div>
                <div v-else class="space-y-4">
                  <Alert v-if="auditReport.rotation_warning" variant="destructive">
                    <AlertTriangle class="h-4 w-4" />
                    <AlertDescription>{{ store.t('cmd.check_host.rotation_warning') }}</AlertDescription>
                  </Alert>
                  <div v-if="(auditReport.findings || []).length === 0" class="flex items-center gap-2 rounded-md border bg-muted/30 p-4 text-sm">
                    <CheckCircle2 class="h-5 w-5 text-emerald-600" />
                    <span>{{ store.t('ui.check_host.clean_title') }}</span>
                  </div>
                  <div v-for="(f, idx) in auditReport.findings || []" :key="idx" class="rounded-lg border p-4">
                    <div class="mb-1.5 flex items-center justify-between gap-2">
                      <span class="font-mono text-sm font-semibold">{{ f.category }} · {{ f.path }}</span>
                      <Badge
                        :variant="isErrorStatus(f.severity) ? 'destructive' : 'outline'"
                        :class="isErrorStatus(f.severity) ? '' : statusBadgeClass(f.severity)"
                      >
                        {{ f.severity.toUpperCase() }}
                      </Badge>
                    </div>
                    <p class="text-sm">{{ f.detail }}</p>
                    <p class="mt-1 text-xs text-muted-foreground">{{ f.advice }}</p>
                  </div>
                </div>
              </CardContent>
            </Card>
          </section>

          <!-- 6. Settings & Diagnostics (Official shadcn-vue Tabs + Cards) -->
          <section v-else-if="store.activeTab === 'settings'">
            <Tabs default-value="general" class="space-y-4">
              <TabsList>
                <TabsTrigger value="general">{{ store.t('ui.settings.tab_general') }}</TabsTrigger>
                <TabsTrigger value="doctor" @click="runDoctor">{{ store.t('ui.settings.tab_doctor') }}</TabsTrigger>
              </TabsList>

              <TabsContent value="general" class="space-y-4">
                <Card>
                  <CardHeader>
                    <CardTitle class="text-base">{{ store.t('ui.settings.language_label') }}</CardTitle>
                    <CardDescription>{{ store.t('ui.settings.language_desc') }}</CardDescription>
                  </CardHeader>
                  <CardContent class="flex flex-wrap gap-2">
                    <Button :variant="store.languageMode === 'auto' ? 'default' : 'outline'" size="sm" @click="store.switchLanguage('auto')">
                      {{ store.t('ui.settings.language_auto') }}
                    </Button>
                    <Button :variant="store.languageMode === 'zh-CN' ? 'default' : 'outline'" size="sm" @click="store.switchLanguage('zh-CN')">
                      {{ store.t('ui.settings.language_zh') }}
                    </Button>
                    <Button :variant="store.languageMode === 'en' ? 'default' : 'outline'" size="sm" @click="store.switchLanguage('en')">
                      {{ store.t('ui.settings.language_en') }}
                    </Button>
                  </CardContent>
                </Card>

                <Card>
                  <CardHeader>
                    <CardTitle class="text-base">{{ store.t('ui.settings.cache_title') }}</CardTitle>
                    <CardDescription>{{ store.t('ui.settings.cache_desc') }}</CardDescription>
                  </CardHeader>
                  <CardFooter class="border-t pt-4">
                    <Button variant="outline" size="sm" @click="bridge.clearStatusCache()">
                      {{ store.t('ui.settings.clear_cache') }}
                    </Button>
                  </CardFooter>
                </Card>
              </TabsContent>

              <TabsContent value="doctor">
                <Card>
                  <CardHeader class="flex flex-row items-center justify-between">
                    <div>
                      <CardTitle class="text-base">{{ store.t('ui.settings.doctor_title') }} · {{ store.doctorReport?.version?.version }}</CardTitle>
                      <CardDescription>{{ store.t('ui.settings.doctor_desc') }}</CardDescription>
                    </div>
                    <Button variant="outline" size="sm" class="gap-1.5" @click="runDoctor">
                      <RefreshCw class="h-3.5 w-3.5" />
                      {{ store.t('ui.settings.run_doctor') }}
                    </Button>
                  </CardHeader>
                  <CardContent class="divide-y text-sm">
                    <div v-for="c in store.doctorReport?.checks || []" :key="c.name" class="flex items-start justify-between gap-4 py-3 first:pt-0 last:pb-0">
                      <div>
                        <div class="font-medium">{{ c.name }}</div>
                        <div class="text-xs text-muted-foreground">{{ c.detail }}</div>
                        <div v-if="c.hint" class="mt-0.5 text-xs text-muted-foreground">-> {{ c.hint }}</div>
                      </div>
                      <Badge
                    :variant="isErrorStatus(c.status) ? 'destructive' : 'outline'"
                    :class="isErrorStatus(c.status) ? '' : statusBadgeClass(c.status)"
                  >
                    {{ c.status.toUpperCase() }}
                  </Badge>
                    </div>
                  </CardContent>
                </Card>
              </TabsContent>
            </Tabs>
          </section>
        </main>
      </ScrollArea>
    </SidebarInset>

    <!-- Bidirectional Prompt Modal -->
    <Dialog :open="!!store.activePrompt" @update:open="(v) => !v && confirmPrompt(false)">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ store.activePrompt?.title }}</DialogTitle>
          <DialogDescription>{{ store.activePrompt?.message }}</DialogDescription>
        </DialogHeader>
        <ScrollArea v-if="store.activePrompt?.details?.length" class="max-h-48 rounded-md border bg-muted/40 p-3 font-mono text-xs">
          <div v-for="(d, i) in store.activePrompt.details" :key="i">{{ d }}</div>
        </ScrollArea>
        <div v-if="store.activePrompt?.require_env_name" class="space-y-2">
          <Label for="prompt-env" class="text-xs text-destructive">
            {{ store.t('prompt.confirm_env_name', { env: store.activePrompt.require_env_name }) }}
          </Label>
          <Input id="prompt-env" v-model="promptEnvInput" :placeholder="store.activePrompt.require_env_name" />
        </div>
        <DialogFooter>
          <Button variant="outline" @click="confirmPrompt(false)">{{ store.t('ui.common.cancel') }}</Button>
          <Button
            :variant="store.activePrompt?.danger ? 'destructive' : 'default'"
            :disabled="!promptCanApprove"
            @click="confirmPrompt(true)"
          >
            {{ store.t('ui.common.confirm') }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </SidebarProvider>
</template>
