<script setup lang="ts">
import { ref, onMounted } from 'vue'
import api from '@/api/client'

interface AdminStats {
  total_users: number
  total_bills: number
  total_paid: number
  total_unpaid: number
  total_revenue: number
  agent_jobs_today: number
  agent_jobs_total: number
}

interface UserSummary {
  user_id: string
  email: string
  bills: number
  paid: number
  unpaid: number
  last_bill: string
  agent_jobs: number
}

interface AgentEventLog {
  type: string
  message: string
  ref?: string
  ts: string
}

interface AgentJob {
  id: string
  user_id: string
  bill_id: string
  provider_name: string
  amount: number
  status: string
  created_at: string
  updated_at: string
  events: AgentEventLog[]
}

const stats = ref<AdminStats | null>(null)
const users = ref<UserSummary[]>([])
const agentJobs = ref<AgentJob[]>([])
const loading = ref(true)
const error = ref('')
const activeTab = ref<'overview' | 'users' | 'agent'>('overview')
const expandedJob = ref<string | null>(null)

onMounted(async () => {
  try {
    const [statsRes, usersRes, jobsRes] = await Promise.all([
      api.get('/admin/stats'),
      api.get('/admin/users'),
      api.get('/admin/agent-jobs'),
    ])
    stats.value = statsRes.data
    users.value = (usersRes.data as UserSummary[]).sort((a, b) => b.bills - a.bills)
    agentJobs.value = jobsRes.data
  } catch (e: any) {
    error.value = e.response?.status === 403 ? 'Δεν έχεις πρόσβαση στο admin panel.' : (e.message || 'Σφάλμα φόρτωσης.')
  } finally {
    loading.value = false
  }
})

function fmt(n: number) { return n.toLocaleString('el-GR') }
function fmtEur(n: number) { return `€${n.toLocaleString('el-GR', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}` }
function fmtDate(s: string) { return s ? new Date(s).toLocaleDateString('el-GR') : '—' }
function fmtDateTime(s: string) {
  if (!s) return '—'
  const d = new Date(s)
  return d.toLocaleDateString('el-GR') + ' ' + d.toLocaleTimeString('el-GR', { hour: '2-digit', minute: '2-digit', second: '2-digit' })
}

function statusColor(s: string) {
  if (s === 'success') return 'text-emerald-400'
  if (s === 'error') return 'text-red-400'
  if (s === 'captcha') return 'text-orange-400'
  if (s === 'running') return 'text-blue-400'
  return 'text-amber-400'
}

function statusBg(s: string) {
  if (s === 'success') return 'bg-emerald-500/10 text-emerald-400 border-emerald-500/20'
  if (s === 'error') return 'bg-red-500/10 text-red-400 border-red-500/20'
  if (s === 'captcha') return 'bg-orange-500/10 text-orange-400 border-orange-500/20'
  if (s === 'running') return 'bg-blue-500/10 text-blue-400 border-blue-500/20'
  return 'bg-amber-500/10 text-amber-400 border-amber-500/20'
}

function eventIcon(type: string) {
  const map: Record<string, string> = {
    started: '🚀', navigating: '🌐', action: '🖱️', agent_message: '🤖',
    otp_required: '📱', otp_received: '✅', success: '✅', error: '❌',
    captcha_required: '🔒', info: 'ℹ️', user_input_required: '💬',
  }
  return map[type] || '•'
}

function eventColor(type: string) {
  if (type === 'success') return 'text-emerald-400'
  if (type === 'error') return 'text-red-400'
  if (type === 'captcha_required') return 'text-orange-400'
  if (type === 'user_input_required') return 'text-amber-400'
  if (type === 'agent_message') return 'text-violet-300'
  return 'text-gray-400'
}

function toggleJob(id: string) {
  expandedJob.value = expandedJob.value === id ? null : id
}
</script>

