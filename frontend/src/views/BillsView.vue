<script setup lang="ts">
import { ref, onMounted, onUnmounted, computed, unref, watch, nextTick } from 'vue'
import { useBillsStore } from '@/stores/bills'
import { useCardsStore } from '@/stores/cards'
import { useMembersStore } from '@/stores/members'
import { useConfirm } from '@/composables/useConfirm'
import { useToast } from '@/composables/useToast'
import { useLocale } from '@/composables/useLocale'
import { useReceiptUpload } from '@/composables/useReceiptUpload'
import SwipeRow from '@/components/SwipeRow.vue'
import { usePaySheet } from '@/composables/usePaySheet'
import { formatDate, formatAmount, statusLabel, statusClass, monthLabel, currentMonth } from '@/utils/format'
import { detectProviderFromEmail } from '@/utils/emailPatterns'
import api from '@/api/client'
import GmailScanModal from '@/components/GmailScanModal.vue'
import AgentPayModal from '@/components/AgentPayModal.vue'
import type { Bill, BillStatus, ProviderCategory } from '@/types'
import QRCode from 'qrcode'
import { useRoute, useRouter } from 'vue-router'

const route = useRoute()
const router = useRouter()
const { toast } = useToast()
const { confirm } = useConfirm()
const { t, locale } = useLocale()

const store = useBillsStore()
const cardsStore = useCardsStore()
const membersStore = useMembersStore()

const showModal = ref(false)
const showGmailModal = ref(false)
const editingBill = ref<string | null>(null)
const filterStatus = ref<BillStatus | 'all'>('all')
const filterMember = ref<string>('all')
const filterMonth = ref<string>(currentMonth())
const { openPay, openHistory, openStandingOrder } = usePaySheet()

// AI agent reported a confirmed payment: full amount → paid, less → partial
async function onAgentPaid(id: string, amount: number) {
  showAgentModal.value = false
  const bill = unref(store.bills).find(b => b.id === id)
  const total = (bill?.paid_amount || 0) + amount
  if (!bill || total >= bill.amount - 0.005) await store.markPaid(id)
  else await store.markPartialPaid(id, total)
}

// Standing order on/off, applied to every unpaid bill of the same provider
async function toggleStandingOrder(bill: Bill) {
  const next = !bill.auto_pay
  if (next) { openStandingOrder(bill); return }
  try {
    const res = await store.setStandingOrder(bill.id, next)
    const n = res.updated_ids?.length ?? 1
    toast(next
      ? `Πάγια εντολή ενεργή${n > 1 ? ` (${n} λογαριασμοί)` : ''}`
      : `Η πάγια εντολή απενεργοποιήθηκε${n > 1 ? ` (${n} λογαριασμοί)` : ''}`, 'success')
  } catch {
    toast('Δεν ήταν δυνατή η αλλαγή της πάγιας εντολής', 'error')
  }
}
const selected = ref<Set<string>>(new Set())
const saving = ref(false)
const viewMode = ref<'list' | 'history' | 'calendar'>('list')
const filterOpen = ref(false)
const selectionMode = ref(false)

const scanning = ref(false)
const scanError = ref('')
const fileInput = ref<HTMLInputElement | null>(null)
const dateFrom = ref('')
const dateTo = ref('')
const copiedId = ref<string | null>(null)

const showMoreMenu = ref(false)
const csvImportRef = ref<HTMLInputElement | null>(null)
const csvExporting = ref(false)
const csvImporting = ref(false)

async function exportBillsCSV() {
  csvExporting.value = true
  try {
    const res = await api.get('/data/export/bills', { responseType: 'blob' })
    const url = URL.createObjectURL(new Blob([res.data], { type: 'text/csv' }))
    const a = document.createElement('a'); a.href = url; a.download = 'bills.csv'; a.click()
    URL.revokeObjectURL(url)
    toast(locale.value === 'el' ? 'Εξαγωγή ολοκληρώθηκε' : 'Export complete', 'success')
  } catch { toast('Σφάλμα εξαγωγής', 'error') }
  finally { csvExporting.value = false }
}

async function onBillsCSVImport(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (!file) return
  csvImporting.value = true
  try {
    const form = new FormData(); form.append('file', file)
    const res = await api.post('/data/import/bills', form, { headers: { 'Content-Type': 'multipart/form-data' } })
    const { bills_created, skipped } = res.data
    toast(`Εισήχθησαν ${bills_created} λογαριασμοί${skipped ? ` (παραλείφθηκαν ${skipped})` : ''}`, 'success')
    store.fetchBills()
  } catch (err: any) { toast(err.response?.data?.error || 'Σφάλμα εισαγωγής', 'error') }
  finally { csvImporting.value = false; if (csvImportRef.value) csvImportRef.value.value = '' }
}
const showEmailInput = ref(false)
const emailContent = ref('')
const parsingEmail = ref(false)
const emailError = ref('')

const qrBill = ref<Bill | null>(null)
const qrDataUrl = ref('')
const hasWebShare = typeof navigator !== 'undefined' && 'share' in navigator
const agentBill = ref<Bill | null>(null)
const showAgentModal = ref(false)

const openActionMenuId = ref<string | null>(null)
function closeActionMenus() { openActionMenuId.value = null }

const loadingMore = ref(false)
async function loadMoreBills() {
  if (loadingMore.value) return
  loadingMore.value = true
  try {
    await store.loadMoreBills()
  } finally {
    loadingMore.value = false
  }
}

// Feature 4: QR scan from image
const qrScanInput = ref<HTMLInputElement | null>(null)
const qrScanning = ref(false)
const qrScanError = ref('')

// Feature 5: Camera QR scan
const cameraModal = ref(false)
const cameraVideoEl = ref<HTMLVideoElement | null>(null)
const cameraStreamRef = ref<MediaStream | null>(null)
const cameraScanError = ref('')
const cameraActive = ref(false)
let cameraLoopId: ReturnType<typeof setInterval> | null = null

// Copy-month modal
const showCopyModal = ref(false)
const copyFromMonth = ref('')
const copyToMonth = ref('')
const copySelectedIds = ref<Set<string>>(new Set())
const copyLoading = ref(false)

const copySourceBills = computed(() => {
  if (!copyFromMonth.value) return []
  const all = Array.isArray(store.bills) ? (store.bills as import('@/types').Bill[]) : []
  return all.filter(b => b.due_date.slice(0, 7) === copyFromMonth.value)
})

function openCopyModal() {
  const now = new Date()
  const thisMonth = now.toISOString().slice(0, 7)

  // "To" = the month the user is currently viewing (or current month)
  copyToMonth.value = filterMonth.value !== 'all' ? filterMonth.value : thisMonth

  // "From" = previous month of the destination
  const [y, m] = copyToMonth.value.split('-').map(Number)
  const prev = new Date(y!, m! - 1, 1)
  prev.setMonth(prev.getMonth() - 1)
  copyFromMonth.value = prev.toISOString().slice(0, 7)

  copySelectedIds.value = new Set()
}

watch(showCopyModal, (v) => { if (v) openCopyModal() })

// When source month changes, reset selections only
watch(copyFromMonth, () => { copySelectedIds.value = new Set() })

// Auto-fill notes/payment_code/payment_url from latest bill of same provider
watch(() => form.value.user_provider_id, (id) => {
  if (editingBill.value || !id) return
  const latest = [...(unref(store.bills) ?? [])]
    .filter(b => b.user_provider_id === id)
    .sort((a, b) => new Date(b.due_date).getTime() - new Date(a.due_date).getTime())[0]
  if (!latest) return
  if (!form.value.payment_code && latest.payment_code) form.value.payment_code = latest.payment_code
  if (!form.value.payment_url && latest.payment_url) form.value.payment_url = latest.payment_url
  if (!form.value.notes && latest.notes) form.value.notes = latest.notes
})

function toggleCopyId(id: string) {
  const s = new Set(copySelectedIds.value)
  if (s.has(id)) s.delete(id)
  else s.add(id)
  copySelectedIds.value = s
}

function toggleAllCopy() {
  if (copySelectedIds.value.size === copySourceBills.value.length) {
    copySelectedIds.value = new Set()
  } else {
    copySelectedIds.value = new Set(copySourceBills.value.map(b => b.id))
  }
}

async function confirmCopy() {
  if (copySelectedIds.value.size === 0 || !copyToMonth.value || !copyFromMonth.value) return
  copyLoading.value = true
  try {
    const ids = [...copySelectedIds.value]
    await store.copyMonth(copyFromMonth.value, copyToMonth.value, ids)
    toast(
      locale.value === 'el'
        ? `${ids.length} λογαριασμοί αντιγράφηκαν στον ${monthLabel(copyToMonth.value)}`
        : `${ids.length} bills copied to ${monthLabel(copyToMonth.value)}`,
      'success',
    )
    showCopyModal.value = false
  } finally {
    copyLoading.value = false
  }
}

// Receipt attachments
const { uploading: receiptUploading, upload: uploadReceipt, remove: removeReceiptFile } = useReceiptUpload()
const receiptInputs = ref<Record<string, HTMLInputElement | null>>({})
const previewUrl = ref<string | null>(null)

async function onReceiptSelected(bill: Bill, e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (!file) return
  try {
    const url = await uploadReceipt(bill.id, file)
    await store.updateBill(bill.id, { attachment_url: url })
    toast(locale.value === 'el' ? 'Το αρχείο ανέβηκε' : 'File uploaded', 'success')
  } catch {
    toast(locale.value === 'el' ? 'Σφάλμα ανεβάσματος' : 'Upload failed', 'error')
  }
  ;(e.target as HTMLInputElement).value = ''
}

async function deleteAttachment(bill: Bill) {
  if (!bill.attachment_url) return
  await removeReceiptFile(bill.attachment_url)
  await store.updateBill(bill.id, { attachment_url: '' })
}

const notifSupported = ref('Notification' in window)
const notifDismissed = ref(localStorage.getItem('notif_dismissed') === '1')
const notifGranted = ref('Notification' in window && Notification.permission === 'granted')

// Feature 3: Grouping (none / category / member)
const groupMode = ref<'none' | 'category' | 'member'>('none')

const CATEGORY_LABELS: Record<string, string> = {
  energy: 'Ρεύμα', water: 'Νερό', telecom: 'Τηλεπικοινωνίες',
  streaming: 'Streaming', subscription: 'Συνδρομές', housing: 'Στέγαση',
  finance: 'Χρηματοοικονομικά', car: 'Αυτοκίνητο', other: 'Άλλα',
}
const CATEGORY_ICONS: Record<string, string> = {
  energy: '⚡', water: '💧', telecom: '📡', streaming: '🎬',
  subscription: '📦', housing: '🏠', finance: '💳', car: '🚗', other: '📋',
}
const CATEGORY_ORDER: ProviderCategory[] = ['energy', 'water', 'telecom', 'streaming', 'subscription', 'housing', 'finance', 'car', 'other']
const collapsedCategories = ref<Set<string>>(new Set())

// Feature 1: Calendar
const calendarMonth = ref(new Date().toISOString().slice(0, 7))
const selectedCalendarDay = ref<number | null>(null)

const form = ref({
  user_provider_id: '',
  member_id: '',
  amount: '',
  due_date: '',
  issued_date: '',
  notes: '',
  payment_code: '',
  payment_url: '',
  recurring: false,
  paid_by_member_id: '',
  split_member_ids: [] as string[],
  auto_pay: false,
})

// ── Computed ──────────────────────────────────────────────────────────────────

const billsByMonth = computed(() => {
  const all = [...(unref(store.bills) ?? [])]
  all.sort((a, b) => new Date(b.due_date).getTime() - new Date(a.due_date).getTime())
  const groups: Record<string, typeof all> = {}
  for (const b of all) {
    const key = b.due_date.slice(0, 7)
    if (!groups[key]) groups[key] = []
    groups[key].push(b)
  }
  return Object.entries(groups).sort((a, b) => b[0].localeCompare(a[0]))
})

const priceAlerts = computed(() => {
  const all = unref(store.bills)
  if (!Array.isArray(all)) return new Map<string, number>()
  const byProvider = new Map<string, typeof all>()
  for (const b of all) {
    const pid = b.user_provider_id
    if (!pid) continue
    if (!byProvider.has(pid)) byProvider.set(pid, [])
    byProvider.get(pid)!.push(b)
  }
  const alerts = new Map<string, number>()
  for (const [, bills] of byProvider) {
    const sorted = [...bills].sort((a, b) => new Date(b.due_date).getTime() - new Date(a.due_date).getTime())
    if (sorted.length < 2) continue
    const latest = sorted[0]!
    const prev = sorted[1]!
    if (latest.amount > prev.amount * 1.1) alerts.set(latest.id, prev.amount)
  }
  return alerts
})

const activeFilterCount = computed(() => {
  let n = 0
  if (filterMonth.value !== 'all') n++
  if (filterMember.value !== 'all') n++
  if (dateFrom.value || dateTo.value) n++
  return n
})

const availableMonths = computed(() => {
  const all = unref(store.bills)
  if (!Array.isArray(all)) return []
  const months = [...new Set(all.map(b => b.due_date.slice(0, 7)))]
  return months.sort((a, b) => b.localeCompare(a))
})

const filteredBills = computed(() => {
  let all = unref(store.bills)
  if (!Array.isArray(all)) return []
  if (filterStatus.value !== 'all') all = all.filter(b => b.status === filterStatus.value)
  if (filterMember.value !== 'all') {
    if (filterMember.value === 'none') all = all.filter(b => !b.member_id)
    else all = all.filter(b => b.member_id === filterMember.value)
  }
  if (filterMonth.value !== 'all') {
    all = all.filter(b => b.due_date.slice(0, 7) === filterMonth.value)
  } else {
    if (dateFrom.value) {
      const from = new Date(dateFrom.value)
      all = all.filter(b => new Date(b.due_date) >= from)
    }
    if (dateTo.value) {
      const to = new Date(dateTo.value)
      to.setHours(23, 59, 59, 999)
      all = all.filter(b => new Date(b.due_date) <= to)
    }
  }
  return all.sort((a, b) => new Date(a.due_date).getTime() - new Date(b.due_date).getTime())
})

// Monthly totals summary
const monthlyStats = computed(() => {
  const bills = filteredBills.value
  const total = bills.reduce((s, b) => s + b.amount, 0)
  const paid = bills.filter(b => b.status === 'paid').reduce((s, b) => s + b.amount, 0)
  const overdue = bills.filter(b => b.status === 'overdue').reduce((s, b) => s + b.amount, 0)
  const pending = bills.filter(b => b.status === 'pending').reduce((s, b) => s + b.amount, 0)
  const paidPct = total > 0 ? (paid / total) * 100 : 0
  const paidCount = bills.filter(b => b.status === 'paid').length
  const unpaidCount = bills.filter(b => b.status !== 'paid').length
  return { total, paid, overdue, pending, paidPct, count: bills.length, paidCount, unpaidCount }
})

// Feature 2: Due soon
const dueSoonBills = computed(() => {
  const today = new Date()
  today.setHours(0, 0, 0, 0)
  const cutoff = new Date(today)
  cutoff.setDate(cutoff.getDate() + 5)
  let all = unref(store.bills) ?? []
  if (filterMember.value !== 'all') {
    if (filterMember.value === 'none') all = all.filter(b => !b.member_id)
    else all = all.filter(b => b.member_id === filterMember.value)
  }
  return all
    .filter(b => {
      if (b.status === 'paid') return false
      const due = new Date(b.due_date)
      due.setHours(0, 0, 0, 0)
      return due <= cutoff
    })
    .sort((a, b) => new Date(a.due_date).getTime() - new Date(b.due_date).getTime())
})

// Feature 3: Grouped display items (category or member)
interface DisplayItem {
  key: string
  isHeader: boolean
  headerType: 'category' | 'member' | ''
  groupKey: string
  label: string
  icon: string
  color: string
  count: number
  total: number
  bill?: Bill
}

