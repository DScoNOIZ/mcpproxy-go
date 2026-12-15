<template>
  <div class="space-y-4" data-test="services-page">
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <h1 class="text-3xl font-bold">{{ $t('services.title') }}</h1>
        <i18n-t keypath="services.intro" tag="p" class="text-base-content/70 mt-1 max-w-3xl">
          <template #code><code>kubectl port-forward</code></template>
        </i18n-t>
      </div>
      <button type="button" class="btn btn-primary min-h-11 md:min-h-8" data-test="services-add" @click="openEditor(null)">{{ $t('services.add') }}</button>
    </div>

    <div v-if="store.error" role="alert" class="alert alert-error" data-test="services-error">
      <span class="flex-1">{{ store.error }}</span>
      <button type="button" class="btn btn-sm" @click="store.fetchServices()">{{ $t('services.retry') }}</button>
    </div>

    <div v-else-if="!store.loaded" class="text-center py-12"><span class="loading loading-spinner loading-lg"></span></div>

    <div v-else-if="!store.services.length" class="card bg-base-100 border border-dashed border-base-300" data-test="services-empty">
      <div class="card-body p-4 space-y-2 text-sm">
        <p>{{ $t('services.empty') }}</p>
        <pre class="bg-base-200 rounded p-2 text-xs overflow-x-auto">docker run --rm --name mcpproxy-searxng -p 127.0.0.1:8888:8080 docker.io/searxng/searxng</pre>
        <button type="button" class="btn btn-primary btn-sm self-start" @click="openEditor(null)">{{ $t('services.add') }}</button>
      </div>
    </div>

    <ul v-else class="space-y-3" data-test="services-list">
      <li v-for="svc in store.services" :key="svc.name" class="card bg-base-100 border border-base-300" :data-test="`service-${svc.name}`">
        <div class="card-body p-4 space-y-2">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="font-semibold text-lg font-mono">{{ svc.name }}</h2>
            <span class="badge" :class="stateBadge(svc)" data-test="service-state">{{ stateLabel(svc) }}</span>
            <span v-if="svc.always_on" class="badge badge-outline" :title="$t('services.alwaysOnTitle')" data-test="service-always-on">{{ $t('services.alwaysOn') }}</span>
            <span class="flex-1"></span>
            <label class="label cursor-pointer gap-2 min-h-11 md:min-h-0">
              <span class="text-sm">{{ $t('services.enabled') }}</span>
              <input type="checkbox" class="toggle toggle-sm toggle-success" :checked="svc.enabled" :disabled="busy === svc.name" data-test="service-enabled" @change="toggleEnabled(svc, $event)" />
            </label>
            <button type="button" class="btn btn-sm btn-outline min-h-11 md:min-h-8" :disabled="!canRestart(svc) || busy === svc.name" data-test="service-restart" @click="restart(svc)">{{ $t('services.restart') }}</button>
            <button type="button" class="btn btn-sm btn-outline min-h-11 md:min-h-8" :aria-expanded="logsFor === svc.name" data-test="service-logs-toggle" @click="toggleLogs(svc.name)">{{ $t('services.logs') }}</button>
            <button type="button" class="btn btn-sm btn-outline min-h-11 md:min-h-8" data-test="service-edit" @click="openEditor(svc)">{{ $t('services.edit') }}</button>
            <button type="button" class="btn btn-sm btn-ghost text-error min-h-11 md:min-h-8" data-test="service-delete" @click="deleting = svc">{{ $t('services.deleteButton') }}</button>
          </div>

          <p class="text-sm text-base-content/70" data-test="service-state-detail">{{ stateDetail(svc) }}</p>
          <p v-if="svc.status.last_error && svc.status.state !== 'running'" class="text-sm text-error break-words" data-test="service-last-error">{{ svc.status.last_error }}</p>

          <code class="block break-all whitespace-pre-wrap font-mono text-xs bg-base-200 rounded px-2 py-1" data-test="service-command">{{ commandLine(svc) }}</code>

          <dl class="grid grid-cols-1 sm:grid-cols-2 gap-x-6 gap-y-1 text-sm">
            <div class="flex flex-wrap items-center gap-1.5">
              <dt class="text-base-content/70">{{ $t('services.usedBy') }}</dt>
              <dd v-if="svc.used_by.length || svc.needed_by?.length" class="flex flex-wrap gap-1" data-test="service-used-by">
                <router-link v-for="server in svc.used_by" :key="server" :to="`/servers/${encodeURIComponent(server)}`" class="badge badge-outline link-hover">{{ server }}</router-link>
                <span v-for="other in svc.needed_by ?? []" :key="`service:${other}`" class="badge badge-outline font-mono" :title="$t('services.neededByTitle')" :data-test="`service-needed-by-${other}`">{{ $t('services.neededByLabel', { name: other }) }}</span>
              </dd>
              <dd v-else class="text-base-content/70" data-test="service-used-by-none">{{ svc.always_on && svc.enabled ? $t('services.usedByNoneAlways') : $t('services.usedByNone') }}</dd>
            </div>
            <div v-if="svc.depends_on?.length" class="flex flex-wrap items-center gap-1.5">
              <dt class="text-base-content/70">{{ $t('services.startsAfter') }}</dt>
              <dd class="flex flex-wrap gap-1" data-test="service-depends-on">
                <span v-for="dep in svc.depends_on" :key="dep" class="badge badge-outline font-mono">{{ dep }}</span>
              </dd>
            </div>
            <div v-if="svc.ready_url" class="flex items-center gap-1.5 min-w-0">
              <dt class="text-base-content/70">{{ $t('services.readyWhen') }}</dt>
              <dd class="font-mono text-xs break-all">{{ $t('services.readyAnswers', { url: svc.ready_url }) }}</dd>
            </div>
          </dl>

          <div v-if="logsFor === svc.name" class="space-y-1" data-test="service-logs">
            <div class="flex items-center gap-2 text-sm">
              <span class="text-base-content/70">{{ $t('services.logsLast', { count: logs.length }, logs.length) }}</span>
              <button type="button" class="btn btn-xs" @click="loadLogs(svc.name)">{{ $t('services.refresh') }}</button>
            </div>
            <pre class="bg-base-200 rounded p-2 text-xs max-h-80 overflow-auto whitespace-pre-wrap break-all">{{ logs.length ? logs.join('\n') : $t('services.noOutput') }}</pre>
          </div>
        </div>
      </li>
    </ul>

    <BaseDialog :open="editorOpen" :title="editing ? $t('services.form.editTitle', { name: editing.name }) : $t('services.add')" wide test-id="service-editor" @close="editorOpen = false">
      <form class="space-y-3" @submit.prevent="save">
        <label class="form-control w-full">
          <span class="label-text">{{ $t('services.form.name') }}</span>
          <input v-model.trim="form.name" class="input input-bordered w-full font-mono" :disabled="!!editing" required pattern="[A-Za-z0-9][A-Za-z0-9._\-]{0,63}" data-test="service-form-name" />
        </label>
        <label class="form-control w-full">
          <span class="label-text">{{ $t('services.form.command') }}</span>
          <input v-model.trim="form.command" class="input input-bordered w-full font-mono" required :placeholder="$t('services.form.commandPlaceholder')" data-test="service-form-command" />
          <i18n-t keypath="services.form.commandHint" tag="span" class="label-text-alt text-base-content/70"><template #run><code>docker run --rm</code></template><template #d><code>-d</code></template></i18n-t>
        </label>
        <label class="form-control w-full">
          <span class="label-text">{{ $t('services.form.args') }}</span>
          <textarea v-model="form.args" class="textarea textarea-bordered w-full font-mono text-sm" rows="4" :placeholder="$t('services.form.argsPlaceholder')" data-test="service-form-args"></textarea>
        </label>
        <label class="form-control w-full">
          <span class="label-text">{{ $t('services.form.readyUrl') }}</span>
          <input v-model.trim="form.ready_url" class="input input-bordered w-full font-mono" :placeholder="$t('services.form.readyUrlPlaceholder')" data-test="service-form-ready-url" />
          <span class="label-text-alt text-base-content/70">{{ $t('services.form.readyUrlHint') }}</span>
        </label>
        <fieldset v-if="otherServices.length" class="space-y-1" data-test="service-form-depends-on">
          <legend class="label-text">{{ $t('services.form.startsAfterOptional') }}</legend>
          <div class="flex flex-wrap gap-x-4">
            <label v-for="other in otherServices" :key="other" class="label cursor-pointer gap-2 justify-start py-0.5">
              <input v-model="form.depends_on" type="checkbox" class="checkbox checkbox-sm" :value="other" :data-test="`service-form-depends-on-${other}`" />
              <span class="text-sm font-mono">{{ other }}</span>
            </label>
          </div>
          <p class="label-text-alt text-base-content/70">{{ $t('services.form.startsAfterHint') }}</p>
        </fieldset>
        <p class="text-xs text-base-content/70">{{ $t('services.form.waitHint') }}</p>
        <details class="collapse collapse-arrow border border-base-300" :open="!!(form.env || form.working_dir)">
          <summary class="collapse-title text-sm min-h-0 py-2">{{ $t('services.form.envSection') }}</summary>
          <div class="collapse-content space-y-3">
            <label class="form-control w-full">
              <span class="label-text">{{ $t('services.form.env') }}</span>
              <textarea v-model="form.env" class="textarea textarea-bordered w-full font-mono text-sm" rows="3" :placeholder="$t('services.form.envPlaceholder')" data-test="service-form-env"></textarea>
              <i18n-t keypath="services.form.envHint" tag="span" class="label-text-alt text-base-content/70"><template #env><code>${env:NAME}</code></template><template #keyring><code>${keyring:NAME}</code></template></i18n-t>
            </label>
            <label class="form-control w-full">
              <span class="label-text">{{ $t('services.form.workingDir') }}</span>
              <input v-model.trim="form.working_dir" class="input input-bordered w-full font-mono" data-test="service-form-working-dir" />
            </label>
          </div>
        </details>
        <label class="label cursor-pointer gap-2 justify-start">
          <input v-model="form.enabled" type="checkbox" class="checkbox checkbox-sm" data-test="service-form-enabled" />
          <span class="text-sm">{{ $t('services.enabled') }}</span>
        </label>
        <label class="label cursor-pointer gap-2 justify-start">
          <input v-model="form.always_on" type="checkbox" class="checkbox checkbox-sm" data-test="service-form-always-on" />
          <span class="text-sm">{{ $t('services.form.alwaysOn') }}</span>
        </label>
        <p v-if="formError" role="alert" class="text-sm text-error" data-test="service-form-error">{{ formError }}</p>
        <div class="modal-action">
          <button type="button" class="btn" @click="editorOpen = false">{{ $t('services.form.cancel') }}</button>
          <button type="submit" class="btn btn-primary" :disabled="saving" data-test="service-form-save">
            <span v-if="saving" class="loading loading-spinner loading-sm"></span>{{ $t('services.form.save') }}
          </button>
        </div>
      </form>
    </BaseDialog>

    <BaseDialog :open="!!deleting" :title="$t('services.delete.title', { name: deleting?.name ?? '' })" test-id="service-delete-dialog" @close="deleting = null">
      <p v-if="deleting?.needed_by?.length" role="alert" class="text-sm text-error mb-2" data-test="service-delete-needed-by">{{ deleting.needed_by.length === 1 ? $t('services.delete.blockedOne', { names: deleting.needed_by.join(', '), name: deleting.name }) : $t('services.delete.blockedMany', { names: deleting.needed_by.join(', '), name: deleting.name }) }}</p>
      <p class="text-sm">{{ $t('services.delete.body') }}<span v-if="deleting?.used_by.length">{{ ' ' }}{{ deleting.used_by.length === 1 ? $t('services.delete.stillOne', { names: deleting.used_by.join(', ') }) : $t('services.delete.stillMany', { names: deleting.used_by.join(', ') }) }}</span></p>
      <template #actions>
        <button type="button" class="btn" @click="deleting = null">{{ $t('services.form.cancel') }}</button>
        <button type="button" class="btn btn-error" :disabled="busy === deleting?.name || !!deleting?.needed_by?.length" data-test="service-delete-confirm" @click="remove">{{ $t('services.deleteButton') }}</button>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import BaseDialog from '@/components/BaseDialog.vue'