<template>
  <div>
    <div class="flex items-center gap-3 mb-6">
      <div class="w-9 h-9 rounded-xl bg-violet-600/20 flex items-center justify-center">
        <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-5 h-5 text-violet-400">
          <path stroke-linecap="round" stroke-linejoin="round" d="M9 12.75 11.25 15 15 9.75m-3-7.036A11.959 11.959 0 0 1 3.598 6 11.99 11.99 0 0 0 3 9.749c0 5.592 3.824 10.29 9 11.623 5.176-1.332 9-6.03 9-11.622 0-1.31-.21-2.571-.598-3.751h-.152c-3.196 0-6.1-1.248-8.25-3.285Z" />
        </svg>
      </div>
      <h2 class="text-2xl font-black text-gray-50 tracking-tight">Admin Panel</h2>
    </div>

    <div v-if="loading" class="grid grid-cols-2 md:grid-cols-4 gap-3 mb-6">
      <div v-for="i in 7" :key="i" class="bg-white/[0.04] rounded-xl border border-white/[0.08] h-24 animate-pulse" />
    </div>

    <div v-else-if="error" class="text-red-400 text-sm bg-red-500/10 rounded-xl px-4 py-3 border border-red-500/20">
      {{ error }}
    </div>

    <template v-else-if="stats">
      <!-- Stat cards -->
      <div class="grid grid-cols-2 md:grid-cols-4 gap-3 mb-6">
        <div class="bg-white/[0.04] rounded-xl border border-white/[0.08] p-4">
          <p class="text-xs text-gray-500 uppercase tracking-wide mb-1">Χρήστες</p>
          <p class="text-2xl font-black text-gray-50">{{ fmt(stats.total_users) }}</p>
        </div>
        <div class="bg-white/[0.04] rounded-xl border border-white/[0.08] p-4">
          <p class="text-xs text-gray-500 uppercase tracking-wide mb-1">Λογαριασμοί</p>
          <p class="text-2xl font-black text-gray-50">{{ fmt(stats.total_bills) }}</p>
        </div>
        <div class="bg-white/[0.04] rounded-xl border border-white/[0.08] p-4">
          <p class="text-xs text-gray-500 uppercase tracking-wide mb-1">Πληρωμένοι</p>
          <p class="text-2xl font-black text-emerald-400">{{ fmt(stats.total_paid) }}</p>
        </div>
        <div class="bg-white/[0.04] rounded-xl border border-white/[0.08] p-4">
          <p class="text-xs text-gray-500 uppercase tracking-wide mb-1">Απλήρωτοι</p>
          <p class="text-2xl font-black text-orange-400">{{ fmt(stats.total_unpaid) }}</p>
        </div>
        <div class="bg-white/[0.04] rounded-xl border border-white/[0.08] p-4">
          <p class="text-xs text-gray-500 uppercase tracking-wide mb-1">Έσοδα (πληρωμένοι)</p>
          <p class="text-xl font-black text-violet-400">{{ fmtEur(stats.total_revenue) }}</p>
        </div>
        <div class="bg-white/[0.04] rounded-xl border border-white/[0.08] p-4">
          <p class="text-xs text-gray-500 uppercase tracking-wide mb-1">Agent σήμερα</p>
          <p class="text-2xl font-black text-gray-50">{{ fmt(stats.agent_jobs_today) }}</p>
        </div>
        <div class="bg-white/[0.04] rounded-xl border border-white/[0.08] p-4">
          <p class="text-xs text-gray-500 uppercase tracking-wide mb-1">Agent σύνολο</p>
          <p class="text-2xl font-black text-gray-50">{{ fmt(stats.agent_jobs_total) }}</p>
        </div>
        <div class="bg-white/[0.04] rounded-xl border border-white/[0.08] p-4">
          <p class="text-xs text-gray-500 uppercase tracking-wide mb-1">Ποσοστό πληρωμής</p>
          <p class="text-2xl font-black text-gray-50">
            {{ stats.total_bills > 0 ? Math.round(stats.total_paid / stats.total_bills * 100) : 0 }}%
          </p>
        </div>
      </div>

      <!-- Tabs -->
      <div class="flex gap-1 mb-4 bg-white/[0.03] rounded-xl p-1 w-fit border border-white/[0.06]">
        <button
          v-for="tab in [{ key: 'overview', label: 'Επισκόπηση' }, { key: 'users', label: 'Χρήστες' }, { key: 'agent', label: 'Agent Jobs' }]"
          :key="tab.key"
          @click="activeTab = tab.key as any"
          class="px-4 py-1.5 rounded-lg text-sm font-medium transition-colors"
          :class="activeTab === tab.key ? 'bg-violet-600 text-white' : 'text-gray-400 hover:text-gray-300'"
        >
          {{ tab.label }}
        </button>
      </div>

      <!-- Overview: rate limits info -->
      <div v-if="activeTab === 'overview'" class="space-y-4">
        <div class="bg-white/[0.04] rounded-xl border border-white/[0.08] p-5">
          <h3 class="text-sm font-semibold text-gray-300 mb-3">Rate Limits (ανά χρήστη)</h3>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div class="bg-white/[0.03] rounded-lg px-4 py-3 border border-white/[0.05]">
              <p class="text-xs text-gray-500 mb-1">API (γενικά)</p>
              <p class="text-sm font-semibold text-gray-200">120 req/min</p>
              <p class="text-xs text-gray-500 mt-0.5">Token bucket · refill 2 req/sec</p>
            </div>
            <div class="bg-white/[0.03] rounded-lg px-4 py-3 border border-white/[0.05]">
              <p class="text-xs text-gray-500 mb-1">Agent (AI pay)</p>
              <p class="text-sm font-semibold text-gray-200">5 req/min</p>
              <p class="text-xs text-gray-500 mt-0.5">Token bucket · refill 1 req/12sec</p>
            </div>
          </div>
        </div>

        <div class="bg-white/[0.04] rounded-xl border border-white/[0.08] p-5">
          <h3 class="text-sm font-semibold text-gray-300 mb-3">Cloud Run Config</h3>
          <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
            <div class="bg-white/[0.03] rounded-lg px-4 py-3 border border-white/[0.05]">
              <p class="text-xs text-gray-500 mb-1">Min instances</p>
              <p class="text-sm font-semibold text-gray-200">1</p>
            </div>
            <div class="bg-white/[0.03] rounded-lg px-4 py-3 border border-white/[0.05]">
              <p class="text-xs text-gray-500 mb-1">Max instances</p>
              <p class="text-sm font-semibold text-gray-200">20</p>
            </div>
            <div class="bg-white/[0.03] rounded-lg px-4 py-3 border border-white/[0.05]">
              <p class="text-xs text-gray-500 mb-1">Concurrency</p>
              <p class="text-sm font-semibold text-gray-200">80 req/instance</p>
            </div>
            <div class="bg-white/[0.03] rounded-lg px-4 py-3 border border-white/[0.05]">
              <p class="text-xs text-gray-500 mb-1">Timeout</p>
              <p class="text-sm font-semibold text-gray-200">600s</p>
            </div>
          </div>
        </div>
      </div>

      <!-- Users tab -->
      <div v-else-if="activeTab === 'users'" class="bg-white/[0.04] rounded-xl border border-white/[0.08] overflow-hidden">
        <div class="overflow-x-auto">
          <table class="w-full text-sm">
            <thead>
              <tr class="border-b border-white/[0.06]">
                <th class="text-left px-4 py-3 text-xs font-semibold text-gray-500 uppercase tracking-wide">Χρήστης</th>
                <th class="text-right px-4 py-3 text-xs font-semibold text-gray-500 uppercase tracking-wide">Λογαριασμοί</th>
                <th class="text-right px-4 py-3 text-xs font-semibold text-gray-500 uppercase tracking-wide">Πληρωμένοι</th>
                <th class="text-right px-4 py-3 text-xs font-semibold text-gray-500 uppercase tracking-wide">Απλήρωτοι</th>
                <th class="text-right px-4 py-3 text-xs font-semibold text-gray-500 uppercase tracking-wide">Agent</th>
                <th class="text-right px-4 py-3 text-xs font-semibold text-gray-500 uppercase tracking-wide">Τελευταίος</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="u in users"
                :key="u.user_id"
                class="border-b border-white/[0.04] hover:bg-white/[0.02] transition-colors"
              >
                <td class="px-4 py-3">
                  <div class="text-sm text-gray-200">{{ u.email || '—' }}</div>
                  <div class="font-mono text-xs text-gray-500">{{ u.user_id.slice(0, 12) }}…</div>
                </td>
                <td class="px-4 py-3 text-right font-semibold text-gray-200">{{ u.bills }}</td>
                <td class="px-4 py-3 text-right text-emerald-400">{{ u.paid }}</td>
                <td class="px-4 py-3 text-right text-orange-400">{{ u.unpaid }}</td>
                <td class="px-4 py-3 text-right text-violet-400">{{ u.agent_jobs }}</td>
                <td class="px-4 py-3 text-right text-gray-500 text-xs">{{ fmtDate(u.last_bill) }}</td>
              </tr>
            </tbody>
          </table>
          <p v-if="users.length === 0" class="text-center text-gray-500 py-8 text-sm">Δεν υπάρχουν χρήστες.</p>
        </div>
      </div>

      <!-- Agent jobs tab -->
      <div v-else-if="activeTab === 'agent'" class="space-y-2">
        <p v-if="agentJobs.length === 0" class="text-center text-gray-500 py-8 text-sm bg-white/[0.04] rounded-xl border border-white/[0.08]">
          Δεν υπάρχουν agent jobs.
        </p>

        <div
          v-for="j in agentJobs"
          :key="j.id"
          class="bg-white/[0.04] rounded-xl border border-white/[0.08] overflow-hidden"
        >
          <!-- Job header row -->
          <button
            class="w-full flex items-center gap-3 px-4 py-3 hover:bg-white/[0.03] transition-colors text-left"
            @click="toggleJob(j.id)"
          >
            <!-- Status badge -->
            <span class="text-xs font-semibold px-2 py-0.5 rounded-full border" :class="statusBg(j.status)">
              {{ j.status }}
            </span>
            <!-- Provider + amount -->
            <span class="text-sm font-semibold text-gray-200 flex-1">
              {{ j.provider_name || '—' }}
              <span v-if="j.amount" class="text-gray-400 font-normal ml-1">{{ fmtEur(j.amount) }}</span>
            </span>
            <!-- Date -->
            <span class="text-xs text-gray-500 hidden sm:block">{{ fmtDateTime(j.created_at) }}</span>
            <!-- User ID -->
            <span class="font-mono text-xs text-gray-600 hidden md:block">{{ j.user_id.slice(0, 10) }}…</span>
            <!-- Event count -->
            <span class="text-xs text-gray-600">{{ j.events?.length ?? 0 }} events</span>
            <!-- Chevron -->
            <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="currentColor"
              class="w-4 h-4 text-gray-500 transition-transform shrink-0"
              :class="expandedJob === j.id ? 'rotate-180' : ''"
            >
              <path fill-rule="evenodd" d="M5.22 8.22a.75.75 0 0 1 1.06 0L10 11.94l3.72-3.72a.75.75 0 1 1 1.06 1.06l-4.25 4.25a.75.75 0 0 1-1.06 0L5.22 9.28a.75.75 0 0 1 0-1.06Z" clip-rule="evenodd" />
            </svg>
          </button>

          <!-- Expanded event log -->
          <div v-if="expandedJob === j.id" class="border-t border-white/[0.06] px-4 py-3 space-y-1.5">
            <!-- Meta -->
            <div class="flex flex-wrap gap-4 text-xs text-gray-500 mb-3 pb-2 border-b border-white/[0.05]">
              <span>ID: <span class="font-mono text-gray-400">{{ j.id }}</span></span>
              <span>Bill: <span class="font-mono text-gray-400">{{ j.bill_id || '—' }}</span></span>
              <span>Start: <span class="text-gray-400">{{ fmtDateTime(j.created_at) }}</span></span>
              <span>End: <span class="text-gray-400">{{ fmtDateTime(j.updated_at) }}</span></span>
            </div>

            <!-- Events -->
            <div v-if="!j.events || j.events.length === 0" class="text-xs text-gray-500 italic">
              Δεν υπάρχουν αποθηκευμένα events.
            </div>
            <div
              v-for="(ev, idx) in j.events"
              :key="idx"
              class="flex gap-2 items-start text-xs"
            >
              <span class="shrink-0 w-5 text-center">{{ eventIcon(ev.type) }}</span>
              <span class="text-gray-600 shrink-0 w-20 font-mono">{{ ev.ts ? new Date(ev.ts).toLocaleTimeString('el-GR', { hour: '2-digit', minute: '2-digit', second: '2-digit' }) : '' }}</span>
              <span class="font-mono text-gray-500 shrink-0 w-24">{{ ev.type }}</span>
              <span :class="eventColor(ev.type)" class="flex-1 break-words">{{ ev.message }}</span>
              <a v-if="ev.ref" :href="ev.ref" target="_blank" class="text-blue-400 hover:underline shrink-0">↗</a>
            </div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