const displayItems = computed((): DisplayItem[] => {
  const blank = (b: Bill): DisplayItem => ({ key: b.id, isHeader: false, headerType: '', groupKey: '', label: '', icon: '', color: '', count: 0, total: 0, bill: b })

  if (groupMode.value === 'category') {
    const groups = new Map<string, Bill[]>()
    for (const b of filteredBills.value) {
      const cat = (b.user_provider?.provider?.category as string) || 'other'
      if (!groups.has(cat)) groups.set(cat, [])
      groups.get(cat)!.push(b)
    }
    const items: DisplayItem[] = []
    for (const cat of CATEGORY_ORDER) {
      const bills = groups.get(cat)
      if (!bills) continue
      const total = bills.reduce((s, b) => s + b.amount, 0)
      items.push({ key: 'hdr-' + cat, isHeader: true, headerType: 'category', groupKey: cat, label: CATEGORY_LABELS[cat] ?? cat, icon: CATEGORY_ICONS[cat] ?? '📋', color: '', count: bills.length, total })
      if (!collapsedCategories.value.has(cat)) {
        for (const b of bills) items.push(blank(b))
      }
    }
    return items
  }

  if (groupMode.value === 'member') {
    const memberMap = new Map<string, Bill[]>()
    memberMap.set('__none__', [])
    for (const m of membersStore.members) memberMap.set(m.id, [])
    for (const b of filteredBills.value) {
      const key = b.member_id || '__none__'
      if (!memberMap.has(key)) memberMap.set(key, [])
      memberMap.get(key)!.push(b)
    }
    const items: DisplayItem[] = []
    // Known members first (in order), then no-member at end
    for (const m of membersStore.members) {
      const bills = memberMap.get(m.id) ?? []
      if (!bills.length) continue
      const total = bills.reduce((s, b) => s + b.amount, 0)
      items.push({ key: 'hdr-mbr-' + m.id, isHeader: true, headerType: 'member', groupKey: m.id, label: m.name, icon: '', color: m.color, count: bills.length, total })
      if (!collapsedCategories.value.has('mbr-' + m.id)) {
        for (const b of bills) items.push(blank(b))
      }
    }
    const noBills = memberMap.get('__none__') ?? []
    if (noBills.length) {
      const total = noBills.reduce((s, b) => s + b.amount, 0)
      items.push({ key: 'hdr-mbr-none', isHeader: true, headerType: 'member', groupKey: '__none__', label: 'Χωρίς μέλος', icon: '', color: '#6B7280', count: noBills.length, total })
      if (!collapsedCategories.value.has('mbr-__none__')) {
        for (const b of noBills) items.push(blank(b))
      }
    }
    return items
  }

  return filteredBills.value.map(blank)
})

// Feature 1: Calendar
const calendarMonthLabel = computed(() => {
  const [y, m] = calendarMonth.value.split('-').map(Number)
  return new Intl.DateTimeFormat('el-GR', { month: 'long', year: 'numeric' }).format(new Date(y!, m! - 1, 1))
})

interface CalendarCell { day: number; bills: Bill[] }
const calendarDays = computed((): (CalendarCell | null)[] => {
  const [year, month] = calendarMonth.value.split('-').map(Number)
  const firstDay = new Date(year!, month! - 1, 1)
  const lastDay = new Date(year!, month!, 0)
  const startDow = (firstDay.getDay() + 6) % 7

  const all = unref(store.bills) ?? []
  const billsByDay = new Map<number, Bill[]>()
  for (const b of all) {
    const d = new Date(b.due_date)
    if (d.getFullYear() === year && d.getMonth() === month! - 1) {
      const day = d.getDate()
      if (!billsByDay.has(day)) billsByDay.set(day, [])
      billsByDay.get(day)!.push(b)
    }
  }

  const cells: (CalendarCell | null)[] = []
  for (let i = 0; i < startDow; i++) cells.push(null)
  for (let d = 1; d <= lastDay.getDate(); d++) {
    cells.push({ day: d, bills: billsByDay.get(d) || [] })
  }
  return cells
})

const selectedDayBills = computed(() => {
  if (selectedCalendarDay.value === null) return []
  const cell = calendarDays.value.find(c => c?.day === selectedCalendarDay.value)
  return cell?.bills ?? []
})


// ── Functions ─────────────────────────────────────────────────────────────────

onMounted(async () => {
  document.addEventListener('click', closeActionMenus)
  const hasBills = store.bills.length > 0
  const hasProviders = store.userProviders.length > 0
  await Promise.all([
    hasBills ? Promise.resolve() : store.fetchBills(),
    hasProviders ? Promise.resolve() : store.fetchUserProviders(),
    membersStore.fetchMembers(),
    cardsStore.fetchCards(),
  ])
})

// /bills?new=1 opens the create form (used by the quick-add buttons)
watch(() => route.query.new, (v) => {
  if (!v) return
  openCreate()
  router.replace({ query: { ...route.query, new: undefined } })
}, { immediate: true })

// Prefill a new bill from the provider's most recent one
watch(() => form.value.user_provider_id, (id) => {
  if (editingBill.value || !id || !showModal.value) return
  const last = unref(store.bills)
    .filter(b => b.user_provider_id === id)
    .sort((a, b) => b.due_date.localeCompare(a.due_date))[0]
  // RF code: remembered on the provider, else the latest bill that had one
  if (!form.value.payment_code) {
    const up = unref(store.userProviders).find(p => p.id === id)
    const withRF = unref(store.bills)
      .filter(b => b.user_provider_id === id && b.payment_code)
      .sort((a, b) => b.due_date.localeCompare(a.due_date))[0]
    form.value.payment_code = up?.payment_code || withRF?.payment_code || ''
  }
  if (!last) return
  if (!form.value.amount) form.value.amount = String(last.amount)
  if (!form.value.due_date) {
    const next = new Date(last.due_date)
    const today = new Date()
    do { next.setMonth(next.getMonth() + 1) } while (next < today)
    form.value.due_date = next.toISOString().split('T')[0] ?? ''
  }
  if (!form.value.member_id && last.member_id) form.value.member_id = last.member_id
  if (!form.value.payment_url && last.payment_url) form.value.payment_url = last.payment_url
  form.value.recurring = last.recurring ?? form.value.recurring
  form.value.auto_pay = last.auto_pay ?? form.value.auto_pay
  if (form.value.split_member_ids.length === 0 && last.split_member_ids?.length) {
    form.value.split_member_ids = [...last.split_member_ids]
    form.value.paid_by_member_id = last.paid_by_member_id || ''
  }
})

function toggleSplitMember(id: string) {
  const ids = form.value.split_member_ids
  form.value.split_member_ids = ids.includes(id) ? ids.filter(x => x !== id) : [...ids, id]
}
function splitAll() {
  const all = membersStore.members.map(m => m.id)
  form.value.split_member_ids = form.value.split_member_ids.length === all.length ? [] : all
}

onUnmounted(() => {
  document.removeEventListener('click', closeActionMenus)
  stopCamera()
})

function clearDateFilter() {
  dateFrom.value = ''
  dateTo.value = ''
  filterMonth.value = 'all'
  filterMember.value = 'all'
  filterOpen.value = false
  clearSelection()
}

function setFilterMonth(month: string) {
  filterMonth.value = month
  dateFrom.value = ''
  dateTo.value = ''
  clearSelection()
}

function exitSelectionMode() {
  selectionMode.value = false
  selected.value = new Set()
}

function toggleSelect(id: string) {
  const s = new Set(selected.value)
  s.has(id) ? s.delete(id) : s.add(id)
  selected.value = s
}

function clearSelection() { selected.value = new Set() }

function toggleCategory(groupKey: string) {
  const s = new Set(collapsedCategories.value)
  s.has(groupKey) ? s.delete(groupKey) : s.add(groupKey)
  collapsedCategories.value = s
}

function cycleGroupMode() {
  collapsedCategories.value = new Set()
  if (groupMode.value === 'none') groupMode.value = 'category'
  else if (groupMode.value === 'category') groupMode.value = 'member'
  else groupMode.value = 'none'
}

function prevCalendarMonth() {
  const [y, m] = calendarMonth.value.split('-').map(Number)
  const d = new Date(y!, m! - 2, 1)
  calendarMonth.value = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`
  selectedCalendarDay.value = null
}

function nextCalendarMonth() {
  const [y, m] = calendarMonth.value.split('-').map(Number)
  const d = new Date(y!, m!, 1)
  calendarMonth.value = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`
  selectedCalendarDay.value = null
}

function isCalendarToday(day: number): boolean {
  const today = new Date()
  const [y, m] = calendarMonth.value.split('-').map(Number)
  return today.getFullYear() === y && today.getMonth() === m! - 1 && today.getDate() === day
}

function daysUntilDue(dateStr: string): number {
  const today = new Date()
  today.setHours(0, 0, 0, 0)
  const due = new Date(dateStr)
  due.setHours(0, 0, 0, 0)
  return Math.floor((due.getTime() - today.getTime()) / (1000 * 60 * 60 * 24))
}

async function bulkDelete() {
  const ids = [...selected.value]
  const msg = locale.value === 'en'
    ? `${ids.length} bills will be deleted. This cannot be undone.`
    : `Θα διαγραφούν ${ids.length} λογαριασμοί. Η ενέργεια δεν αναιρείται.`
  if (!await confirm({ message: msg })) return
  await store.bulkDeleteBills(ids)
  selected.value = new Set()
}

async function copyPaymentCode(code: string, id: string) {
  await navigator.clipboard.writeText(code)
  copiedId.value = id
  setTimeout(() => { copiedId.value = null }, 2000)
}

async function showQR(bill: Bill) {
  qrBill.value = bill
  const content = bill.payment_code || `${bill.user_provider?.nickname || bill.user_provider?.provider?.name || ''}`
  try {
    qrDataUrl.value = await QRCode.toDataURL(content, { width: 256, margin: 2, color: { dark: '#1f2937', light: '#f9fafb' } })
  } catch {
    qrDataUrl.value = ''
  }
}

async function payWithIRIS(bill: Bill) {
  await showQR(bill)
}

function tryIRISDeeplink(bill: Bill) {
  const code = bill.payment_code
  if (!code) return
  const amount = bill.amount.toFixed(2)
  const name = encodeURIComponent(bill.user_provider?.nickname || bill.user_provider?.provider?.name || '')
  const deeplink = `iris://payment?rf=${encodeURIComponent(code)}&amount=${amount}&currency=EUR&creditorName=${name}`
  const a = document.createElement('a')
  a.href = deeplink
  a.click()
}

async function sharePaymentCode(bill: Bill) {
  const code = bill.payment_code
  if (!code) return
  const name = bill.user_provider?.nickname || bill.user_provider?.provider?.name || ''
  const amount = bill.amount.toFixed(2)
  if (navigator.share) {
    try {
      await navigator.share({
        title: `Πληρωμή ${name}`,
        text: `Κωδικός RF: ${code}\nΠοσό: ${amount}€`,
      })
      return
    } catch { /* cancelled */ }
  }
  await copyPaymentCode(code, bill.id)
}

async function enableNotifications() {
  if (!notifSupported.value) return
  try {
    const permission = await Notification.requestPermission()
    if (permission === 'granted') {
      notifGranted.value = true
      notifDismissed.value = true
      localStorage.setItem('notif_dismissed', '1')
      toast(locale.value === 'en' ? 'Reminders enabled' : 'Υπενθυμίσεις ενεργοποιήθηκαν', 'success')
      try {
        const { requestNotificationToken } = await import('@/firebase')
        const token = await requestNotificationToken()
        if (token) await store.registerNotificationToken(token)
      } catch { /* silent */ }
    } else {
      toast(locale.value === 'en' ? 'Permission denied' : 'Απορρίφθηκε η άδεια ειδοποιήσεων', 'warning')
      notifDismissed.value = true
      localStorage.setItem('notif_dismissed', '1')
    }
  } catch {
    toast(locale.value === 'en' ? 'Notifications not supported' : 'Οι ειδοποιήσεις δεν υποστηρίζονται', 'error')
  }
}

function dismissNotifBanner() {
  notifDismissed.value = true
  localStorage.setItem('notif_dismissed', '1')
}

// Feature 5: Greek provider email pattern detection (shared utility)

async function parseEmail() {
  if (!emailContent.value.trim()) return
  const localDetected = detectProviderFromEmail(emailContent.value)
  parsingEmail.value = true
  emailError.value = ''
  try {
    const result = await store.parseEmail(emailContent.value)
    if (result.amount != null) form.value.amount = String(result.amount)
    if (result.due_date) form.value.due_date = result.due_date
    if (result.issued_date) form.value.issued_date = result.issued_date
    if (result.notes) form.value.notes = result.notes
    if (result.payment_code) form.value.payment_code = result.payment_code
    const providerName = result.provider_name || localDetected
    if (providerName) {
      const name = providerName.toLowerCase()
      const match = unref(store.userProviders).find(up =>
        (up.nickname || up.provider?.name || '').toLowerCase().includes(name) ||
        name.includes((up.nickname || up.provider?.name || '').toLowerCase())
      )
      if (match) form.value.user_provider_id = match.id
    }
    showEmailInput.value = false
    emailContent.value = ''
  } catch (e: unknown) {
    const error = (e as { response?: { data?: { error?: string } } })?.response?.data?.error
    emailError.value = error || (locale.value === 'en' ? 'Failed to parse email.' : 'Αποτυχία ανάλυσης email.')
  } finally {
    parsingEmail.value = false
  }
}

function openCreate() {
  editingBill.value = null
  form.value = { user_provider_id: '', member_id: '', amount: '', due_date: '', issued_date: '', notes: '', payment_code: '', payment_url: '', recurring: false, paid_by_member_id: '', split_member_ids: [], auto_pay: false }
  scanError.value = ''
  qrScanError.value = ''
  showModal.value = true
}

function openEdit(id: string) {
  const bill = unref(store.bills).find(b => b.id === id)
  if (!bill) return
  editingBill.value = id
  form.value = {
    user_provider_id: bill.user_provider_id,
    member_id: bill.member_id || '',
    amount: String(bill.amount),
    due_date: bill.due_date.split('T')[0] ?? '',
    issued_date: bill.issued_date ? bill.issued_date.split('T')[0] ?? '' : '',
    notes: bill.notes,
    payment_code: bill.payment_code || '',
    payment_url: bill.payment_url || '',
    recurring: bill.recurring ?? false,
    paid_by_member_id: bill.paid_by_member_id || '',
    split_member_ids: [...(bill.split_member_ids ?? [])],
    auto_pay: bill.auto_pay ?? false,
  }
  scanError.value = ''
  qrScanError.value = ''
  showModal.value = true
}

async function submitForm() {
  saving.value = true
  const payload = {
    user_provider_id: form.value.user_provider_id,
    member_id: form.value.member_id || undefined,
    amount: parseFloat(form.value.amount),
    due_date: new Date(form.value.due_date).toISOString(),
    issued_date: form.value.issued_date ? new Date(form.value.issued_date).toISOString() : undefined,
    notes: form.value.notes,
    payment_code: form.value.payment_code,
    payment_url: form.value.payment_url,
    // Splitting needs at least two people; otherwise clear it
    split_member_ids: form.value.split_member_ids.length >= 2 ? form.value.split_member_ids : [],
    paid_by_member_id: form.value.split_member_ids.length >= 2 ? (form.value.paid_by_member_id || form.value.member_id || '') : '',
    auto_pay: form.value.auto_pay,
  }
  try {
    if (editingBill.value) {
      await store.updateBill(editingBill.value, payload)
      toast(locale.value === 'en' ? 'Saved' : 'Αποθηκεύτηκε', 'success')
    } else {
      await store.createBill({ ...payload, recurring: form.value.recurring })
      toast(locale.value === 'en' ? 'Bill added' : 'Λογαριασμός προστέθηκε', 'success')
    }
    showModal.value = false
    await store.fetchBills()
  } finally {
    saving.value = false
  }
}

async function markPaid(id: string) {
  await store.markPaid(id)
  toast(locale.value === 'en' ? 'Paid ✓' : 'Πληρώθηκε ✓', 'success')
}

async function markUnpaid(id: string) {
  await store.markUnpaid(id)
  toast(locale.value === 'en' ? 'Undone' : 'Αναιρέθηκε', 'info')
}

const partialBillId = ref<string | null>(null)
const partialAmount = ref('')

function openPartialPay(bill: Bill) {
  partialBillId.value = bill.id
  partialAmount.value = bill.paid_amount > 0 ? String(bill.paid_amount) : ''
}

async function submitPartialPay() {
  if (!partialBillId.value) return
  const amt = parseFloat(partialAmount.value)
  if (!amt || amt <= 0) return
  await store.markPartialPaid(partialBillId.value, amt)
  toast(locale.value === 'en' ? 'Partial payment saved' : 'Μερική πληρωμή αποθηκεύτηκε', 'success')
  partialBillId.value = null
  partialAmount.value = ''
}

async function deleteBill(id: string) {
  const msg = locale.value === 'en' ? 'Bill will be permanently deleted.' : 'Ο λογαριασμός θα διαγραφεί οριστικά.'
  if (!await confirm({ message: msg })) return
  await store.deleteBill(id)
  selected.value.delete(id)
  toast(locale.value === 'en' ? 'Deleted' : 'Διαγράφηκε', 'warning')
}

function triggerScan() { fileInput.value?.click() }
function triggerQrScan() { qrScanInput.value?.click() }

async function onFileSelected(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  input.value = ''
  scanning.value = true
  scanError.value = ''
  try {
    const result = await store.scanBill(file)
    if (result.amount != null) form.value.amount = String(result.amount)
    if (result.due_date) form.value.due_date = result.due_date
    if (result.issued_date) form.value.issued_date = result.issued_date
    if (result.notes) form.value.notes = result.notes
    if (result.payment_code) form.value.payment_code = result.payment_code
    if (result.provider_name) {
      const name = result.provider_name.toLowerCase()
      const match = unref(store.userProviders).find(up =>
        (up.nickname || up.provider?.name || '').toLowerCase().includes(name) ||
        name.includes((up.nickname || up.provider?.name || '').toLowerCase())
      )
      if (match) form.value.user_provider_id = match.id
    }
  } catch (error: unknown) {
    const axiosError = error as { response?: { data?: { error?: string } } }
    scanError.value = axiosError.response?.data?.error || (locale.value === 'en' ? 'Failed to read bill.' : 'Αποτυχία ανάγνωσης λογαριασμού.')
  } finally {
    scanning.value = false
  }
}