import api from '@/services/api'
import { serviceStateLabel, useServicesStore } from '@/stores/services'
import { useSystemStore } from '@/stores/system'
import type { ServiceConfig, ServiceView } from '@/types/api'
import { useNow } from '@/composables/useNow'
import { useI18n } from 'vue-i18n'

const store = useServicesStore()
const systemStore = useSystemStore()
const now = useNow()
const { t } = useI18n()

const busy = ref('')
const deleting = ref<ServiceView | null>(null)
const logsFor = ref('')
const logs = ref<string[]>([])

let stopListening: (() => void) | null = null
let logsTimer: ReturnType<typeof setInterval> | null = null
onMounted(() => {
  void store.fetchServices()
  stopListening = store.listen()
})
onUnmounted(() => {
  stopListening?.()
  if (logsTimer) clearInterval(logsTimer)
})

function stateLabel(svc: ServiceView): string {
  return serviceStateLabel(svc.status.state)
}
function stateBadge(svc: ServiceView): string {
  return { running: 'badge-success', starting: 'badge-info', restarting: 'badge-error', idle: 'badge-ghost', disabled: 'badge-ghost' }[svc.status.state] ?? 'badge-ghost'
}
function ago(iso?: string): string {
  if (!iso) return ''
  const secs = Math.max(0, Math.round((now.value - Date.parse(iso)) / 1000))
  if (secs < 60) return `${secs}s`
  if (secs < 3600) return `${Math.floor(secs / 60)}m`
  if (secs < 86400) return `${Math.floor(secs / 3600)}h ${Math.floor((secs % 3600) / 60)}m`
  return `${Math.floor(secs / 86400)}d`
}
function stateDetail(svc: ServiceView): string {
  const st = svc.status
  const restarts = st.restarts ? t('services.state.restarts', { count: st.restarts }, st.restarts) : ''
  switch (st.state) {
    case 'running': return `${t('services.state.up', { ago: ago(st.started_at), pid: st.pid })}${restarts}`
    case 'starting':
      if (st.waiting_for) return t('services.state.waitingFor', { name: st.waiting_for })
      return svc.ready_url ? t('services.state.waitingUrl', { url: svc.ready_url, pid: st.pid ?? '…' }) : t('services.state.startingNow')
    case 'restarting': {
      const next = st.next_start_at ? Math.max(0, Math.round((Date.parse(st.next_start_at) - now.value) / 1000)) : 0
      return `${t('services.state.restartingIn', { seconds: next })}${restarts}`
    }
    case 'idle': return t('services.state.idleDetail')
    case 'disabled': return t('services.state.disabledDetail') + (svc.used_by.length ? ' ' + t('services.state.disabledWait') : '')
  }
  return ''
}
function canRestart(svc: ServiceView): boolean {
  // A start held for another service is refused (409) until it runs.
  return ['running', 'starting', 'restarting'].includes(svc.status.state) && !svc.status.waiting_for
}
function commandLine(svc: ServiceConfig): string {
  const quote = (a: string | undefined) => (/[\s"'$]/.test(a ?? '') || a === '' ? JSON.stringify(a ?? '') : a)
  return [svc.command, ...(svc.args ?? [])].map(quote).join(' ')
}

function configOf(svc: ServiceView): ServiceConfig {
  const { name, command, args, env, working_dir, ready_url, enabled, always_on, depends_on } = svc
  return { name, command, args, env, working_dir, ready_url, enabled, always_on, depends_on }
}

async function run(name: string, fn: () => Promise<unknown>, done: string): Promise<boolean> {
  busy.value = name
  try {
    await fn()
    systemStore.addToast({ type: 'success', title: done, message: name })
    await store.fetchServices()
    return true
  } catch (err) {
    systemStore.addToast({ type: 'error', title: t('services.toast.service'), message: err instanceof Error ? err.message : String(err) })
    return false
  } finally {
    busy.value = ''
  }
}

async function toggleEnabled(svc: ServiceView, e: Event): Promise<void> {
  // Without args the stored ones are kept, so masked credentials need no retyping.
  const { args: _args, ...cfg } = { ...configOf(svc), enabled: !svc.enabled }
  if (!(await run(svc.name, () => api.updateService(svc.name, cfg), cfg.enabled ? t('services.toast.enabled') : t('services.toast.disabled')))) {
    ;(e.target as HTMLInputElement).checked = svc.enabled
  }
}
function restart(svc: ServiceView): void {
  void run(svc.name, () => api.restartService(svc.name), t('services.toast.restarting'))
}
async function remove(): Promise<void> {
  const svc = deleting.value
  if (!svc) return
  if (await run(svc.name, () => api.deleteService(svc.name), t('services.toast.deleted'))) deleting.value = null
}

async function loadLogs(name: string): Promise<void> {
  try {
    logs.value = await api.getServiceLogs(name)
  } catch (err) {
    logs.value = [err instanceof Error ? err.message : String(err)]
  }
}
function toggleLogs(name: string): void {
  if (logsTimer) clearInterval(logsTimer)
  logsTimer = null
  if (logsFor.value === name) {
    logsFor.value = ''
    return
  }
  logsFor.value = name
  logs.value = []
  void loadLogs(name)
  logsTimer = setInterval(() => void loadLogs(name), 3000)
}

// --- editor -----------------------------------------------------------------
const editorOpen = ref(false)
const editing = ref<ServiceView | null>(null)
const saving = ref(false)
const formError = ref('')
const form = reactive({ name: '', command: '', args: '', env: '', working_dir: '', ready_url: '', enabled: true, always_on: false, depends_on: [] as string[] })
// The services this one may start after: every other one, in config order.
const otherServices = computed(() => store.services.map(s => s.name).filter(n => n !== form.name))

function openEditor(svc: ServiceView | null): void {
  editing.value = svc
  formError.value = ''
  Object.assign(form, {
    name: svc?.name ?? '',
    command: svc?.command ?? '',
    args: (svc?.args ?? []).join('\n'),
    env: Object.entries(svc?.env ?? {}).map(([k, v]) => `${k}=${v}`).join('\n'),
    working_dir: svc?.working_dir ?? '',
    ready_url: svc?.ready_url ?? '',
    enabled: svc?.enabled ?? true,
    always_on: svc?.always_on ?? false,
    depends_on: [...(svc?.depends_on ?? [])],
  })
  editorOpen.value = true
}

function lines(text: string): string[] {
  return text.split('\n').map(l => l.replace(/\r$/, '')).filter(l => l.trim() !== '')
}

async function save(): Promise<void> {
  const env: Record<string, string> = {}
  for (const line of lines(form.env)) {
    const i = line.indexOf('=')
    if (i <= 0) {
      formError.value = t('services.form.envLineError', { line })
      return
    }
    env[line.slice(0, i).trim()] = line.slice(i + 1)
  }
  const cfg: ServiceConfig = {
    name: form.name,
    command: form.command,
    // Unchanged args are left out so their masked credentials keep the stored values.
    args: editing.value && form.args === (editing.value.args ?? []).join('\n') ? undefined : lines(form.args),
    env: Object.keys(env).length ? env : undefined,
    working_dir: form.working_dir || undefined,
    ready_url: form.ready_url || undefined,
    enabled: form.enabled,
    always_on: form.always_on || undefined,
    // In config order, whatever order they were ticked in.
    depends_on: form.depends_on.length ? otherServices.value.filter(n => form.depends_on.includes(n)) : undefined,
  }
  saving.value = true
  formError.value = ''
  try {
    if (editing.value) await api.updateService(editing.value.name, cfg)
    else await api.createService(cfg)
    editorOpen.value = false
    systemStore.addToast({ type: 'success', title: editing.value ? t('services.toast.saved') : t('services.toast.added'), message: cfg.name })
    await store.fetchServices()
  } catch (err) {
    formError.value = err instanceof Error ? err.message : String(err)
  } finally {
    saving.value = false
  }
}
</script>
