import { defineStore } from 'pinia'
import { ref, isRef } from 'vue'

function safeArr<T>(ref: any): T[] {
  const v = isRef(ref) ? ref.value : ref
  return Array.isArray(v) ? v : []
}
import { collection, query, where, onSnapshot, type Unsubscribe } from 'firebase/firestore'
import { db, auth } from '@/firebase'
import api from '@/api/client'
import type { Bill, UserProvider, Provider, DashboardSummary, UserProviderTemplate, ScanResult, AnalyticsSummary, SharedAccess } from '@/types'


export const useBillsStore = defineStore('bills', () => {
  const bills = ref<Bill[]>([])
  const userProviders = ref<UserProvider[]>([])
  const providers = ref<Provider[]>([])
  const providerTemplates = ref<UserProviderTemplate[]>([])
  const dashboard = ref<DashboardSummary | null>(null)
  const loading = ref(false)
  const billsHasMore = ref(false)
  const billsNextCursor = ref<string | null>(null)

  async function fetchDashboard(month?: string) {
    const params = month ? `?month=${month}` : ''
    const { data } = await api.get<DashboardSummary>(`/dashboard${params}`)
    dashboard.value = data
  }

  async function fetchBills() {
    loading.value = true
    try {
      const res = await api.get<Bill[]>('/bills')
      bills.value = res.data
      billsHasMore.value = res.headers['x-has-more'] === 'true'
      billsNextCursor.value = res.headers['x-next-cursor'] || null
    } finally {
      loading.value = false
    }
  }

  async function loadMoreBills() {
    if (!billsHasMore.value || !billsNextCursor.value) return
    const res = await api.get<Bill[]>('/bills', { params: { cursor: billsNextCursor.value } })
    const existing = new Set(bills.value.map(b => b.id))
    const newBills = res.data.filter(b => !existing.has(b.id))
    bills.value = [...bills.value, ...newBills]
    billsHasMore.value = res.headers['x-has-more'] === 'true'
    billsNextCursor.value = res.headers['x-next-cursor'] || null
  }

  async function fetchAnalytics(year: string): Promise<AnalyticsSummary> {
    const { data } = await api.get<AnalyticsSummary>(`/analytics?year=${year}`)
    return data
  }

  async function createBill(payload: {
    user_provider_id: string
    member_id?: string
    amount: number
    due_date: string
    issued_date?: string
    notes?: string
    payment_code?: string
    payment_url?: string
    recurring?: boolean
    paid_by_member_id?: string
    split_member_ids?: string[]
    auto_pay?: boolean
  }) {
    const { data } = await api.post<Bill>('/bills', payload)
    const arr = safeArr<Bill>(bills)
    bills.value = [data, ...arr]
    return data
  }

  async function updateBill(id: string, payload: Partial<Pick<Bill, 'amount' | 'due_date' | 'issued_date' | 'notes' | 'payment_code' | 'payment_url' | 'member_id' | 'attachment_url' | 'paid_by_member_id' | 'split_member_ids' | 'auto_pay'>>) {
    const { data } = await api.put<Bill>(`/bills/${id}`, payload)
    const arr = safeArr<Bill>(bills)
    const idx = arr.findIndex(b => b.id === id)
    bills.value = idx !== -1 ? arr.map((b, i) => i === idx ? data : b) : arr
    return data
  }

  // Standing order on/off: applies to this bill and every unpaid bill of the same provider.
  async function setStandingOrder(id: string, enabled: boolean) {
    const { data } = await api.patch<{ bill: Bill; updated_ids: string[] }>(`/bills/${id}/standing-order`, { enabled })
    const touched = new Set(data.updated_ids ?? [id])
    bills.value = safeArr<Bill>(bills).map(b => touched.has(b.id) ? { ...b, auto_pay: enabled } : b)
    await fetchDashboard()
    return data
  }

  async function markPaid(id: string) {
    const { data } = await api.patch<Bill>(`/bills/${id}/pay`)
    const arr = safeArr<Bill>(bills)
    const idx = arr.findIndex(b => b.id === id)
    bills.value = idx !== -1 ? arr.map((b, i) => i === idx ? data : b) : arr
    await fetchDashboard()
    return data
  }

  async function markPartialPaid(id: string, paidAmount: number) {
    const { data } = await api.patch<Bill>(`/bills/${id}/pay-partial`, { paid_amount: paidAmount })
    const arr = safeArr<Bill>(bills)
    const idx = arr.findIndex(b => b.id === id)
    bills.value = idx !== -1 ? arr.map((b, i) => i === idx ? data : b) : arr
    await fetchDashboard()
    return data
  }

  async function markUnpaid(id: string) {
    const { data } = await api.patch<Bill>(`/bills/${id}/unpay`)
    const arr = safeArr<Bill>(bills)
    const idx = arr.findIndex(b => b.id === id)
    bills.value = idx !== -1 ? arr.map((b, i) => i === idx ? data : b) : arr
    await fetchDashboard()
    return data
  }

  async function deleteBill(id: string) {
    await api.delete(`/bills/${id}`)
    bills.value = safeArr<Bill>(bills).filter(b => b.id !== id)
  }

  async function fetchProviders() {
    const { data } = await api.get<Provider[]>('/providers')
    providers.value = data
  }

  async function fetchUserProviders() {
    const { data } = await api.get<UserProvider[]>('/user/providers')
    userProviders.value = data
  }

  async function addUserProvider(payload: {
    provider_id?: string
    custom_name?: string
    custom_category?: string
    custom_color?: string
    custom_payment_url?: string
    nickname?: string
    account_num?: string
  }) {
    const { data } = await api.post<UserProvider>('/user/providers', payload)
    userProviders.value = [...safeArr<UserProvider>(userProviders), data]
    return data
  }

  async function updateUserProvider(id: string, payload: { nickname?: string; account_num?: string; payment_url?: string; payment_code?: string }) {
    const { data } = await api.put<UserProvider>(`/user/providers/${id}`, payload)
    const arr = safeArr<UserProvider>(userProviders)
    const idx = arr.findIndex(p => p.id === id)
    userProviders.value = idx !== -1 ? arr.map((p, i) => i === idx ? data : p) : arr
    return data
  }

  async function deleteUserProvider(id: string) {
    await api.delete(`/user/providers/${id}`)
    userProviders.value = safeArr<UserProvider>(userProviders).filter(p => p.id !== id)
  }

  async function bulkDeleteBills(ids: string[]) {
    await api.delete('/bills', { data: { ids } })
    bills.value = safeArr<Bill>(bills).filter(b => !ids.includes(b.id))
  }

  async function copyMonth(fromMonth: string, toMonth: string, billIds?: string[]): Promise<Bill[]> {
    const { data } = await api.post<Bill[]>('/bills/copy-month', {
      from_month: fromMonth,
      to_month: toMonth,
      bill_ids: billIds ?? [],
    })
    bills.value = [...safeArr<Bill>(bills), ...data]
    return data
  }

  async function fetchProviderTemplates() {
    const { data } = await api.get<UserProviderTemplate[]>('/user/provider-templates')
    providerTemplates.value = data
  }

  async function createProviderTemplate(payload: {
    name: string
    category?: string
    color?: string
    payment_url?: string
  }) {
    const { data } = await api.post<UserProviderTemplate>('/user/provider-templates', payload)
    providerTemplates.value = [...safeArr<UserProviderTemplate>(providerTemplates), data]
    return data
  }

  async function deleteProviderTemplate(id: string) {
    await api.delete(`/user/provider-templates/${id}`)
    providerTemplates.value = safeArr<UserProviderTemplate>(providerTemplates).filter(t => t.id !== id)
  }

  async function scanBill(file: File): Promise<ScanResult> {
    const form = new FormData()
    form.append('file', file)
    const { data } = await api.post<ScanResult>('/bills/scan', form, {
      headers: { 'Content-Type': 'multipart/form-data' },
    })
    return data
  }

  async function parseEmail(content: string): Promise<ScanResult> {
    const { data } = await api.post<ScanResult>('/bills/parse-email', { content })
    return data
  }

  async function scanEmails(emails: { subject: string; from: string; body: string; date: string }[]): Promise<(ScanResult | null)[]> {
    const { data } = await api.post<(ScanResult | null)[]>('/bills/scan-emails', { emails })
    return data
  }

  async function registerNotificationToken(token: string): Promise<void> {
    await api.post('/notify/register', { token })
  }

  async function fetchShares(): Promise<SharedAccess[]> {
    const { data } = await api.get<SharedAccess[]>('/sharing')
    return data
  }

  async function generateInvite(permission: 'read' | 'write', providerFilter: string[] = []): Promise<SharedAccess> {
    const { data } = await api.post<SharedAccess>('/sharing/invite', { permission, provider_filter: providerFilter })
    return data
  }

  async function acceptInvite(code: string): Promise<SharedAccess> {
    const { data } = await api.post<SharedAccess>('/sharing/accept', { code })
    return data
  }

  async function revokeShare(id: string): Promise<void> {
    await api.delete(`/sharing/${id}`)
  }

  // ── Real-time sync via Firestore onSnapshot ─────────────────────────────────
  let billsUnsub: Unsubscribe | null = null
  let providersUnsub: Unsubscribe | null = null

  function startRealtimeSync() {
    const uid = auth.currentUser?.uid
    if (!uid || billsUnsub) return

    let firstBills = true
    billsUnsub = onSnapshot(
      query(collection(db, 'bills'), where('user_id', '==', uid)),
      () => {
        if (firstBills) { firstBills = false; return }
        fetchBills()
      },
      err => console.error('[bills] sync error:', err),
    )

    let firstProviders = true
    providersUnsub = onSnapshot(
      query(collection(db, 'userProviders'), where('user_id', '==', uid)),
      () => {
        if (firstProviders) { firstProviders = false; return }
        fetchUserProviders()
      },
      err => console.error('[userProviders] sync error:', err),
    )
  }

  function stopRealtimeSync() {
    billsUnsub?.(); billsUnsub = null
    providersUnsub?.(); providersUnsub = null
  }

  return {
    bills, userProviders, providers, providerTemplates, dashboard, loading,
    billsHasMore, billsNextCursor,
    fetchDashboard, fetchBills, loadMoreBills, fetchAnalytics, createBill, updateBill, setStandingOrder, markPaid, markPartialPaid, markUnpaid, deleteBill, bulkDeleteBills, copyMonth,
    fetchProviders, fetchUserProviders, addUserProvider, updateUserProvider, deleteUserProvider,
    fetchProviderTemplates, createProviderTemplate, deleteProviderTemplate,
    scanBill, parseEmail, scanEmails, registerNotificationToken, startRealtimeSync, stopRealtimeSync,
    fetchShares, generateInvite, acceptInvite, revokeShare,
  }
})