// Feature 5: Camera QR scan
async function openCameraQr() {
  cameraScanError.value = ''
  qrScanError.value = ''
  cameraModal.value = true
  await nextTick()
  try {
    const stream = await navigator.mediaDevices.getUserMedia({
      video: { facingMode: { ideal: 'environment' }, width: { ideal: 1280 }, height: { ideal: 720 } }
    })
    cameraStreamRef.value = stream
    if (cameraVideoEl.value) {
      cameraVideoEl.value.srcObject = stream
      await cameraVideoEl.value.play()
      startCameraLoop()
    }
  } catch (err: unknown) {
    const e = err as { name?: string }
    cameraScanError.value = e?.name === 'NotAllowedError'
      ? (locale.value === 'el' ? 'Δεν επιτράπηκε πρόσβαση στην κάμερα.' : 'Camera access denied.')
      : (locale.value === 'el' ? 'Δεν βρέθηκε κάμερα.' : 'No camera found.')
    cameraModal.value = false
    qrScanError.value = cameraScanError.value
  }
}

function stopCamera() {
  if (cameraLoopId) { clearInterval(cameraLoopId); cameraLoopId = null }
  cameraStreamRef.value?.getTracks().forEach(t => t.stop())
  cameraStreamRef.value = null
  cameraModal.value = false
  cameraActive.value = false
}

async function startCameraLoop() {
  const jsQR = (await import('jsqr')).default
  cameraActive.value = true
  cameraLoopId = setInterval(() => {
    const video = cameraVideoEl.value
    if (!video || video.readyState < 2) return
    const canvas = document.createElement('canvas')
    canvas.width = video.videoWidth
    canvas.height = video.videoHeight
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    ctx.drawImage(video, 0, 0)
    const imageData = ctx.getImageData(0, 0, canvas.width, canvas.height)
    const code = jsQR(imageData.data, imageData.width, imageData.height)
    if (!code) return
    stopCamera()
    const raw = code.data
    const rfMatch = raw.match(/RF\d{2}[A-Z0-9]{1,21}/i)
    if (rfMatch) form.value.payment_code = rfMatch[0].toUpperCase()
    const amountMatch = raw.match(/(?:EUR|€|ΠΟΣΟ\s*:|AMOUNT\s*:?)\s*(\d+[.,]\d{2})/i)
    if (amountMatch) form.value.amount = amountMatch[1]!.replace(',', '.')
    const dateIso = raw.match(/(\d{4}-\d{2}-\d{2})/)
    if (dateIso) {
      form.value.due_date = dateIso[1]!
    } else {
      const dmy = raw.match(/(\d{2})\/(\d{2})\/(\d{4})/)
      if (dmy) form.value.due_date = `${dmy[3]}-${dmy[2]}-${dmy[1]}`
    }
    if (rfMatch || amountMatch) {
      toast(locale.value === 'el' ? 'QR διαβάστηκε!' : 'QR scanned!', 'success')
    } else {
      qrScanError.value = `QR: ${raw.slice(0, 80)}`
    }
  }, 250)
}

// Feature 4: QR code scan from image
async function onQrFileSelected(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  input.value = ''
  qrScanning.value = true
  qrScanError.value = ''
  scanError.value = ''
  try {
    const jsQR = (await import('jsqr')).default
    const bitmap = await createImageBitmap(file)
    const canvas = document.createElement('canvas')
    canvas.width = bitmap.width
    canvas.height = bitmap.height
    const ctx = canvas.getContext('2d')!
    ctx.drawImage(bitmap, 0, 0)
    const imageData = ctx.getImageData(0, 0, canvas.width, canvas.height)
    const code = jsQR(imageData.data, imageData.width, imageData.height)
    if (!code) {
      qrScanError.value = locale.value === 'el' ? 'Δεν βρέθηκε QR κώδικας στην εικόνα.' : 'No QR code found in image.'
      return
    }
    const raw = code.data
    const rfMatch = raw.match(/RF\d{2}[A-Z0-9]{1,21}/i)
    if (rfMatch) form.value.payment_code = rfMatch[0].toUpperCase()
    const amountMatch = raw.match(/(?:EUR|€|ΠΟΣΟ\s*:|AMOUNT\s*:?)\s*(\d+[.,]\d{2})/i)
    if (amountMatch) form.value.amount = amountMatch[1]!.replace(',', '.')
    const dateIso = raw.match(/(\d{4}-\d{2}-\d{2})/)
    if (dateIso) {
      form.value.due_date = dateIso[1]!
    } else {
      const dmy = raw.match(/(\d{2})\/(\d{2})\/(\d{4})/)
      if (dmy) form.value.due_date = `${dmy[3]}-${dmy[2]}-${dmy[1]}`
    }
    if (!rfMatch && !amountMatch) {
      qrScanError.value = `QR: ${raw.slice(0, 80)}`
    } else {
      toast(locale.value === 'el' ? 'QR διαβάστηκε επιτυχώς' : 'QR scanned successfully', 'success')
    }
  } catch {
    qrScanError.value = locale.value === 'el' ? 'Σφάλμα ανάγνωσης QR.' : 'Failed to read QR code.'
  } finally {
    qrScanning.value = false
  }
}
</script>

<template>
  <div class="md:max-w-3xl md:mx-auto">

    <!-- Notification banner -->
    <div
      v-if="notifSupported && !notifDismissed && !notifGranted"
      class="flex items-center justify-between gap-3 bg-accent-900/20 border border-accent-700/40 rounded-2xl px-4 py-3 mb-4 text-sm"
    >
      <span class="text-accent-300 text-sm">{{ t('bills.notif_banner') }}</span>
      <div class="flex gap-2 shrink-0">
        <button @click="enableNotifications" class="text-white bg-accent-600 hover:bg-accent-500 px-3 py-1.5 rounded-lg text-xs font-semibold transition-colors">
          {{ t('bills.enable_notif') }}
        </button>
        <button @click="dismissNotifBanner" class="text-gray-500 hover:text-gray-300 p-1 rounded-lg transition-colors">✕</button>
      </div>
    </div>

    <!-- ── Header ─────────────────────────────────────────────── -->
    <div class="mb-5">
      <!-- Row 1: title + new button -->
      <div class="flex items-center justify-between gap-3 mb-3">
        <h2 class="text-2xl font-black text-gray-50 tracking-tight">{{ t('bills.title') }}</h2>
        <button
          @click="openCreate"
          class="flex items-center gap-2 bg-gradient-to-r from-accent-600 to-accent2-600 hover:from-accent-500 hover:to-accent2-500 active:scale-[0.97] text-white text-sm font-bold px-4 py-2.5 rounded-xl transition-all shrink-0 shadow-sm shadow-accent-900/40"
        >
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2.5" stroke="currentColor" class="w-4 h-4">
            <path stroke-linecap="round" stroke-linejoin="round" d="M12 4.5v15m7.5-7.5h-15" />
          </svg>
          {{ locale === 'el' ? 'Νέος' : 'New' }}
        </button>
      </div>
      <!-- Row 2: List / Calendar / History toggle (full width) -->
      <div class="flex rounded-xl border border-white/[0.06] overflow-hidden bg-surface">
        <button
          @click="viewMode = 'list'; exitSelectionMode()"
          class="flex-1 text-xs font-semibold py-2.5 transition-colors"
          :class="viewMode === 'list' ? 'bg-white/[0.08] text-white' : 'text-gray-500 hover:text-gray-300'"
        >{{ t('bills.list_tab') }}</button>
        <button
          @click="viewMode = 'calendar'; exitSelectionMode()"
          class="flex-1 text-xs font-semibold py-2.5 transition-colors border-x border-white/[0.05]"
          :class="viewMode === 'calendar' ? 'bg-white/[0.08] text-white' : 'text-gray-500 hover:text-gray-300'"
        >{{ locale === 'el' ? 'Ημερολόγιο' : 'Calendar' }}</button>
        <button
          @click="viewMode = 'history'; exitSelectionMode()"
          class="flex-1 text-xs font-semibold py-2.5 transition-colors"
          :class="viewMode === 'history' ? 'bg-white/[0.08] text-white' : 'text-gray-500 hover:text-gray-300'"
        >{{ t('bills.history_tab') }}</button>
      </div>
    </div>

    <!-- ── History view ──────────────────────────────────────── -->
    <div v-if="viewMode === 'history'" class="space-y-3">
      <div v-if="store.loading" class="space-y-2">
        <div v-for="i in 3" :key="i" class="bg-surface rounded-2xl border border-white/[0.06] h-20 animate-pulse" />
      </div>
      <div v-else-if="billsByMonth.length === 0" class="text-center py-20 bg-surface/60 rounded-2xl border border-white/[0.06]">
        <p class="text-gray-500 text-sm">{{ t('bills.no_history') }}</p>
      </div>
      <div v-else v-for="([month, bills]) in billsByMonth" :key="month" class="bg-surface rounded-2xl border border-white/[0.06] overflow-hidden">
        <div class="flex items-center justify-between px-4 py-3 border-b border-white/[0.06] bg-white/[0.02]">
          <p class="text-xs font-bold text-gray-400 uppercase tracking-widest">{{ monthLabel(month) }}</p>
          <p class="text-sm font-bold text-gray-200">{{ formatAmount(bills.reduce((s, b) => s + b.amount, 0)) }}</p>
        </div>
        <div v-for="b in bills" :key="b.id" class="flex items-center gap-3 px-4 py-3.5 border-b border-white/[0.04] last:border-0 hover:bg-white/[0.02] transition-colors">
          <div class="w-9 h-9 rounded-xl flex items-center justify-center text-white text-xs font-bold shrink-0 shadow-sm"
            :style="{ backgroundColor: b.user_provider?.provider?.color || '#6B7280' }">
            {{ (b.user_provider?.nickname || b.user_provider?.provider?.name || '?').charAt(0) }}
          </div>
          <div class="flex-1 min-w-0">
            <p class="text-sm text-gray-200 truncate font-semibold">{{ b.user_provider?.nickname || b.user_provider?.provider?.name }}</p>
            <div class="flex items-center gap-2 mt-0.5">
              <span class="text-[11px] font-semibold px-1.5 py-0.5 rounded-full" :class="statusClass(b.status)">{{ statusLabel(b.status) }}</span>
              <span v-if="b.member_id && membersStore.members.find(m => m.id === b.member_id)"
                class="text-[11px] font-semibold px-1.5 py-0.5 rounded-full text-white"
                :style="{ backgroundColor: membersStore.members.find(m => m.id === b.member_id)!.color + 'cc' }">
                {{ membersStore.members.find(m => m.id === b.member_id)!.name }}
              </span>
            </div>
          </div>
          <span class="text-sm font-bold text-gray-100 shrink-0 tabular-nums">{{ formatAmount(b.amount) }}</span>
        </div>
      </div>
    </div>

    <!-- ── Calendar view ─────────────────────────────────────── -->
    <div v-if="viewMode === 'calendar'" class="space-y-3">
      <!-- Month navigation -->
      <div class="flex items-center justify-between bg-surface border border-white/[0.06] rounded-2xl px-4 py-3">
        <button
          @click="prevCalendarMonth"
          class="w-9 h-9 flex items-center justify-center rounded-xl hover:bg-white/[0.06] text-gray-400 hover:text-white transition-colors"
        >
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-5 h-5">
            <path stroke-linecap="round" stroke-linejoin="round" d="M15.75 19.5 8.25 12l7.5-7.5" />
          </svg>
        </button>
        <span class="text-sm font-bold text-white capitalize">{{ calendarMonthLabel }}</span>
        <button
          @click="nextCalendarMonth"
          class="w-9 h-9 flex items-center justify-center rounded-xl hover:bg-white/[0.06] text-gray-400 hover:text-white transition-colors"
        >
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-5 h-5">
            <path stroke-linecap="round" stroke-linejoin="round" d="m8.25 4.5 7.5 7.5-7.5 7.5" />
          </svg>
        </button>
      </div>

      <!-- Calendar grid -->
      <div class="bg-surface border border-white/[0.06] rounded-2xl p-3">
        <!-- Day headers -->
        <div class="grid grid-cols-7 mb-1">
          <div v-for="d in ['Δε','Τρ','Τε','Πε','Πα','Σά','Κυ']" :key="d"
            class="text-center text-[11px] font-bold text-gray-600 py-1.5">{{ d }}</div>
        </div>
        <!-- Day cells -->
        <div class="grid grid-cols-7 gap-0.5">
          <div
            v-for="(cell, i) in calendarDays"
            :key="i"
            class="aspect-square rounded-xl flex flex-col items-center justify-start pt-1.5 px-0.5 transition-colors"
            :class="[
              cell === null ? '' : cell.bills.length > 0
                ? 'cursor-pointer hover:bg-white/[0.06] active:bg-white/[0.08]'
                : '',
              cell && selectedCalendarDay === cell.day ? 'bg-accent-500/15 ring-1 ring-accent-500/40' : '',
              cell && isCalendarToday(cell.day) && selectedCalendarDay !== cell.day ? 'ring-1 ring-accent-400/40' : '',
            ]"
            @click="cell && cell.bills.length > 0 && (selectedCalendarDay = selectedCalendarDay === cell.day ? null : cell.day)"
          >
            <span
              v-if="cell"
              class="text-[12px] leading-none font-medium tabular-nums"
              :class="isCalendarToday(cell.day) ? 'text-accent-400 font-bold' : cell.bills.length > 0 ? 'text-gray-300' : 'text-gray-600'"
            >{{ cell.day }}</span>
            <div v-if="cell && cell.bills.length > 0" class="flex flex-wrap gap-[2px] justify-center mt-1">
              <div
                v-for="b in cell.bills.slice(0, 3)"
                :key="b.id"
                class="w-[5px] h-[5px] rounded-full"
                :style="{ backgroundColor: b.user_provider?.provider?.color || '#6B7280' }"
              />
              <span v-if="cell.bills.length > 3" class="text-[8px] text-gray-500 leading-none">+{{ cell.bills.length - 3 }}</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Legend -->
      <div class="flex items-center gap-3 px-1">
        <div class="flex items-center gap-1.5">
          <div class="w-2 h-2 rounded-full ring-1 ring-accent-400/60 bg-transparent" />
          <span class="text-[11px] text-gray-500">{{ locale === 'el' ? 'Σήμερα' : 'Today' }}</span>
        </div>
        <div class="flex items-center gap-1.5">
          <div class="w-2 h-2 rounded-full bg-gray-500" />
          <span class="text-[11px] text-gray-500">{{ locale === 'el' ? 'Έχει λογαριασμούς' : 'Has bills' }}</span>
        </div>
      </div>

      <!-- Selected day bill list -->
      <div v-if="selectedCalendarDay !== null && selectedDayBills.length > 0" class="space-y-2">
        <p class="text-xs font-bold text-gray-500 uppercase tracking-widest px-1">
          {{ locale === 'el' ? `${selectedCalendarDay} ${calendarMonthLabel}` : `${calendarMonthLabel} ${selectedCalendarDay}` }}
        </p>
        <div
          v-for="bill in selectedDayBills"
          :key="'cal-' + bill.id"
          class="flex items-center gap-3 bg-surface border border-white/[0.06] rounded-2xl px-4 py-3"
        >
          <div
            class="w-9 h-9 rounded-xl flex items-center justify-center text-white text-sm font-black shrink-0 shadow-md"
            :style="{ backgroundColor: bill.user_provider?.provider?.color || '#6B7280' }"
          >
            {{ (bill.user_provider?.nickname || bill.user_provider?.provider?.name || '?').charAt(0).toUpperCase() }}
          </div>
          <div class="flex-1 min-w-0">
            <p class="text-sm font-bold text-white truncate">{{ bill.user_provider?.nickname || bill.user_provider?.provider?.name }}</p>
            <span class="text-[10px] font-bold px-1.5 py-0.5 rounded-full" :class="statusClass(bill.status)">{{ statusLabel(bill.status) }}</span>
          </div>
          <span class="text-base font-black tabular-nums shrink-0" :class="bill.status === 'paid' ? 'text-gray-400' : 'text-white'">{{ formatAmount(bill.amount) }}</span>
          <button
            v-if="bill.status !== 'paid'"
            @click="markPaid(bill.id)"
            class="w-8 h-8 flex items-center justify-center rounded-xl shrink-0 transition-all"
            :class="bill.status === 'overdue'
              ? 'bg-red-500/10 border border-red-500/25 text-red-400 hover:bg-red-500/20'
              : 'bg-emerald-500/10 border border-emerald-500/25 text-emerald-400 hover:bg-emerald-500/20'"
          >
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2.5" stroke="currentColor" class="w-4 h-4">
              <path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" />
            </svg>
          </button>
        </div>
      </div>
    </div>

    <!-- ── List view ─────────────────────────────────────────── -->
    <template v-if="viewMode === 'list'">

      <!-- Row 1: Status chips + filter icon + group + select -->
      <div class="flex items-center gap-2 mb-2">
        <div class="flex gap-1.5 overflow-x-auto flex-1 pb-0.5 scrollbar-none">
          <button
            v-for="f in (['all', 'pending', 'overdue', 'partial', 'paid'] as const)"
            :key="f"
            @click="filterStatus = f; clearSelection()"
            class="whitespace-nowrap px-3.5 py-2 rounded-xl text-sm font-semibold transition-all shrink-0"
            :class="filterStatus === f ? {
              all: 'bg-accent-600 text-white shadow-sm shadow-accent-900/40',
              pending: 'bg-amber-500/20 text-amber-300 border border-amber-500/30',
              overdue: 'bg-red-500/20 text-red-300 border border-red-500/30',
              partial: 'bg-blue-500/20 text-blue-300 border border-blue-500/30',
              paid: 'bg-emerald-500/20 text-emerald-300 border border-emerald-500/30',
            }[f] : 'bg-surface text-gray-500 border border-white/[0.06] hover:border-white/[0.12] hover:text-gray-300'"
          >
            {{ f === 'all' ? t('bills.all_filter') : statusLabel(f) }}
          </button>
        </div>

        <!-- Filter toggle (always visible, shows active count) -->
        <button
          @click="filterOpen = !filterOpen"
          class="shrink-0 flex items-center justify-center w-10 h-10 rounded-xl border transition-all relative"
          :class="filterOpen || activeFilterCount > 0
            ? 'border-accent-500/40 bg-accent-500/10 text-accent-400'
            : 'border-white/[0.06] bg-surface text-gray-500 hover:text-gray-300 hover:border-white/[0.12]'"
          :title="locale === 'el' ? 'Φίλτρα' : 'Filters'"
        >
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4">
            <path stroke-linecap="round" stroke-linejoin="round" d="M10.5 6h9.75M10.5 6a1.5 1.5 0 1 1-3 0m3 0a1.5 1.5 0 1 0-3 0M3.75 6H7.5m3 12h9.75m-9.75 0a1.5 1.5 0 0 1-3 0m3 0a1.5 1.5 0 0 0-3 0m-3.75 0H7.5m9-6h3.75m-3.75 0a1.5 1.5 0 0 1-3 0m3 0a1.5 1.5 0 0 0-3 0m-9.75 0h9.75" />
          </svg>
          <span v-if="activeFilterCount > 0"
            class="absolute -top-1 -right-1 min-w-[16px] h-4 rounded-full bg-accent-500 border border-base text-[10px] font-bold text-white flex items-center justify-center px-0.5">
            {{ activeFilterCount }}
          </span>
        </button>

        <!-- More actions menu -->
        <div class="relative shrink-0">
          <button
            @click.stop="showMoreMenu = !showMoreMenu"
            class="flex items-center justify-center w-10 h-10 rounded-xl border transition-all"
            :class="showMoreMenu || groupMode !== 'none' || selectionMode
              ? 'border-accent-500/40 bg-accent-500/10 text-accent-400'
              : 'border-white/[0.06] bg-surface text-gray-500 hover:text-gray-300 hover:border-white/[0.12]'"
            :title="locale === 'el' ? 'Περισσότερες ενέργειες' : 'More actions'"
          >
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4">
              <path stroke-linecap="round" stroke-linejoin="round" d="M6.75 12a.75.75 0 1 1-1.5 0 .75.75 0 0 1 1.5 0ZM12.75 12a.75.75 0 1 1-1.5 0 .75.75 0 0 1 1.5 0ZM18.75 12a.75.75 0 1 1-1.5 0 .75.75 0 0 1 1.5 0Z" />
            </svg>
          </button>

          <!-- Close overlay (outside Transition so Vue 3 single-child rule is respected) -->
          <div v-if="showMoreMenu" class="fixed inset-0 z-20" @click="showMoreMenu = false" />

          <!-- Dropdown -->
          <Transition
            enter-active-class="transition-all duration-150 ease-out"
            enter-from-class="opacity-0 scale-95 -translate-y-1"
            enter-to-class="opacity-100 scale-100 translate-y-0"
            leave-active-class="transition-all duration-100 ease-in"
            leave-from-class="opacity-100 scale-100 translate-y-0"
            leave-to-class="opacity-0 scale-95 -translate-y-1"
          >
            <div
              v-if="showMoreMenu"
              class="absolute right-0 top-12 z-30 w-52 bg-surface border border-white/[0.08] rounded-2xl shadow-2xl overflow-hidden"
              @click.stop
            >
              <!-- Group by -->
              <div class="px-3 py-2 border-b border-white/[0.05]">
                <p class="text-[10px] font-bold text-gray-600 uppercase tracking-widest mb-1.5">{{ locale === 'el' ? 'Ομαδοποίηση' : 'Group by' }}</p>
                <div class="flex gap-1.5">
                  <button
                    v-for="g in (['none', 'category', 'member'] as const)"
                    :key="g"
                    @click="groupMode = g; showMoreMenu = false"
                    class="flex-1 py-1.5 rounded-lg text-xs font-semibold transition-colors"
                    :class="groupMode === g
                      ? g === 'none' ? 'bg-white/[0.08] text-white' : g === 'category' ? 'bg-accent-500/20 text-accent-300' : 'bg-emerald-500/20 text-emerald-300'
                      : 'text-gray-500 hover:text-gray-300 hover:bg-white/[0.04]'"
                  >
                    {{ g === 'none' ? (locale === 'el' ? 'Χωρίς' : 'None') : g === 'category' ? (locale === 'el' ? 'Κατηγ.' : 'Cat.') : (locale === 'el' ? 'Μέλος' : 'Member') }}
                  </button>
                </div>
              </div>

              <!-- Actions -->
              <div class="p-1.5 space-y-0.5">
                <button
                  @click="showCopyModal = true; showMoreMenu = false"
                  class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl text-sm text-gray-300 hover:bg-white/[0.05] hover:text-white transition-colors text-left"
                >
                  <svg xmlns="http://www.w3.org/2000/svg" class="w-4 h-4 text-accent2-400 shrink-0" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M15.75 17.25v3.375c0 .621-.504 1.125-1.125 1.125h-9.75a1.125 1.125 0 0 1-1.125-1.125V7.875c0-.621.504-1.125 1.125-1.125H6.75a9.06 9.06 0 0 1 1.5.124m7.5 10.376h3.375c.621 0 1.125-.504 1.125-1.125V11.25c0-4.46-3.243-8.161-7.5-8.876a9.06 9.06 0 0 0-1.5-.124H9.375c-.621 0-1.125.504-1.125 1.125v3.5m7.5 10.375H9.375a1.125 1.125 0 0 1-1.125-1.125v-9.25m12 6.625v-1.875a3.375 3.375 0 0 0-3.375-3.375h-1.5a1.125 1.125 0 0 1-1.125-1.125v-1.5a3.375 3.375 0 0 0-3.375-3.375H9.75" />
                  </svg>
                  {{ locale === 'el' ? 'Αντιγραφή μήνα' : 'Copy month' }}
                </button>
                <button
                  @click="showGmailModal = true; showMoreMenu = false"
                  class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl text-sm text-gray-300 hover:bg-white/[0.05] hover:text-white transition-colors text-left"
                >
                  <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4 text-red-400 shrink-0">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M21.75 6.75v10.5a2.25 2.25 0 0 1-2.25 2.25h-15a2.25 2.25 0 0 1-2.25-2.25V6.75m19.5 0A2.25 2.25 0 0 0 19.5 4.5h-15a2.25 2.25 0 0 0-2.25 2.25m19.5 0v.243a2.25 2.25 0 0 1-1.07 1.916l-7.5 4.615a2.25 2.25 0 0 1-2.36 0L3.32 8.91a2.25 2.25 0 0 1-1.07-1.916V6.75" />
                  </svg>
                  {{ locale === 'el' ? 'Σάρωση Gmail' : 'Scan Gmail' }}
                </button>
                <button
                  @click="selectionMode ? exitSelectionMode() : (selectionMode = true); showMoreMenu = false"
                  class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl text-sm transition-colors text-left"
                  :class="selectionMode ? 'text-accent-400 bg-accent-500/10' : 'text-gray-300 hover:bg-white/[0.05] hover:text-white'"
                >
                  <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4 shrink-0" :class="selectionMode ? 'text-accent-400' : 'text-gray-500'">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M9 12.75 11.25 15 15 9.75M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0Z" />
                  </svg>
                  {{ selectionMode ? (locale === 'el' ? 'Ακύρωση επιλογής' : 'Cancel select') : (locale === 'el' ? 'Επιλογή' : 'Select') }}
                </button>

                <!-- Divider -->
                <div class="mx-3 my-1 border-t border-white/[0.05]" />

                <!-- CSV Export -->
                <button
                  @click="exportBillsCSV(); showMoreMenu = false"
                  :disabled="csvExporting"
                  class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl text-sm text-gray-300 hover:bg-white/[0.05] hover:text-white transition-colors text-left disabled:opacity-50"
                >
                  <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4 text-emerald-400 shrink-0">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M3 16.5v2.25A2.25 2.25 0 0 0 5.25 21h13.5A2.25 2.25 0 0 0 21 18.75V16.5M16.5 12 12 16.5m0 0L7.5 12m4.5 4.5V3" />
                  </svg>
                  {{ csvExporting ? 'Εξαγωγή…' : (locale === 'el' ? 'Εξαγωγή CSV' : 'Export CSV') }}
                </button>

                <!-- CSV Import -->
                <button
                  @click="csvImportRef?.click(); showMoreMenu = false"
                  :disabled="csvImporting"
                  class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl text-sm text-gray-300 hover:bg-white/[0.05] hover:text-white transition-colors text-left disabled:opacity-50"
                >
                  <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4 text-emerald-400 shrink-0">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M3 16.5v2.25A2.25 2.25 0 0 0 5.25 21h13.5A2.25 2.25 0 0 0 21 18.75V16.5M16.5 12 12 16.5m0 0L7.5 12m4.5 4.5V3" />
                    <path stroke-linecap="round" stroke-linejoin="round" d="M12 3v13.5m0 0-4.5-4.5M12 16.5l4.5-4.5" />
                  </svg>
                  {{ csvImporting ? 'Εισαγωγή…' : (locale === 'el' ? 'Εισαγωγή CSV' : 'Import CSV') }}
                </button>
                <input ref="csvImportRef" type="file" accept=".csv" class="hidden" @change="onBillsCSVImport" />
              </div>
            </div>
          </Transition>
        </div>
      </div>

      <!-- Expandable filter panel: months + date range + members -->
      <Transition
        enter-active-class="transition-all duration-200 ease-out"
        enter-from-class="opacity-0 -translate-y-1"
        enter-to-class="opacity-100 translate-y-0"
        leave-active-class="transition-all duration-150 ease-in"
        leave-from-class="opacity-100 translate-y-0"
        leave-to-class="opacity-0 -translate-y-1"
      >
        <div v-if="filterOpen" class="mb-3 space-y-4 p-4 bg-surface rounded-2xl border border-white/[0.06]">

          <!-- Month chips -->
          <div v-if="availableMonths.length > 0">
            <p class="text-[10px] font-bold text-gray-600 uppercase tracking-widest mb-2">{{ locale === 'el' ? 'Μήνας' : 'Month' }}</p>
            <div class="flex gap-1.5 overflow-x-auto pb-0.5 scrollbar-none">
              <button @click="setFilterMonth('all')"
                class="whitespace-nowrap px-3 py-1.5 rounded-lg text-xs font-bold transition-all shrink-0"
                :class="filterMonth === 'all' ? 'bg-white/10 text-white border border-white/20' : 'text-gray-500 border border-white/[0.05] hover:border-white/[0.1] hover:text-gray-300'">
                {{ locale === 'el' ? 'Όλοι' : 'All' }}
              </button>
              <button v-for="month in availableMonths" :key="month" @click="setFilterMonth(month)"
                class="whitespace-nowrap px-3 py-1.5 rounded-lg text-xs font-bold transition-all shrink-0"
                :class="filterMonth === month ? 'bg-white/10 text-white border border-white/20' : 'text-gray-500 border border-white/[0.05] hover:border-white/[0.1] hover:text-gray-300'">
                {{ monthLabel(month) }}
              </button>
            </div>
          </div>

          <!-- Date range -->
          <div>
            <p class="text-[10px] font-bold text-gray-600 uppercase tracking-widest mb-2">{{ locale === 'el' ? 'Εύρος ημερομηνιών' : 'Date range' }}</p>
            <div class="grid grid-cols-2 gap-2">
              <input v-model="dateFrom" type="date" @change="filterMonth = 'all'; clearSelection()"
                class="w-full px-3 py-2.5 rounded-xl border border-white/[0.06] bg-white/[0.03] text-sm text-gray-400 focus:outline-none focus:ring-2 focus:ring-accent-500/60 focus:border-transparent transition-all [color-scheme:dark]"
                :class="dateFrom ? 'border-accent-500/40 text-gray-200' : ''" />
              <input v-model="dateTo" type="date" @change="filterMonth = 'all'; clearSelection()"
                class="w-full px-3 py-2.5 rounded-xl border border-white/[0.06] bg-white/[0.03] text-sm text-gray-400 focus:outline-none focus:ring-2 focus:ring-accent-500/60 focus:border-transparent transition-all [color-scheme:dark]"
                :class="dateTo ? 'border-accent-500/40 text-gray-200' : ''" />
            </div>
          </div>

          <!-- Member filter -->
          <div v-if="membersStore.members.length > 0">
            <p class="text-[10px] font-bold text-gray-600 uppercase tracking-widest mb-2">{{ locale === 'el' ? 'Μέλος' : 'Member' }}</p>
            <div class="flex gap-2 overflow-x-auto pb-0.5 scrollbar-none">
              <button @click="filterMember = 'all'; clearSelection()"
                class="whitespace-nowrap flex items-center gap-1.5 px-3 py-1.5 rounded-xl text-sm font-semibold transition-all shrink-0"
                :class="filterMember === 'all' ? 'bg-white/10 text-white border border-white/20' : 'text-gray-500 border border-white/[0.06] hover:border-white/[0.12] hover:text-gray-300'">
                {{ locale === 'el' ? 'Όλοι' : 'All' }}
              </button>
              <button v-for="m in membersStore.members" :key="m.id" @click="filterMember = m.id; clearSelection()"
                class="whitespace-nowrap flex items-center gap-1.5 px-3 py-1.5 rounded-xl text-sm font-semibold transition-all shrink-0 border"
                :class="filterMember === m.id ? 'text-white border-transparent' : 'text-gray-500 border-white/[0.06] hover:border-white/[0.12] hover:text-gray-300'"
                :style="filterMember === m.id ? { backgroundColor: m.color } : {}">
                <span class="w-2 h-2 rounded-full shrink-0" :style="{ backgroundColor: filterMember === m.id ? 'rgba(255,255,255,0.6)' : m.color }" />
                {{ m.name }}
              </button>
            </div>
          </div>

          <!-- Clear all -->
          <button v-if="activeFilterCount > 0" @click="clearDateFilter()"
            class="w-full py-2 rounded-xl border border-white/[0.06] text-sm text-gray-400 hover:text-gray-200 hover:border-white/[0.12] transition-colors font-semibold">
            {{ locale === 'el' ? 'Καθαρισμός φίλτρων' : 'Clear filters' }}
          </button>
        </div>
      </Transition>

      <!-- ── Due soon section ──────────────────────────────── -->
      <div
        v-if="filterStatus !== 'paid' && dueSoonBills.length > 0"
        class="mb-4"
      >
        <p class="text-[11px] font-bold text-amber-500/80 uppercase tracking-widest mb-2 px-0.5 flex items-center gap-1.5">
          <span>⚡</span>
          {{ locale === 'el' ? 'Λήγουν σύντομα' : 'Due soon' }}
        </p>
        <div class="space-y-2">
          <div
            v-for="bill in dueSoonBills"
            :key="'soon-' + bill.id"
            class="flex items-center gap-3 rounded-2xl border px-4 py-3 cursor-pointer"
            :class="bill.status === 'overdue'
              ? 'bg-red-950/25 border-red-500/20 hover:border-red-500/35'
              : daysUntilDue(bill.due_date) === 0
                ? 'bg-amber-950/30 border-amber-500/30 hover:border-amber-500/50'
                : 'bg-amber-950/15 border-amber-500/15 hover:border-amber-500/30'"
            @click="openEdit(bill.id)"
          >
            <div
              class="w-9 h-9 rounded-xl flex items-center justify-center text-white text-sm font-black shrink-0 shadow-sm"
              :style="{ backgroundColor: bill.user_provider?.provider?.color || '#6B7280' }"
            >
              {{ (bill.user_provider?.nickname || bill.user_provider?.provider?.name || '?').charAt(0).toUpperCase() }}
            </div>
            <div class="flex-1 min-w-0">
              <p class="text-sm font-bold text-white truncate">{{ bill.user_provider?.nickname || bill.user_provider?.provider?.name }}</p>
              <p class="text-[11px] font-semibold mt-0.5"
                :class="bill.status === 'overdue' ? 'text-red-400' : daysUntilDue(bill.due_date) === 0 ? 'text-amber-300' : 'text-amber-500/80'">
                {{ bill.status === 'overdue'
                  ? (locale === 'el' ? `Εκπρόθεσμος ${Math.abs(daysUntilDue(bill.due_date))}μ.` : `${Math.abs(daysUntilDue(bill.due_date))}d overdue`)
                  : daysUntilDue(bill.due_date) === 0
                    ? (locale === 'el' ? 'Λήγει σήμερα!' : 'Due today!')
                    : (locale === 'el' ? `Λήγει σε ${daysUntilDue(bill.due_date)} μέρες` : `Due in ${daysUntilDue(bill.due_date)}d`)
                }}
              </p>
            </div>
            <span class="text-base font-black tabular-nums text-white shrink-0">{{ formatAmount(bill.amount) }}</span>
            <button
              @click.stop="markPaid(bill.id)"
              class="w-8 h-8 flex items-center justify-center rounded-xl shrink-0 transition-all"
              :class="bill.status === 'overdue'
                ? 'bg-red-500/10 border border-red-500/25 text-red-400 hover:bg-red-500/20'
                : 'bg-emerald-500/10 border border-emerald-500/25 text-emerald-400 hover:bg-emerald-500/20'"
              :title="t('bills.mark_paid')"
            >
              <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2.5" stroke="currentColor" class="w-4 h-4">
                <path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" />
              </svg>
            </button>
          </div>
        </div>
        <div class="my-4 h-px bg-white/[0.04]" />
      </div>

      <!-- ── Monthly Summary Card ─────────────────────────── -->
      <div
        v-if="!store.loading && filteredBills.length > 0"
        class="mb-4 rounded-2xl overflow-hidden border border-accent-500/15 bg-gradient-to-br from-accent-950/40 via-accent2-950/20 to-surface"
      >
        <div class="px-4 py-4">
          <div class="flex items-start justify-between mb-3">
            <div>
              <p class="text-[11px] font-bold text-gray-500 uppercase tracking-widest mb-1">
                {{ filterMonth !== 'all' ? monthLabel(filterMonth) : (locale === 'el' ? 'Επιλεγμένη περίοδος' : 'Selected period') }}
              </p>
              <p class="text-[32px] font-black text-white tabular-nums leading-none">{{ formatAmount(monthlyStats.total) }}</p>
            </div>
            <div class="text-right">
              <p class="text-[11px] text-gray-600 font-semibold mb-1">{{ monthlyStats.paidCount }}/{{ monthlyStats.count }}</p>
              <p class="text-[11px] font-bold"
                :class="monthlyStats.paidPct === 100 ? 'text-emerald-400' : monthlyStats.overdue > 0 ? 'text-red-400' : 'text-amber-400'">
                {{ monthlyStats.paidPct === 100 ? (locale === 'el' ? 'Όλα πληρωμένα ✓' : 'All paid ✓') : `${monthlyStats.paidPct.toFixed(0)}%` }}
              </p>
            </div>
          </div>
          <!-- Progress bar -->
          <div class="h-1 rounded-full bg-white/[0.06] overflow-hidden mb-3">
            <div
              class="h-full rounded-full transition-all duration-700"
              :class="monthlyStats.paidPct === 100 ? 'bg-emerald-500' : monthlyStats.overdue > 0 ? 'bg-gradient-to-r from-emerald-500 via-amber-500 to-red-500' : 'bg-gradient-to-r from-emerald-500 to-accent-500'"
              :style="{ width: Math.max(monthlyStats.paidPct, 2) + '%' }"
            />
          </div>
          <!-- Stat pills -->
          <div class="flex gap-2 flex-wrap">
            <span v-if="monthlyStats.paid > 0" class="flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-emerald-500/10 border border-emerald-500/20 text-[11px] font-bold text-emerald-400">
              <span class="w-1.5 h-1.5 rounded-full bg-emerald-400 shrink-0" />
              {{ formatAmount(monthlyStats.paid) }}
            </span>
            <span v-if="monthlyStats.pending > 0" class="flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-amber-500/10 border border-amber-500/20 text-[11px] font-bold text-amber-400">
              <span class="w-1.5 h-1.5 rounded-full bg-amber-400 shrink-0" />
              {{ formatAmount(monthlyStats.pending) }}
            </span>
            <span v-if="monthlyStats.overdue > 0" class="flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-red-500/10 border border-red-500/20 text-[11px] font-bold text-red-400">
              <span class="w-1.5 h-1.5 rounded-full bg-red-400 shrink-0" />
              {{ formatAmount(monthlyStats.overdue) }}
            </span>
          </div>
        </div>
      </div>

      <!-- Loading skeletons -->
      <div v-if="store.loading" class="space-y-3">
        <div v-for="i in 4" :key="i" class="bg-surface rounded-2xl border border-white/[0.06] h-28 animate-pulse" />
      </div>

      <!-- Empty state -->
      <div v-else-if="filteredBills.length === 0" class="text-center py-20 bg-surface/60 rounded-2xl border border-white/[0.06]">
        <p class="text-gray-500 font-medium">{{ t('bills.no_bills') }}</p>
        <button @click="openCreate" class="mt-3 text-sm text-accent-400 hover:text-accent-300 transition-colors">
          {{ t('bills.add_first') }}
        </button>
      </div>

      <!-- ── Bill cards (flat or grouped) ────────────────── -->
      <div v-else class="space-y-1.5">
        <template v-for="item in displayItems" :key="item.key">

          <!-- Group header (category or member) -->
          <button
            v-if="item.isHeader"
            @click="toggleCategory(item.headerType === 'member' ? 'mbr-' + item.groupKey : item.groupKey)"
            class="w-full flex items-center justify-between py-2 px-1 mt-3 first:mt-0 rounded-xl hover:bg-white/[0.02] transition-colors"
          >
            <div class="flex items-center gap-2">
              <!-- Member avatar -->
              <template v-if="item.headerType === 'member'">
                <div
                  class="w-5 h-5 rounded-full shrink-0"
                  :style="{ backgroundColor: item.color }"
                />
              </template>
              <!-- Category icon -->
              <span v-else class="text-sm leading-none">{{ item.icon }}</span>
              <span class="text-xs font-bold uppercase tracking-wider"
                :style="item.headerType === 'member' ? { color: item.color } : {}"
                :class="item.headerType === 'category' ? 'text-gray-500' : ''"
              >{{ item.label }}</span>
              <span class="text-[11px] text-gray-600 tabular-nums">{{ item.count }}</span>
            </div>
            <div class="flex items-center gap-2">
              <span class="text-xs font-bold text-gray-500 tabular-nums">{{ formatAmount(item.total) }}</span>
              <svg
                xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2.5" stroke="currentColor"
                class="w-3.5 h-3.5 text-gray-600 transition-transform duration-200"
                :class="collapsedCategories.has(item.headerType === 'member' ? 'mbr-' + item.groupKey : item.groupKey) ? '-rotate-90' : ''"
              >
                <path stroke-linecap="round" stroke-linejoin="round" d="m19.5 8.25-7.5 7.5-7.5-7.5" />
              </svg>
            </div>
          </button>

          <!-- Bill card -->
          <SwipeRow v-else-if="item.bill" class="rounded-2xl"
            :disabled="item.bill.status === 'paid' || item.bill.shared_permission === 'read' || selectionMode"
            :label="locale === 'el' ? 'Πληρώθηκε' : 'Paid'" @swipe="markPaid(item.bill.id)">
          <div
            
            class="rounded-2xl border overflow-hidden transition-all duration-150"
            :class="selected.has(item.bill.id)
              ? 'bg-accent-950/20 border-accent-600/30'
              : item.bill.status === 'overdue'
                ? 'bg-surface border-red-900/30 hover:border-red-700/40'
                : 'bg-surface border-white/[0.06] hover:border-white/[0.1]'"
          >
            <!-- Card header with subtle provider-color tint -->
            <div class="flex items-start gap-3 px-4 pt-4 pb-3 relative">
              <div
                class="absolute inset-x-0 top-0 h-[2px] rounded-t-2xl"
                :style="{ backgroundColor: item.bill.user_provider?.provider?.color || '#6B7280' }"
              />

              <input
                v-if="selectionMode"
                type="checkbox"
                :checked="selected.has(item.bill.id)"
                @change="toggleSelect(item.bill.id)"
                class="mt-1 w-4 h-4 rounded border-gray-600 accent-accent-600 cursor-pointer shrink-0"
              />

              <div
                class="w-10 h-10 rounded-xl flex items-center justify-center text-white text-[15px] font-black shrink-0 shadow-lg"
                :style="{
                  backgroundColor: item.bill.user_provider?.provider?.color || '#6B7280',
                  boxShadow: `0 4px 14px ${item.bill.user_provider?.provider?.color || '#6B7280'}50`
                }"
              >
                {{ (item.bill.user_provider?.nickname || item.bill.user_provider?.provider?.name || '?').charAt(0).toUpperCase() }}
              </div>

              <div class="flex-1 min-w-0 pt-0.5">
                <p class="text-[15px] font-bold text-white truncate leading-tight">
                  {{ item.bill.user_provider?.nickname || item.bill.user_provider?.provider?.name }}
                </p>
                <div class="flex items-center gap-1.5 mt-2 flex-wrap">
                  <span class="px-2 py-0.5 rounded-full text-[10px] font-bold tracking-wide shrink-0" :class="statusClass(item.bill.status)">
                    {{ statusLabel(item.bill.status) }}
                  </span>
                  <span class="text-[11px] text-gray-500 shrink-0">{{ formatDate(item.bill.due_date) }}</span>
                  <span
                    v-if="item.bill.member_id && membersStore.members.find(m => m.id === item.bill!.member_id)"
                    class="inline-flex items-center px-2 py-0.5 rounded-full text-[10px] font-bold text-white shrink-0"
                    :style="{ backgroundColor: membersStore.members.find(m => m.id === item.bill!.member_id)!.color + 'dd' }"
                  >
                    {{ membersStore.members.find(m => m.id === item.bill!.member_id)!.name }}
                  </span>
                  <span v-if="item.bill.recurring" class="text-[11px] text-accent-400 font-bold shrink-0">↻</span>
                  <span v-if="item.bill.auto_pay" class="text-[10px] font-semibold px-1.5 py-0.5 rounded bg-emerald-500/12 text-emerald-300 shrink-0"
                    :title="item.bill.auto_paid ? 'Σημειώθηκε αυτόματα πληρωμένος (πάγια εντολή)' : 'Πληρώνεται με πάγια εντολή'">{{ item.bill.auto_paid ? 'Πάγια ✓' : 'Πάγια' }}</span>
                  <span v-if="item.bill.shared_from" class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-blue-900/30 border border-blue-700/40 text-[10px] font-bold text-blue-300 shrink-0">
                    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor" class="w-2.5 h-2.5">
                      <path d="M4.5 6.375a4.125 4.125 0 1 1 8.25 0 4.125 4.125 0 0 1-8.25 0ZM14.25 8.625a3.375 3.375 0 1 1 6.75 0 3.375 3.375 0 0 1-6.75 0ZM1.5 19.125a7.125 7.125 0 0 1 14.25 0v.003l-.001.119a.75.75 0 0 1-.363.63 13.067 13.067 0 0 1-6.761 1.873c-2.472 0-4.786-.684-6.76-1.873a.75.75 0 0 1-.364-.63l-.001-.122ZM17.25 19.128l-.001.144a2.25 2.25 0 0 1-.233.96 10.088 10.088 0 0 0 5.06-1.01.75.75 0 0 0 .42-.643 4.875 4.875 0 0 0-6.957-4.611 8.586 8.586 0 0 1 1.71 5.157v.003Z" />
                    </svg>
                    {{ item.bill.shared_from.split('@')[0] }}
                  </span>
                </div>
              </div>

              <div class="text-right shrink-0 pt-0.5">
                <p class="text-[22px] font-black tabular-nums leading-none"
                  :class="item.bill.status === 'paid' ? 'text-gray-400' : 'text-white'">
                  {{ formatAmount(item.bill.amount) }}
                </p>
                <p v-if="item.bill.status === 'partial'" class="text-[11px] font-semibold text-blue-400 mt-0.5 tabular-nums">
                  -{{ formatAmount(item.bill.paid_amount) }} · {{ locale === 'el' ? 'Υπόλ.' : 'Rem.' }} {{ formatAmount(item.bill.amount - item.bill.paid_amount) }}
                </p>
                <p v-if="priceAlerts.has(item.bill.id)"
                  class="text-[10px] text-amber-400 font-bold mt-1.5 flex items-center justify-end gap-0.5"
                  :title="`Προηγ.: ${formatAmount(priceAlerts.get(item.bill.id)!)}`"
                >
                  <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor" class="w-2.5 h-2.5">
                    <path fill-rule="evenodd" d="M11.47 2.47a.75.75 0 0 1 1.06 0l7.5 7.5a.75.75 0 1 1-1.06 1.06l-6.22-6.22V21a.75.75 0 0 1-1.5 0V4.81l-6.22 6.22a.75.75 0 1 1-1.06-1.06l7.5-7.5Z" clip-rule="evenodd" />
                  </svg>
                  {{ (((item.bill.amount - priceAlerts.get(item.bill.id)!) / priceAlerts.get(item.bill.id)!) * 100).toFixed(0) }}%
                </p>
              </div>
            </div>

            <!-- RF / Payment code -->
            <div v-if="item.bill.payment_code" class="px-4 pb-3">
              <button
                @click.stop="copyPaymentCode(item.bill.payment_code, item.bill.id)"
                class="w-full flex items-center gap-2.5 px-3.5 py-2.5 rounded-xl border transition-all group"
                :class="copiedId === item.bill.id
                  ? 'border-emerald-500/30 bg-emerald-500/8 text-emerald-300'
                  : 'border-white/[0.06] bg-white/[0.03] text-accent-300/80 hover:border-accent-500/30 hover:bg-accent-950/30'"
              >
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-3.5 h-3.5 shrink-0 opacity-60">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M15.666 3.888A2.25 2.25 0 0 0 13.5 2.25h-3c-1.03 0-1.9.693-2.166 1.638m7.332 0c.055.194.084.4.084.612v0a.75.75 0 0 1-.75.75H9a.75.75 0 0 1-.75-.75v0c0-.212.03-.418.084-.612m7.332 0c.646.049 1.288.11 1.927.184 1.1.128 1.907 1.077 1.907 2.185V19.5a2.25 2.25 0 0 1-2.25 2.25H6.75A2.25 2.25 0 0 1 4.5 19.5V6.257c0-1.108.806-2.057 1.907-2.185a48.208 48.208 0 0 1 1.927-.184" />
                </svg>
                <span class="font-mono text-[12px] flex-1 text-left truncate opacity-80">{{ item.bill.payment_code }}</span>
                <span class="text-[10px] font-bold px-2 py-0.5 rounded-lg shrink-0 transition-all"
                  :class="copiedId === item.bill.id
                    ? 'bg-emerald-500/15 text-emerald-300'
                    : 'bg-white/[0.06] text-gray-500 group-hover:bg-accent-500/15 group-hover:text-accent-300'">
                  {{ copiedId === item.bill.id ? '✓ ' + (locale === 'el' ? 'Αντιγράφηκε' : 'Copied') : (locale === 'el' ? 'Αντιγραφή' : 'Copy') }}
                </span>
              </button>
            </div>

            <!-- Attachment (shown only when file exists) -->
            <div v-if="item.bill.attachment_url" class="px-4 pb-3">
              <div class="flex items-center gap-2 group">
                <a
                  :href="item.bill.attachment_url"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="flex items-center gap-2 flex-1 px-3 py-2 rounded-xl border border-white/[0.06] bg-white/[0.03] hover:bg-white/[0.05] transition-all min-w-0"
                  @click.stop
                >
                  <img
                    v-if="/\.(jpg|jpeg|png|webp|gif)$/i.test(item.bill.attachment_url)"
                    :src="item.bill.attachment_url"
                    class="w-8 h-8 rounded-lg object-cover shrink-0 border border-white/[0.08]"
                    alt="receipt"
                  />
                  <div v-else class="w-8 h-8 rounded-lg bg-red-900/30 border border-red-900/40 flex items-center justify-center shrink-0">
                    <svg xmlns="http://www.w3.org/2000/svg" class="w-4 h-4 text-red-400" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 0 0-3.375-3.375h-1.5A1.125 1.125 0 0 1 13.5 7.125v-1.5a3.375 3.375 0 0 0-3.375-3.375H8.25m2.25 0H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 0 0-9-9Z" />
                    </svg>
                  </div>
                  <span class="text-xs text-accent-300 truncate">{{ locale === 'el' ? 'Δείτε παραστατικό' : 'View receipt' }}</span>
                </a>
                <button
                  @click.stop="deleteAttachment(item.bill)"
                  class="shrink-0 p-2 text-gray-600 hover:text-red-400 rounded-xl hover:bg-red-500/8 transition-all"
                  :title="locale === 'el' ? 'Διαγραφή αρχείου' : 'Delete file'"
                >
                  <svg xmlns="http://www.w3.org/2000/svg" class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor">
                    <path stroke-linecap="round" stroke-linejoin="round" d="m14.74 9-.346 9m-4.788 0L9.26 9m9.968-3.21c.342.052.682.107 1.022.166m-1.022-.165L18.16 19.673a2.25 2.25 0 0 1-2.244 2.077H8.084a2.25 2.25 0 0 1-2.244-2.077L4.772 5.79m14.456 0a48.108 48.108 0 0 0-3.478-.397m-12 .562c.34-.059.68-.114 1.022-.165m0 0a48.11 48.11 0 0 1 3.478-.397m7.5 0v-.916c0-1.18-.91-2.164-2.09-2.201a51.964 51.964 0 0 0-3.32 0c-1.18.037-2.09 1.022-2.09 2.201v.916m7.5 0a48.667 48.667 0 0 0-7.5 0" />
                  </svg>
                </button>
              </div>
            </div>
            <!-- Hidden file input (always present for JS ref access) -->
            <input
              v-if="!item.bill.attachment_url"
              type="file"
              accept="image/*,.pdf"
              class="hidden"
              :ref="el => { if (item.bill) receiptInputs[item.bill.id] = el as HTMLInputElement }"
              @change="onReceiptSelected(item.bill, $event)"
              @click.stop
            />

            <!-- Actions -->
            <div class="flex items-center gap-1.5 px-3 pb-3 pt-1">

              <!-- Read-only shared bills: show lock badge instead of action buttons -->
              <div v-if="item.bill.shared_from && item.bill.shared_permission === 'read'" class="flex-1 flex items-center justify-center gap-1.5 py-2 rounded-xl bg-white/[0.03] border border-white/[0.05] text-xs font-medium text-gray-600">
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-3.5 h-3.5">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M16.5 10.5V6.75a4.5 4.5 0 1 0-9 0v3.75m-.75 11.25h10.5a2.25 2.25 0 0 0 2.25-2.25v-6.75a2.25 2.25 0 0 0-2.25-2.25H6.75a2.25 2.25 0 0 0-2.25 2.25v6.75a2.25 2.25 0 0 0 2.25 2.25Z" />
                </svg>
                Μόνο ανάγνωση
              </div>

              <!-- Primary: Mark Paid / Partial / Undo -->
              <template v-if="!item.bill.shared_from || item.bill.shared_permission === 'write'">
                <!-- Partial: show "Πλήρης" + "Αναίρεση" -->
                <template v-if="item.bill.status === 'partial'">
                  <button
                    @click="markPaid(item.bill.id)"
                    class="flex-1 flex items-center justify-center gap-1.5 py-2.5 rounded-xl bg-emerald-500/15 text-emerald-300 hover:bg-emerald-500/25 text-xs font-bold transition-all active:scale-[0.97]"
                  >
                    <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2.5" stroke="currentColor" class="w-3.5 h-3.5 shrink-0">
                      <path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" />
                    </svg>
                    {{ locale === 'el' ? 'Πλήρης' : 'Full pay' }}
                  </button>
                  <button
                    @click="openPartialPay(item.bill)"
                    class="w-9 h-9 flex items-center justify-center rounded-xl bg-blue-500/12 text-blue-400 hover:bg-blue-500/22 transition-all shrink-0 active:scale-[0.93]"
                    :title="locale === 'el' ? 'Επεξεργασία μερικής' : 'Edit partial'"
                  >
                    <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4">
                      <path stroke-linecap="round" stroke-linejoin="round" d="m16.862 4.487 1.687-1.688a1.875 1.875 0 1 1 2.652 2.652L10.582 16.07a4.5 4.5 0 0 1-1.897 1.13L6 18l.8-2.685a4.5 4.5 0 0 1 1.13-1.897l8.932-8.931Z" />
                    </svg>
                  </button>
                  <button
                    @click="markUnpaid(item.bill.id)"
                    class="w-9 h-9 flex items-center justify-center rounded-xl bg-white/[0.04] text-gray-500 hover:text-amber-300 hover:bg-amber-500/10 transition-all shrink-0"
                  >
                    <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-3.5 h-3.5">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M9 15 3 9m0 0 6-6M3 9h12a6 6 0 0 1 0 12h-3" />
                    </svg>
                  </button>
                </template>
                <!-- Unpaid/overdue: show "Πληρώθηκε" + "Μερική" -->
                <template v-else-if="item.bill.status !== 'paid'">
                  <button
                    @click="markPaid(item.bill.id)"
                    class="flex-1 flex items-center justify-center gap-1.5 py-2.5 rounded-xl text-xs font-bold transition-all"
                    :class="item.bill.status === 'overdue'
                      ? 'bg-red-500/15 text-red-300 hover:bg-red-500/25 active:scale-[0.97]'
                      : 'bg-emerald-500/15 text-emerald-300 hover:bg-emerald-500/25 active:scale-[0.97]'"
                  >
                    <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2.5" stroke="currentColor" class="w-3.5 h-3.5 shrink-0">
                      <path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" />
                    </svg>
                    {{ t('bills.mark_paid') }}
                  </button>
                  <button
                    @click="openPartialPay(item.bill)"
                    class="w-9 h-9 flex items-center justify-center rounded-xl bg-blue-500/12 text-blue-400 hover:bg-blue-500/22 transition-all shrink-0 active:scale-[0.93]"
                    :title="locale === 'el' ? 'Μερική πληρωμή' : 'Partial payment'"
                  >
                    <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M2.25 18.75a60.07 60.07 0 0 1 15.797 2.101c.727.198 1.453-.342 1.453-1.096V18.75M3.75 4.5v.75A.75.75 0 0 1 3 6h-.75m0 0v-.375c0-.621.504-1.125 1.125-1.125H20.25M2.25 6v9m18-10.5v.75c0 .414.336.75.75.75h.75m-1.5-1.5h.375c.621 0 1.125.504 1.125 1.125v9.75c0 .621-.504 1.125-1.125 1.125h-.375m1.5-1.5H21a.75.75 0 0 0-.75.75v.75m0 0H3.75m0 0h-.375a1.125 1.125 0 0 1-1.125-1.125V15m1.5 1.5v-.75A.75.75 0 0 0 3 15h-.75M15 10.5a3 3 0 1 1-6 0 3 3 0 0 1 6 0Zm3 0h.008v.008H18V10.5Zm-12 0h.008v.008H6V10.5Z" />
                    </svg>
                  </button>
                </template>
                <!-- Paid: show Undo -->
                <button
                  v-else
                  @click="markUnpaid(item.bill.id)"
                  class="flex-1 flex items-center justify-center gap-1.5 py-2.5 rounded-xl bg-white/[0.04] text-gray-500 hover:text-amber-300 hover:bg-amber-500/10 text-xs font-semibold transition-all active:scale-[0.97]"
                >
                  <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-3.5 h-3.5 shrink-0">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M9 15 3 9m0 0 6-6M3 9h12a6 6 0 0 1 0 12h-3" />
                  </svg>
                  {{ t('bills.undo') }}
                </button>
              </template>

              <!-- Pay in 2 taps -->
              <button
                v-if="item.bill.status !== 'paid'"
                @click="openPay(item.bill)"
                class="h-9 px-3 flex items-center gap-1.5 justify-center rounded-xl bg-accent-500/15 text-accent-200 hover:bg-accent-500/25 transition-all shrink-0 active:scale-[0.96] text-xs font-semibold"
                :title="locale === 'el' ? 'Πληρωμή σε 2 πατήματα' : 'Pay in 2 taps'"
              >
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M21 12a2.25 2.25 0 0 0-2.25-2.25H15a3 3 0 1 1-6 0H5.25A2.25 2.25 0 0 0 3 12m18 0v6a2.25 2.25 0 0 1-2.25 2.25H5.25A2.25 2.25 0 0 1 3 18v-6m18 0V9M3 12V9m18 0a2.25 2.25 0 0 0-2.25-2.25H5.25A2.25 2.25 0 0 0 3 9m18 0V6a2.25 2.25 0 0 0-2.25-2.25H5.25A2.25 2.25 0 0 0 3 6v3" />
                </svg>
                {{ locale === 'el' ? 'Πλήρωσε' : 'Pay' }}
              </button>

              <!-- ⋯ toggle (hidden for read-only shared bills) -->
              <button
                v-if="!item.bill.shared_from || item.bill.shared_permission === 'write'"
                @click.stop="openActionMenuId = openActionMenuId === item.bill.id ? null : item.bill.id"
                class="w-9 h-9 flex items-center justify-center rounded-xl transition-all shrink-0 active:scale-[0.93]"
                :class="openActionMenuId === item.bill.id ? 'bg-white/[0.10] text-white' : 'bg-white/[0.04] text-gray-500 hover:text-white hover:bg-white/[0.08]'"
                :title="locale === 'el' ? 'Περισσότερα' : 'More'"
              >
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M6.75 12a.75.75 0 1 1-1.5 0 .75.75 0 0 1 1.5 0ZM12.75 12a.75.75 0 1 1-1.5 0 .75.75 0 0 1 1.5 0ZM18.75 12a.75.75 0 1 1-1.5 0 .75.75 0 0 1 1.5 0Z" />
                </svg>
              </button>

            </div>

            <!-- Inline expanded actions (shown when ⋯ is active) -->
            <div
              v-if="openActionMenuId === item.bill.id"
              class="grid grid-cols-4 gap-1.5 px-3 pb-3 border-t border-white/[0.05] pt-2.5"
            >
              <!-- Provider history -->
              <button
                @click="openHistory(item.bill.user_provider_id); openActionMenuId = null"
                class="flex flex-col items-center gap-1 py-2 rounded-xl bg-white/[0.04] text-gray-300 hover:bg-white/[0.08] transition-colors text-xs font-medium"
              >
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="M3 13.125C3 12.504 3.504 12 4.125 12h2.25c.621 0 1.125.504 1.125 1.125v6.75C7.5 20.496 6.996 21 6.375 21h-2.25A1.125 1.125 0 0 1 3 19.875v-6.75ZM9.75 8.625c0-.621.504-1.125 1.125-1.125h2.25c.621 0 1.125.504 1.125 1.125v11.25c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 0 1-1.125-1.125V8.625ZM16.5 4.125c0-.621.504-1.125 1.125-1.125h2.25C20.496 3 21 3.504 21 4.125v15.75c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 0 1-1.125-1.125V4.125Z" /></svg>
                {{ locale === 'el' ? 'Ιστορικό' : 'History' }}
              </button>
              <!-- Standing order on/off -->
              <button
                v-if="item.bill.shared_permission !== 'read'"
                @click="toggleStandingOrder(item.bill); openActionMenuId = null"
                class="flex flex-col items-center gap-1 py-2 rounded-xl transition-colors text-xs font-medium"
                :class="item.bill.auto_pay ? 'bg-emerald-500/12 text-emerald-300 hover:bg-emerald-500/20' : 'bg-white/[0.04] text-gray-300 hover:bg-white/[0.08]'"
              >
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="M16.023 9.348h4.992v-.001M2.985 19.644v-4.992m0 0h4.992m-4.993 0 3.181 3.183a8.25 8.25 0 0 0 13.803-3.7M4.031 9.865a8.25 8.25 0 0 1 13.803-3.7l3.181 3.182m0-4.991v4.99" /></svg>
                {{ item.bill.auto_pay ? 'Πάγια: ON' : 'Πάγια: OFF' }}
              </button>
              <!-- AI pay -->
              <button
                @click="agentBill = item.bill; showAgentModal = true; openActionMenuId = null"
                class="flex flex-col items-center gap-1 py-2 rounded-xl bg-accent-600/10 text-accent-400 hover:bg-accent-600/20 transition-colors text-xs font-medium"
              >
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M9.813 15.904 9 18.75l-.813-2.846a4.5 4.5 0 0 0-3.09-3.09L2.25 12l2.846-.813a4.5 4.5 0 0 0 3.09-3.09L9 5.25l.813 2.846a4.5 4.5 0 0 0 3.09 3.09L15.75 12l-2.846.813a4.5 4.5 0 0 0-3.09 3.09Z" />
                </svg>
                AI Pay
              </button>

              <!-- Attach / View receipt -->
              <button
                v-if="!item.bill.attachment_url"
                @click.stop="receiptInputs[item.bill.id]?.click(); openActionMenuId = null"
                :disabled="receiptUploading"
                class="flex flex-col items-center gap-1 py-2 rounded-xl bg-white/[0.04] text-gray-400 hover:bg-white/[0.08] hover:text-gray-200 transition-colors text-xs font-medium disabled:opacity-50"
              >
                <svg xmlns="http://www.w3.org/2000/svg" class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor">
                  <path stroke-linecap="round" stroke-linejoin="round" d="m18.375 12.739-7.693 7.693a4.5 4.5 0 0 1-6.364-6.364l10.94-10.94A3 3 0 1 1 19.5 7.372L8.552 18.32m.009-.01-.01.01m5.699-9.941-7.81 7.81a1.5 1.5 0 0 0 2.112 2.13" />
                </svg>
                {{ locale === 'el' ? 'Αρχείο' : 'Receipt' }}
              </button>
              <a
                v-else
                :href="item.bill.attachment_url"
                target="_blank" rel="noopener noreferrer"
                @click="openActionMenuId = null"
                class="flex flex-col items-center gap-1 py-2 rounded-xl bg-white/[0.04] text-gray-400 hover:bg-white/[0.08] hover:text-gray-200 transition-colors text-xs font-medium"
              >
                <svg xmlns="http://www.w3.org/2000/svg" class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor">
                  <path stroke-linecap="round" stroke-linejoin="round" d="m18.375 12.739-7.693 7.693a4.5 4.5 0 0 1-6.364-6.364l10.94-10.94A3 3 0 1 1 19.5 7.372L8.552 18.32m.009-.01-.01.01m5.699-9.941-7.81 7.81a1.5 1.5 0 0 0 2.112 2.13" />
                </svg>
                {{ locale === 'el' ? 'Αρχείο' : 'Receipt' }}
              </a>

              <!-- Edit -->
              <button
                @click="openEdit(item.bill.id); openActionMenuId = null"
                class="flex flex-col items-center gap-1 py-2 rounded-xl bg-white/[0.04] text-gray-400 hover:bg-white/[0.08] hover:text-gray-200 transition-colors text-xs font-medium"
              >
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4">
                  <path stroke-linecap="round" stroke-linejoin="round" d="m16.862 4.487 1.687-1.688a1.875 1.875 0 1 1 2.652 2.652L10.582 16.07a4.5 4.5 0 0 1-1.897 1.13L6 18l.8-2.685a4.5 4.5 0 0 1 1.13-1.897l8.932-8.931Zm0 0L19.5 7.125" />
                </svg>
                {{ locale === 'el' ? 'Επεξ.' : 'Edit' }}
              </button>

              <!-- Delete -->
              <button
                @click="deleteBill(item.bill.id); openActionMenuId = null"
                class="flex flex-col items-center gap-1 py-2 rounded-xl bg-red-500/10 text-red-400 hover:bg-red-500/20 transition-colors text-xs font-medium"
              >
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4">
                  <path stroke-linecap="round" stroke-linejoin="round" d="m14.74 9-.346 9m-4.788 0L9.26 9m9.968-3.21c.342.052.682.107 1.022.166m-1.022-.165L18.16 19.673a2.25 2.25 0 0 1-2.244 2.077H8.084a2.25 2.25 0 0 1-2.244-2.077L4.772 5.79m14.456 0a48.108 48.108 0 0 0-3.478-.397m-12 .562c.34-.059.68-.114 1.022-.165m0 0a48.11 48.11 0 0 1 3.478-.397m7.5 0v-.916c0-1.18-.91-2.164-2.09-2.201a51.964 51.964 0 0 0-3.32 0c-1.18.037-2.09 1.022-2.09 2.201v.916m7.5 0a48.667 48.667 0 0 0-7.5 0" />
                </svg>
                {{ locale === 'el' ? 'Διαγραφή' : 'Delete' }}
              </button>
            </div>
          </div>
          </SwipeRow>

        </template>
      </div>

      <!-- Load more older bills -->
      <div v-if="store.billsHasMore" class="flex justify-center pt-2 pb-4">
        <button
          @click="loadMoreBills"
          :disabled="loadingMore"
          class="flex items-center gap-2 px-5 py-2.5 rounded-xl bg-white/[0.04] border border-white/[0.08] text-sm text-gray-400 hover:text-gray-200 hover:bg-white/[0.07] transition-all disabled:opacity-50"
        >
          <svg v-if="loadingMore" class="w-4 h-4 animate-spin" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24">
            <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"/>
            <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z"/>
          </svg>
          <svg v-else xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4">
            <path stroke-linecap="round" stroke-linejoin="round" d="M12 4.5v15m7.5-7.5h-15" />
          </svg>
          {{ loadingMore ? (locale === 'el' ? 'Φόρτωση…' : 'Loading…') : (locale === 'el' ? 'Φόρτωσε παλαιότερους' : 'Load older bills') }}
        </button>
      </div>

    </template>

    <!-- Pay Now modal -->
    <div v-if="qrBill" class="fixed inset-0 bg-black/70 backdrop-blur-sm flex items-end sm:items-center justify-center z-50 px-4 pb-4 sm:pb-0" @click.self="qrBill = null">
      <div class="bg-surface border border-white/[0.08] rounded-2xl shadow-2xl w-full max-w-sm overflow-hidden">

        <!-- Header -->
        <div class="flex items-center gap-3 px-5 pt-5 pb-4 border-b border-white/[0.06]">
          <div class="w-10 h-10 rounded-xl flex items-center justify-center text-white text-base font-black shrink-0 shadow-lg"
            :style="{ backgroundColor: qrBill.user_provider?.provider?.color || '#6B7280' }">
            {{ (qrBill.user_provider?.nickname || qrBill.user_provider?.provider?.name || '?').charAt(0).toUpperCase() }}
          </div>
          <div class="flex-1 min-w-0">
            <p class="text-sm font-bold text-white truncate">{{ qrBill.user_provider?.nickname || qrBill.user_provider?.provider?.name }}</p>
            <p class="text-lg font-black tabular-nums text-white">{{ formatAmount(qrBill.amount) }}</p>
          </div>
          <button @click="qrBill = null" class="w-8 h-8 flex items-center justify-center text-gray-500 hover:text-white rounded-xl hover:bg-white/[0.06] transition-colors">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4">
              <path stroke-linecap="round" stroke-linejoin="round" d="M6 18 18 6M6 6l12 12" />
            </svg>
          </button>
        </div>

        <div class="p-5 space-y-3">

          <!-- RF code (if available) -->
          <div v-if="qrBill.payment_code">

            <!-- IRIS deeplink -->
            <button
              @click="tryIRISDeeplink(qrBill!)"
              class="w-full flex items-center gap-3 px-4 py-3.5 rounded-xl bg-accent-600 hover:bg-accent-500 transition-colors mb-3"
            >
              <div class="w-8 h-8 rounded-lg bg-white/20 flex items-center justify-center shrink-0">
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4 text-white">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M10.5 1.5H8.25A2.25 2.25 0 0 0 6 3.75v16.5a2.25 2.25 0 0 0 2.25 2.25h7.5A2.25 2.25 0 0 0 18 20.25V3.75a2.25 2.25 0 0 0-2.25-2.25H13.5m-3 0V3h3V1.5m-3 0h3m-3 8.25h3" />
                </svg>
              </div>
              <div class="text-left">
                <p class="text-sm font-bold text-white">{{ locale === 'el' ? 'Άνοιξε IRIS' : 'Open IRIS' }}</p>
                <p class="text-xs text-accent-200">{{ locale === 'el' ? 'Πλήρωσε από την τραπεζική εφαρμογή' : 'Pay via banking app' }}</p>
              </div>
            </button>

            <!-- Share (mobile) -->
            <button
              v-if="hasWebShare"
              @click="sharePaymentCode(qrBill!)"
              class="w-full flex items-center gap-3 px-4 py-3 rounded-xl bg-white/[0.05] hover:bg-white/[0.08] border border-white/[0.08] transition-colors mb-3"
            >
              <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4 text-gray-400 shrink-0">
                <path stroke-linecap="round" stroke-linejoin="round" d="M7.217 10.907a2.25 2.25 0 1 0 0 2.186m0-2.186c.18.324.283.696.283 1.093s-.103.77-.283 1.093m0-2.186 9.566-5.314m-9.566 7.5 9.566 5.314m0 0a2.25 2.25 0 1 0 3.935 2.186 2.25 2.25 0 0 0-3.935-2.186Zm0-12.814a2.25 2.25 0 1 0 3.933-2.185 2.25 2.25 0 0 0-3.933 2.185Z" />
              </svg>
              <span class="text-sm font-semibold text-gray-200">{{ locale === 'el' ? 'Μοιράσου με τράπεζα' : 'Share to banking app' }}</span>
            </button>

            <!-- RF code display + copy -->
            <div class="bg-white/[0.03] rounded-xl border border-white/[0.06] p-3">
              <p class="text-[10px] font-bold text-gray-600 uppercase tracking-widest mb-2">RF code</p>
              <div class="flex items-center gap-2">
                <code class="text-sm font-mono text-accent-400 flex-1 select-all break-all">{{ qrBill.payment_code }}</code>
                <button
                  @click="copyPaymentCode(qrBill!.payment_code, qrBill!.id)"
                  class="shrink-0 px-3 py-1.5 rounded-lg text-xs font-bold transition-colors"
                  :class="copiedId === qrBill.id ? 'bg-emerald-500/15 text-emerald-300' : 'bg-white/[0.06] text-gray-400 hover:text-white hover:bg-white/[0.1]'"
                >{{ copiedId === qrBill.id ? '✓' : (locale === 'el' ? 'Αντιγραφή' : 'Copy') }}</button>
              </div>
            </div>

            <!-- QR code -->
            <div v-if="qrDataUrl" class="flex flex-col items-center gap-2 pt-3">
              <p class="text-[10px] font-bold text-gray-600 uppercase tracking-widest">{{ locale === 'el' ? 'Σκαναρέ με κάμερα τράπεζας' : 'Scan with banking app' }}</p>
              <img :src="qrDataUrl" alt="QR Code" class="rounded-xl w-40 h-40" />
            </div>

          </div>

          <!-- Payment URL only (no RF code) -->
          <a
            v-if="qrBill.payment_url || qrBill.user_provider?.provider?.payment_url"
            :href="qrBill.payment_url || qrBill.user_provider?.provider?.payment_url"
            target="_blank"
            rel="noopener noreferrer"
            @click="markPaid(qrBill!.id); qrBill = null"
            class="w-full flex items-center gap-3 px-4 py-3.5 rounded-xl bg-emerald-700 hover:bg-emerald-600 transition-colors"
          >
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4 text-white shrink-0">
              <path stroke-linecap="round" stroke-linejoin="round" d="M13.5 6H5.25A2.25 2.25 0 0 0 3 8.25v10.5A2.25 2.25 0 0 0 5.25 21h10.5A2.25 2.25 0 0 0 18 18.75V10.5m-10.5 6L21 3m0 0h-5.25M21 3v5.25" />
            </svg>
            <div class="text-left">
              <p class="text-sm font-bold text-white">{{ locale === 'el' ? 'Πλήρωσε online' : 'Pay online' }}</p>
              <p class="text-xs text-emerald-200">{{ locale === 'el' ? 'Ανοίγει ο ιστότοπος του παρόχου' : 'Opens provider website' }}</p>
            </div>
          </a>

          <!-- Mark paid separator -->
          <div class="pt-1">
            <button
              @click="markPaid(qrBill!.id); qrBill = null"
              class="w-full py-2.5 rounded-xl border border-white/[0.08] text-sm font-semibold text-gray-400 hover:text-white hover:border-white/[0.15] transition-colors"
            >
              {{ locale === 'el' ? '✓ Σημείωσε ως πληρωμένο' : '✓ Mark as paid (done externally)' }}
            </button>
          </div>

        </div>
      </div>
    </div>

    <!-- Floating bulk action bar -->
    <Teleport to="body">
      <Transition name="slide-up">
        <div
          v-if="selectionMode && selected.size > 0"
          class="fixed bottom-20 inset-x-4 z-40 flex items-center gap-3 bg-surface border border-white/[0.08] rounded-2xl px-4 py-3 shadow-2xl shadow-black/50"
        >
          <span class="text-sm text-gray-300 flex-1">
            <span class="font-bold text-white">{{ selected.size }}</span>
            {{ locale === 'el' ? ' επιλεγμένα' : ' selected' }}
          </span>
          <button
            @click="exitSelectionMode()"
            class="px-3 py-2 rounded-xl border border-white/[0.08] text-sm text-gray-400 hover:text-gray-200 transition-colors"
          >{{ locale === 'el' ? 'Ακύρωση' : 'Cancel' }}</button>
          <button
            @click="bulkDelete"
            class="px-4 py-2 rounded-xl bg-red-700 hover:bg-red-600 text-sm font-bold text-white transition-colors"
          >{{ locale === 'el' ? 'Διαγραφή' : 'Delete' }}</button>
        </div>
      </Transition>
    </Teleport>

    <!-- Hidden file inputs -->
    <input ref="fileInput" type="file" accept="image/*,.pdf" class="hidden" @change="onFileSelected" />
    <input ref="qrScanInput" type="file" accept="image/*" class="hidden" @change="onQrFileSelected" />

    <!-- ── Add / Edit modal ──────────────────────────────── -->
    <div v-if="showModal" class="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-end sm:items-center justify-center z-50 px-3 pb-3 sm:px-4 sm:pb-0">
      <div class="bg-surface border border-white/[0.08] rounded-2xl shadow-2xl w-full max-w-md p-5 sm:p-6 max-h-[92dvh] overflow-y-auto">
        <div class="flex items-center justify-between mb-5">
          <h3 class="text-base font-semibold text-gray-50">
            {{ editingBill ? t('bills.modal_edit') : t('bills.modal_new') }}
          </h3>
          <!-- Scan + QR + Email buttons (new bills only) -->
          <div v-if="!editingBill" class="flex gap-1.5">
            <button
              type="button"
              @click="triggerScan"
              :disabled="scanning || parsingEmail || qrScanning"
              class="flex items-center gap-1 text-xs font-medium px-2.5 py-1.5 rounded-lg border border-white/[0.08] hover:bg-white/[0.06] text-gray-400 transition-colors disabled:opacity-60"
              :title="t('bills.scan')"
            >
              <span v-if="scanning" class="animate-spin">⏳</span>
              <span v-else>📷</span>
              <span class="hidden sm:inline">{{ scanning ? t('bills.scanning') : t('bills.scan') }}</span>
            </button>
            <button
              type="button"
              @click="triggerQrScan"
              :disabled="scanning || parsingEmail || qrScanning"
              class="flex items-center gap-1 text-xs font-medium px-2.5 py-1.5 rounded-lg border border-white/[0.08] hover:bg-white/[0.06] text-gray-400 transition-colors disabled:opacity-60"
              :title="locale === 'el' ? 'Σάρωση QR από εικόνα' : 'Scan QR from image'"
            >
              <span v-if="qrScanning" class="animate-spin">⏳</span>
              <span v-else>📲</span>
              <span class="hidden sm:inline">QR</span>
            </button>
            <button
              type="button"
              @click="openCameraQr"
              :disabled="scanning || parsingEmail || qrScanning || cameraActive"
              class="flex items-center gap-1 text-xs font-medium px-2.5 py-1.5 rounded-lg border border-white/[0.08] hover:bg-white/[0.06] text-gray-400 transition-colors disabled:opacity-60"
              :title="locale === 'el' ? 'Σάρωση με κάμερα' : 'Scan with camera'"
            >
              <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-3.5 h-3.5">
                <path stroke-linecap="round" stroke-linejoin="round" d="M6.827 6.175A2.31 2.31 0 0 1 5.186 7.23c-.38.054-.757.112-1.134.175C2.999 7.58 2.25 8.507 2.25 9.574V18a2.25 2.25 0 0 0 2.25 2.25h15A2.25 2.25 0 0 0 21.75 18V9.574c0-1.067-.75-1.994-1.802-2.169a47.865 47.865 0 0 0-1.134-.175 2.31 2.31 0 0 1-1.64-1.055l-.822-1.316a2.192 2.192 0 0 0-1.736-1.039 48.774 48.774 0 0 0-5.232 0 2.192 2.192 0 0 0-1.736 1.039l-.821 1.316Z" />
                <path stroke-linecap="round" stroke-linejoin="round" d="M16.5 12.75a4.5 4.5 0 1 1-9 0 4.5 4.5 0 0 1 9 0ZM18.75 10.5h.008v.008h-.008V10.5Z" />
              </svg>
              <span class="hidden sm:inline">{{ locale === 'el' ? 'Κάμερα' : 'Cam' }}</span>
            </button>
            <button
              type="button"
              @click="showEmailInput = !showEmailInput; emailError = ''"
              :disabled="scanning || parsingEmail || qrScanning"
              class="flex items-center gap-1 text-xs font-medium px-2.5 py-1.5 rounded-lg border hover:bg-white/[0.06] text-gray-400 transition-colors disabled:opacity-60"
              :class="showEmailInput ? 'border-accent-600 text-accent-400' : 'border-white/[0.08]'"
              :title="t('bills.email_btn')"
            >
              <span v-if="parsingEmail" class="animate-spin">⏳</span>
              <span v-else>📧</span>
              <span class="hidden sm:inline">{{ parsingEmail ? t('bills.parsing') : t('bills.email_btn') }}</span>
            </button>
          </div>
        </div>

        <p v-if="scanError || qrScanError" class="text-amber-400 text-xs mb-3 bg-amber-900/20 px-3 py-2 rounded-lg">{{ scanError || qrScanError }}</p>

        <!-- Email paste area -->
        <div v-if="showEmailInput && !editingBill" class="mb-4 bg-white/[0.03] rounded-xl p-3 border border-accent-700/40">
          <label class="block text-xs font-medium text-accent-300 mb-1.5">{{ t('bills.email_paste_label') }}</label>
          <textarea
            v-model="emailContent"
            rows="5"
            :placeholder="t('bills.email_paste_placeholder')"
            class="w-full px-3 py-2 rounded-lg border border-white/[0.08] bg-white/[0.04] text-xs text-gray-300 placeholder-gray-600 focus:outline-none focus:ring-2 focus:ring-accent-500 resize-none"
          />
          <p v-if="emailError" class="text-red-400 text-xs mt-1">{{ emailError }}</p>
          <button
            type="button"
            @click="parseEmail"
            :disabled="parsingEmail || !emailContent.trim()"
            class="mt-2 w-full py-2 rounded-lg bg-accent-600 hover:bg-accent-700 disabled:opacity-50 text-white text-xs font-medium transition-colors"
          >
            {{ parsingEmail ? t('bills.parsing') : t('bills.email_extract') }}
          </button>
        </div>

        <form @submit.prevent="submitForm" class="space-y-4">
          <div v-if="!editingBill">
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('bills.provider') }}</label>
            <select
              v-model="form.user_provider_id"
              required
              class="w-full px-3.5 py-2.5 rounded-xl border border-white/[0.08] bg-white/[0.03] text-sm text-gray-200 focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
            >
              <option value="" disabled>{{ t('bills.select_provider') }}</option>
              <option v-for="up in store.userProviders" :key="up.id" :value="up.id">
                {{ up.nickname || up.provider?.name }}
              </option>
            </select>
          </div>

          <div v-if="membersStore.members.length > 0">
            <label class="block text-sm font-medium text-gray-300 mb-1.5">{{ t('bills.member') }}</label>
            <div class="flex flex-wrap gap-2">
              <button
                type="button"
                @click="form.member_id = ''"
                class="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors"
                :class="!form.member_id
                  ? 'bg-white/[0.08] border-white/[0.15] text-gray-200'
                  : 'border-white/[0.08] text-gray-500 hover:border-white/[0.15] hover:text-gray-400'"
              >
                {{ t('bills.no_member') }}
              </button>
              <button
                v-for="m in membersStore.members"
                :key="m.id"
                type="button"
                @click="form.member_id = m.id"
                class="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors"
                :class="form.member_id === m.id
                  ? 'border-transparent text-white'
                  : 'border-white/[0.08] text-gray-400 hover:border-white/[0.15] hover:text-gray-300'"
                :style="form.member_id === m.id ? { backgroundColor: m.color, borderColor: m.color } : {}"
              >
                <span class="w-4 h-4 rounded-full shrink-0" :style="{ backgroundColor: m.color }" />
                {{ m.name }}
              </button>
            </div>
          </div>

          <!-- Split between members (Splitwise-style) -->
          <div v-if="membersStore.members.length >= 2" class="rounded-xl border border-white/[0.06] bg-white/[0.02] p-3 space-y-3">
            <div class="flex items-center justify-between">
              <div>
                <p class="text-sm font-medium text-gray-300">{{ locale === 'el' ? 'Μοιρασιά' : 'Split' }}</p>
                <p class="text-[11px] text-gray-500">{{ locale === 'el' ? 'Διάλεξε ποιοι μοιράζονται τον λογαριασμό' : 'Pick who shares this bill' }}</p>
              </div>
              <button type="button" @click="splitAll" class="text-xs font-semibold text-accent-400 hover:text-accent-300">
                {{ form.split_member_ids.length === membersStore.members.length ? (locale === 'el' ? 'Κανείς' : 'None') : (locale === 'el' ? 'Όλοι' : 'Everyone') }}
              </button>
            </div>
            <div class="flex flex-wrap gap-2">
              <button v-for="m in membersStore.members" :key="m.id" type="button" @click="toggleSplitMember(m.id)"
                class="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors"
                :class="form.split_member_ids.includes(m.id) ? 'border-accent-500/60 bg-accent-500/15 text-accent-100' : 'border-white/[0.08] text-gray-500 hover:text-gray-300'">
                <span class="w-3.5 h-3.5 rounded-full shrink-0" :style="{ backgroundColor: m.color }" />
                {{ m.name }}
                <svg v-if="form.split_member_ids.includes(m.id)" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="3" stroke="currentColor" class="w-3 h-3"><path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" /></svg>
              </button>
            </div>
            <div v-if="form.split_member_ids.length >= 2">
              <p class="text-[11px] text-gray-500 mb-1.5">
                {{ locale === 'el' ? 'Πλήρωσε' : 'Paid by' }}
                <span v-if="form.amount" class="text-gray-400">· {{ formatAmount(parseFloat(form.amount) / form.split_member_ids.length) }} {{ locale === 'el' ? 'ο καθένας' : 'each' }}</span>
              </p>
              <div class="flex flex-wrap gap-2">
                <button v-for="m in membersStore.members" :key="m.id" type="button" @click="form.paid_by_member_id = m.id"
                  class="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors"
                  :class="(form.paid_by_member_id || form.member_id) === m.id ? 'border-transparent text-white' : 'border-white/[0.08] text-gray-500 hover:text-gray-300'"
                  :style="(form.paid_by_member_id || form.member_id) === m.id ? { backgroundColor: m.color } : {}">
                  {{ m.name }}
                </button>
              </div>
            </div>
          </div>

          <div>
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('bills.amount') }}</label>
            <input
              v-model="form.amount"
              type="number"
              step="0.01"
              min="0"
              required
              class="w-full px-3.5 py-2.5 rounded-xl border border-white/[0.08] bg-white/[0.03] text-sm text-gray-200 focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              placeholder="0.00"
            />
          </div>

          <div class="grid grid-cols-2 gap-3">
            <div>
              <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('bills.due_date') }}</label>
              <input
                v-model="form.due_date"
                type="date"
                required
                class="w-full px-3.5 py-2.5 rounded-xl border border-white/[0.08] bg-white/[0.03] text-sm text-gray-200 focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              />
            </div>
            <div>
              <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('bills.issued_date') }}</label>
              <input
                v-model="form.issued_date"
                type="date"
                class="w-full px-3.5 py-2.5 rounded-xl border border-white/[0.08] bg-white/[0.03] text-sm text-gray-200 focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              />
            </div>
          </div>

          <div>
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('common.notes') }}</label>
            <input
              v-model="form.notes"
              type="text"
              class="w-full px-3.5 py-2.5 rounded-xl border border-white/[0.08] bg-white/[0.03] text-sm text-gray-200 focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              :placeholder="t('common.optional')"
            />
          </div>

          <div>
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('bills.payment_code') }}</label>
            <input
              v-model="form.payment_code"
              type="text"
              class="w-full px-3 py-2.5 rounded-lg border border-white/[0.08] bg-white/[0.03] text-sm font-mono text-gray-200 focus:outline-none focus:ring-2 focus:ring-accent-500"
              placeholder="π.χ. RF47 1234 5678 9012"
            />
            <p class="text-xs text-gray-500 mt-1">{{ t('bills.payment_code_hint') }}</p>
          </div>

          <!-- Custom payment URL -->
          <div>
            <label class="block text-sm font-medium text-gray-300 mb-1">
              {{ locale === 'el' ? 'Σύνδεσμος πληρωμής' : 'Payment URL' }}
            </label>
            <input
              v-model="form.payment_url"
              type="url"
              class="w-full px-3 py-2.5 rounded-lg border border-white/[0.08] bg-white/[0.03] text-sm text-gray-200 focus:outline-none focus:ring-2 focus:ring-accent-500"
              :placeholder="locale === 'el' ? 'π.χ. https://www.dei.gr/pay' : 'e.g. https://provider.com/pay'"
            />
            <p class="text-xs text-gray-500 mt-1">
              {{ locale === 'el'
                ? 'Προαιρετικό. Αντικαθιστά τον προεπιλεγμένο σύνδεσμο του παρόχου.'
                : 'Optional. Overrides the default provider payment link.' }}
            </p>
          </div>

          <!-- Standing order (πάγια εντολή) -->
          <div>
            <button
              type="button"
              role="switch" :aria-checked="form.auto_pay"
              @click="form.auto_pay = !form.auto_pay; if (form.auto_pay && !editingBill) form.recurring = true"
              class="w-full flex items-center justify-between gap-4 px-4 py-3.5 rounded-xl border transition-colors"
              :class="form.auto_pay ? 'bg-emerald-950/40 border-emerald-700/50' : 'bg-white/[0.03] border-white/[0.08] hover:border-white/[0.12]'"
            >
              <div class="text-left">
                <p class="text-sm font-medium" :class="form.auto_pay ? 'text-emerald-200' : 'text-gray-200'">Πληρώνεται με πάγια εντολή</p>
                <p class="text-xs text-gray-500 mt-0.5">Τον σημειώνουμε αυτόματα πληρωμένο την ημέρα λήξης και σε ειδοποιούμε. Χωρίς υπενθυμίσεις.</p>
              </div>
              <div class="relative w-11 h-6 rounded-full transition-colors shrink-0" :class="form.auto_pay ? 'bg-emerald-600' : 'bg-white/[0.1]'">
                <span class="absolute top-1 left-1 w-4 h-4 rounded-full bg-white shadow-sm transition-transform duration-200" :class="form.auto_pay ? 'translate-x-5' : 'translate-x-0'" />
              </div>
            </button>
          </div>

          <div v-if="!editingBill">
            <button
              type="button"
              @click="form.recurring = !form.recurring"
              class="w-full flex items-center justify-between gap-4 px-4 py-3.5 rounded-xl border transition-colors"
              :class="form.recurring
                ? 'bg-accent-950/40 border-accent-700/60'
                : 'bg-white/[0.03] border-white/[0.08] hover:border-white/[0.12]'"
            >
              <div class="text-left">
                <p class="text-sm font-medium" :class="form.recurring ? 'text-accent-200' : 'text-gray-200'">
                  {{ t('bills.recurring') }}
                </p>
                <p class="text-xs text-gray-500 mt-0.5">{{ t('bills.recurring_desc') }}</p>
              </div>
              <div
                class="relative w-11 h-6 rounded-full transition-colors shrink-0"
                :class="form.recurring ? 'bg-accent-600' : 'bg-white/[0.1]'"
              >
                <span
                  class="absolute top-1 left-1 w-4 h-4 rounded-full bg-white shadow-sm transition-transform duration-200"
                  :class="form.recurring ? 'translate-x-5' : 'translate-x-0'"
                />
              </div>
            </button>
          </div>

          <div class="flex gap-3 pt-1">
            <button
              type="button"
              @click="showModal = false"
              class="flex-1 px-4 py-2.5 rounded-xl border border-white/[0.08] text-sm font-medium text-gray-300 hover:bg-white/[0.06] transition-colors"
            >
              {{ t('common.cancel') }}
            </button>
            <button
              type="submit"
              :disabled="saving"
              class="flex-1 px-4 py-2.5 rounded-xl bg-accent-600 hover:bg-accent-500 disabled:opacity-55 text-white text-sm font-semibold transition-colors"
            >
              {{ saving ? t('common.saving') : t('common.save') }}
            </button>
          </div>
        </form>
      </div>
    </div>

    <!-- ── Copy-month modal ──────────────────────────────────── -->
    <div v-if="showCopyModal" class="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-end sm:items-center justify-center z-50 px-4 pb-4 sm:pb-0" @click.self="showCopyModal = false">
      <div class="bg-surface border border-white/[0.06] rounded-2xl shadow-2xl w-full max-w-md p-6">

        <h3 class="text-base font-semibold text-gray-50 mb-5">
          {{ locale === 'el' ? 'Αντιγραφή λογαριασμών' : 'Copy bills' }}
        </h3>

        <!-- From / To month pickers side by side -->
        <div class="grid grid-cols-2 gap-3 mb-4">
          <div>
            <label class="block text-xs font-medium text-gray-400 mb-1.5">
              {{ locale === 'el' ? 'Από:' : 'From:' }}
            </label>
            <input
              v-model="copyFromMonth"
              type="month"
              class="w-full px-3 py-2.5 rounded-xl border border-white/[0.08] bg-white/[0.03] text-sm text-gray-200 focus:outline-none focus:ring-2 focus:ring-accent2-500"
            />
          </div>
          <div>
            <label class="block text-xs font-medium text-gray-400 mb-1.5">
              {{ locale === 'el' ? 'Σε:' : 'To:' }}
            </label>
            <input
              v-model="copyToMonth"
              type="month"
              class="w-full px-3 py-2.5 rounded-xl border border-white/[0.08] bg-white/[0.03] text-sm text-gray-200 focus:outline-none focus:ring-2 focus:ring-accent2-500"
            />
          </div>
        </div>

        <!-- Bill list -->
        <div v-if="copySourceBills.length > 0" class="mb-4">
          <div class="flex items-center justify-between mb-2">
            <span class="text-xs text-gray-500">{{ copySourceBills.length }} {{ locale === 'el' ? 'λογαριασμοί' : 'bills' }}</span>
            <button @click="toggleAllCopy" class="text-xs text-accent2-400 hover:text-accent-300 transition-colors">
              {{ copySelectedIds.size === copySourceBills.length
                ? (locale === 'el' ? 'Αποεπιλογή όλων' : 'Deselect all')
                : (locale === 'el' ? 'Επιλογή όλων' : 'Select all') }}
            </button>
          </div>
          <div class="space-y-1.5 max-h-60 overflow-y-auto pr-1">
            <button
              v-for="b in copySourceBills"
              :key="b.id"
              @click="toggleCopyId(b.id)"
              class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl border transition-all text-left"
              :class="copySelectedIds.has(b.id)
                ? 'border-accent2-500/40 bg-accent2-500/8'
                : 'border-white/[0.06] hover:border-white/[0.12] bg-white/[0.02]'"
            >
              <div
                class="w-4 h-4 rounded border flex items-center justify-center shrink-0 transition-all"
                :class="copySelectedIds.has(b.id)
                  ? 'border-accent2-500 bg-accent2-600'
                  : 'border-white/[0.20]'"
              >
                <svg v-if="copySelectedIds.has(b.id)" xmlns="http://www.w3.org/2000/svg" class="w-3 h-3 text-white" fill="none" viewBox="0 0 24 24" stroke-width="3" stroke="currentColor">
                  <path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" />
                </svg>
              </div>
              <div class="flex-1 min-w-0">
                <p class="text-sm font-medium text-gray-100 truncate">
                  {{ b.user_provider?.nickname || b.user_provider?.provider?.name || '—' }}
                </p>
                <p class="text-xs text-gray-500">{{ formatDate(b.due_date) }}</p>
              </div>
              <span class="text-sm font-bold text-gray-200 shrink-0">{{ formatAmount(b.amount) }}</span>
            </button>
          </div>
        </div>

        <div v-else class="mb-4 py-6 text-center">
          <p class="text-sm text-gray-500">{{ locale === 'el' ? 'Δεν υπάρχουν λογαριασμοί αυτόν τον μήνα.' : 'No bills found for this month.' }}</p>
        </div>

        <div class="flex gap-3">
          <button
            type="button"
            @click="showCopyModal = false"
            class="flex-1 px-4 py-2.5 rounded-xl border border-white/[0.08] text-sm font-medium text-gray-300 hover:bg-white/[0.04] transition-colors"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            @click="confirmCopy"
            :disabled="copySelectedIds.size === 0 || copyLoading"
            class="flex-1 px-4 py-2.5 rounded-xl bg-accent2-600 hover:bg-accent2-500 disabled:opacity-50 text-white text-sm font-semibold transition-colors"
          >
            {{ copyLoading
              ? (locale === 'el' ? 'Αντιγραφή…' : 'Copying…')
              : (locale === 'el' ? `Αντιγραφή ${copySelectedIds.size}` : `Copy ${copySelectedIds.size}`) }}
          </button>
        </div>
      </div>
    </div>

  <!-- Gmail Scan Modal -->
  <GmailScanModal v-if="showGmailModal" @close="showGmailModal = false" />

  <!-- AI Agent Pay Modal -->
  <AgentPayModal
    v-model="showAgentModal"
    :bill="agentBill"
    @paid="onAgentPaid"
  />

  <!-- Camera QR Modal -->
  <Teleport to="body">
    <div v-if="cameraModal" class="fixed inset-0 bg-black/90 flex items-center justify-center z-[70] p-4" @click.self="stopCamera">
      <div class="relative w-full max-w-sm">
        <div class="flex items-center justify-between mb-3">
          <p class="text-sm font-semibold text-white">{{ locale === 'el' ? 'Σάρωση QR κώδικα' : 'Scan QR Code' }}</p>
          <button @click="stopCamera" class="text-gray-400 hover:text-white p-1 rounded-lg hover:bg-white/[0.08] transition-colors">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-5 h-5">
              <path stroke-linecap="round" stroke-linejoin="round" d="M6 18 18 6M6 6l12 12" />
            </svg>
          </button>
        </div>
        <p class="text-xs text-gray-400 mb-3 text-center">{{ locale === 'el' ? 'Στόχευσε στο QR κώδικα του λογαριασμού' : 'Point camera at the QR code on the bill' }}</p>
        <div class="relative rounded-2xl overflow-hidden bg-black aspect-video border border-white/[0.08]">
          <video ref="cameraVideoEl" autoplay playsinline muted class="w-full h-full object-cover" />
          <div class="absolute inset-0 flex items-center justify-center pointer-events-none">
            <div class="w-44 h-44 border-2 border-accent-400/80 rounded-xl" style="box-shadow: 0 0 0 9999px rgba(0,0,0,0.4)">
              <div class="absolute top-0 left-0 w-5 h-5 border-t-2 border-l-2 border-accent-400 rounded-tl-lg -translate-x-px -translate-y-px" />
              <div class="absolute top-0 right-0 w-5 h-5 border-t-2 border-r-2 border-accent-400 rounded-tr-lg translate-x-px -translate-y-px" />
              <div class="absolute bottom-0 left-0 w-5 h-5 border-b-2 border-l-2 border-accent-400 rounded-bl-lg -translate-x-px translate-y-px" />
              <div class="absolute bottom-0 right-0 w-5 h-5 border-b-2 border-r-2 border-accent-400 rounded-br-lg translate-x-px translate-y-px" />
            </div>
          </div>
        </div>
        <p class="text-xs text-gray-500 mt-3 text-center">{{ locale === 'el' ? 'Ανίχνευση αυτόματα — δεν χρειάζεται κλικ' : 'Detection is automatic — no button press needed' }}</p>
        <p v-if="cameraScanError" class="text-red-400 text-xs mt-2 text-center">{{ cameraScanError }}</p>
      </div>
    </div>
  </Teleport>

  <!-- Partial Payment Modal -->
  <Teleport to="body">
    <div v-if="partialBillId" class="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-end sm:items-center justify-center z-50 px-4 pb-4 sm:pb-0" @click.self="partialBillId = null; partialAmount = ''">
      <div class="bg-surface border border-white/[0.08] rounded-2xl shadow-2xl w-full max-w-sm p-6">
        <h3 class="text-base font-semibold text-gray-50 mb-1">{{ locale === 'el' ? 'Μερική Πληρωμή' : 'Partial Payment' }}</h3>
        <p class="text-xs text-gray-500 mb-5">{{ locale === 'el' ? 'Πόσο πλήρωσες;' : 'How much did you pay?' }}</p>
        <div class="relative mb-4">
          <input
            v-model="partialAmount"
            type="number"
            step="0.01"
            min="0.01"
            :placeholder="locale === 'el' ? 'Ποσό €' : 'Amount €'"
            class="w-full px-4 py-3 rounded-xl border border-white/[0.08] bg-white/[0.04] text-white text-base font-bold focus:outline-none focus:ring-2 focus:ring-blue-500/60 focus:border-transparent transition-all"
            @keydown.enter="submitPartialPay"
            autofocus
          />
          <span class="absolute right-4 top-1/2 -translate-y-1/2 text-gray-500 font-bold text-sm pointer-events-none">€</span>
        </div>
        <div class="flex gap-3">
          <button
            @click="partialBillId = null; partialAmount = ''"
            class="flex-1 py-2.5 rounded-xl bg-white/[0.04] text-gray-400 hover:text-gray-200 text-sm font-semibold transition-colors"
          >{{ locale === 'el' ? 'Άκυρο' : 'Cancel' }}</button>
          <button
            @click="submitPartialPay"
            :disabled="!partialAmount || parseFloat(partialAmount) <= 0"
            class="flex-1 py-2.5 rounded-xl bg-blue-600 hover:bg-blue-500 text-white text-sm font-bold transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
          >{{ locale === 'el' ? 'Αποθήκευση' : 'Save' }}</button>
        </div>
      </div>
    </div>
  </Teleport>

  </div>
</template>

<style scoped>
.slide-up-enter-active,
.slide-up-leave-active {
  transition: transform 0.2s ease, opacity 0.2s ease;
}
.slide-up-enter-from,
.slide-up-leave-to {
  transform: translateY(100%);
  opacity: 0;
}
</style>
