<script setup lang="ts">
// Public privacy policy and terms (/privacy, /terms). Open without login:
// banks and Enable Banking link here.
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import { locale } from '@/composables/useLocale'

const route = useRoute()
const lang = ref<'el' | 'en'>(locale.value)
const en = computed(() => lang.value === 'en')
const isTerms = computed(() => route.name === 'terms')
const updated = '2 Ιανουαρίου 2027'
const updatedEn = '2 January 2027'
const contact = 'privacy@task-code.com'
</script>

<template>
  <div class="min-h-screen bg-base text-gray-300">
    <div class="max-w-3xl mx-auto px-5 py-10">
      <div class="flex items-center justify-between gap-4 mb-8">
        <RouterLink to="/" class="text-lg font-bold text-white">BillTracker</RouterLink>
        <div class="flex items-center gap-3 text-sm">
          <RouterLink :to="isTerms ? '/privacy' : '/terms'" class="text-accent-400 hover:text-accent-300">
            {{ isTerms ? (en ? 'Privacy policy' : 'Πολιτική απορρήτου') : (en ? 'Terms of use' : 'Όροι χρήσης') }}
          </RouterLink>
          <button @click="lang = en ? 'el' : 'en'" class="px-2.5 py-1 rounded-lg border border-white/[0.1] text-gray-400 hover:text-white">
            {{ en ? 'Ελληνικά' : 'English' }}
          </button>
        </div>
      </div>

      <article class="legal space-y-4 text-sm leading-relaxed">
        <!-- PRIVACY · Greek -->
        <template v-if="!isTerms && !en">
          <h1>Πολιτική απορρήτου</h1>
          <p class="muted">Τελευταία ενημέρωση: {{ updated }}</p>
          <p>Το BillTracker (bills.task-code.com) είναι προσωπική εφαρμογή για την παρακολούθηση λογαριασμών και εξόδων. Εδώ περιγράφεται ποια δεδομένα κρατάμε, γιατί και πώς μπορείτε να τα σβήσετε.</p>

          <h2>Ποια δεδομένα κρατάμε</h2>
          <ul>
            <li><b>Λογαριασμός χρήστη:</b> email και όνομα, για τη σύνδεση (Firebase Authentication).</li>
            <li><b>Δεδομένα που καταχωρείτε:</b> λογαριασμοί, πάροχοι, αγορές, έσοδα, σημειώσεις.</li>
            <li><b>Email που προωθείτε:</b> όταν προωθείτε έναν λογαριασμό στη διεύθυνσή σας, διαβάζεται αυτόματα για να βρεθεί πάροχος, ποσό, λήξη και κωδικός πληρωμής. Το email δεν αποθηκεύεται ολόκληρο, μόνο τα στοιχεία που βρέθηκαν.</li>
            <li><b>Σύνδεση τράπεζας (προαιρετική):</b> όνομα τράπεζας, ονόματα λογαριασμών, τα τελευταία ψηφία του IBAN, και από τις κινήσεις μόνο όσα χρειάζονται για να σημειωθεί ένας λογαριασμός πληρωμένος ή να καταγραφεί μια αγορά (ποσό, ημερομηνία, δικαιούχος). Δεν βλέπουμε ποτέ τους κωδικούς σας του e-banking και δεν μπορούμε να κάνουμε πληρωμές ή μεταφορές.</li>
            <li><b>Ειδοποιήσεις:</b> το αναγνωριστικό της συσκευής σας για τις push ειδοποιήσεις.</li>
          </ul>

          <h2>Ποιοι επεξεργάζονται τα δεδομένα</h2>
          <ul>
            <li><b>Google (Firebase, Firestore):</b> αποθήκευση δεδομένων και σύνδεση χρήστη.</li>
            <li><b>Google Gemini:</b> ανάγνωση των λογαριασμών από φωτογραφίες και email.</li>
            <li><b>Hetzner (Γερμανία):</b> ο server της εφαρμογής.</li>
            <li><b>Cloudflare:</b> παραλαβή των email που προωθείτε.</li>
            <li><b>Enable Banking Oy (Φινλανδία):</b> αδειοδοτημένος πάροχος πληροφοριών λογαριασμού (PSD2), μέσω του οποίου διαβάζονται οι κινήσεις της τράπεζας μόνο αφού το εγκρίνετε στην ίδια την τράπεζα.</li>
          </ul>
          <p>Δεν πουλάμε και δεν μοιραζόμαστε δεδομένα για διαφήμιση. Δεν χρησιμοποιούμε cookies παρακολούθησης.</p>

          <h2>Νομική βάση και διάρκεια</h2>
          <p>Τα δεδομένα επεξεργάζονται για να λειτουργήσει η υπηρεσία που ζητάτε (άρθρο 6 παρ. 1 β ΓΚΠΔ) και, για τη σύνδεση τράπεζας, με τη ρητή σας συγκατάθεση. Η πρόσβαση στην τράπεζα λήγει μόνη της μέσα σε έως 180 ημέρες και μπορείτε να την ανακαλέσετε όποτε θέλετε από τη σελίδα Τράπεζα ή από την τράπεζά σας. Τα δεδομένα κρατούνται όσο υπάρχει ο λογαριασμός σας.</p>

          <h2>Τα δικαιώματά σας</h2>
          <p>Έχετε δικαίωμα πρόσβασης, διόρθωσης, διαγραφής, φορητότητας και εναντίωσης. Από τις Ρυθμίσεις μπορείτε να σβήσετε τον λογαριασμό σας, οπότε σβήνονται όλα τα δεδομένα σας, μαζί με τα δεδομένα της τράπεζας. Για οτιδήποτε άλλο γράψτε στο <a :href="`mailto:${contact}`">{{ contact }}</a>. Μπορείτε επίσης να υποβάλετε καταγγελία στην Αρχή Προστασίας Δεδομένων Προσωπικού Χαρακτήρα (dpa.gr).</p>
        </template>

        <!-- PRIVACY · English -->
        <template v-else-if="!isTerms && en">
          <h1>Privacy policy</h1>
          <p class="muted">Last updated: {{ updatedEn }}</p>
          <p>BillTracker (bills.task-code.com) is a personal app for keeping track of bills and spending. This page explains what data we keep, why, and how you can delete it.</p>

          <h2>What we keep</h2>
          <ul>
            <li><b>Your account:</b> email and name, to sign you in (Firebase Authentication).</li>
            <li><b>What you enter:</b> bills, providers, purchases, income, notes.</li>
            <li><b>Emails you forward:</b> a bill forwarded to your address is read automatically to find the provider, amount, due date and payment code. The email itself is not stored, only the details found.</li>
            <li><b>Bank connection (optional):</b> bank name, account names, the last digits of the IBAN, and from transactions only what is needed to mark a bill paid or log a purchase (amount, date, payee). We never see your e-banking credentials and cannot make payments or transfers.</li>
            <li><b>Notifications:</b> your device's push token.</li>
          </ul>

          <h2>Who processes the data</h2>
          <ul>
            <li><b>Google (Firebase, Firestore):</b> data storage and sign-in.</li>
            <li><b>Google Gemini:</b> reading bills from photos and emails.</li>
            <li><b>Hetzner (Germany):</b> the app's server.</li>
            <li><b>Cloudflare:</b> receiving the emails you forward.</li>
            <li><b>Enable Banking Oy (Finland):</b> a licensed account information service provider (PSD2), through which bank transactions are read only after you approve it at your own bank.</li>
          </ul>
          <p>We do not sell data or share it for advertising. We use no tracking cookies.</p>

          <h2>Legal basis and retention</h2>
          <p>Data is processed to provide the service you ask for (GDPR Art. 6(1)(b)) and, for the bank connection, with your explicit consent. Bank access ends by itself within at most 180 days and you can revoke it at any time on the Bank page or at your bank. Data is kept for as long as your account exists.</p>

          <h2>Your rights</h2>
          <p>You have the right to access, correct, delete and port your data, and to object. Deleting your account in Settings deletes all your data, bank data included. For anything else write to <a :href="`mailto:${contact}`">{{ contact }}</a>. You can also complain to the Hellenic Data Protection Authority (dpa.gr).</p>
        </template>

        <!-- TERMS · Greek -->
        <template v-else-if="isTerms && !en">
          <h1>Όροι χρήσης</h1>
          <p class="muted">Τελευταία ενημέρωση: {{ updated }}</p>
          <ol>
            <li><b>Η υπηρεσία.</b> Το BillTracker βοηθά να παρακολουθείτε λογαριασμούς, λήξεις και έξοδα. Παρέχεται δωρεάν και «ως έχει».</li>
            <li><b>Δεν κάνει πληρωμές.</b> Η εφαρμογή δεν πληρώνει λογαριασμούς και δεν κινεί χρήματα. Η σύνδεση τράπεζας είναι μόνο για ανάγνωση.</li>
            <li><b>Ακρίβεια.</b> Τα στοιχεία που διαβάζονται αυτόματα (από φωτογραφίες, email ή την τράπεζα) μπορεί να έχουν λάθη. Ελέγχετε πάντα ποσά και ημερομηνίες λήξης στον ίδιο τον λογαριασμό πριν πληρώσετε. Δεν ευθυνόμαστε για καθυστερήσεις, πρόστιμα ή διακοπές λόγω λάθους ή μη διαθεσιμότητας της εφαρμογής.</li>
            <li><b>Ο λογαριασμός σας.</b> Είστε υπεύθυνοι για τη φύλαξη των στοιχείων σύνδεσής σας και χρησιμοποιείτε την εφαρμογή μόνο για τα δικά σας δεδομένα.</li>
            <li><b>Σύνδεση τράπεζας.</b> Γίνεται μέσω της Enable Banking Oy και ισχύουν και οι δικοί της όροι. Μπορείτε να την αποσυνδέσετε όποτε θέλετε.</li>
            <li><b>Διαγραφή.</b> Μπορείτε να σβήσετε τον λογαριασμό σας από τις Ρυθμίσεις όποτε θέλετε. Μπορούμε να αναστείλουμε λογαριασμούς που κάνουν κατάχρηση της υπηρεσίας.</li>
            <li><b>Αλλαγές.</b> Οι όροι μπορεί να αλλάξουν· η ημερομηνία πάνω δείχνει την τελευταία αλλαγή.</li>
            <li><b>Δίκαιο.</b> Ισχύει το ελληνικό δίκαιο.</li>
          </ol>
          <p>Επικοινωνία: <a :href="`mailto:${contact}`">{{ contact }}</a></p>
        </template>

        <!-- TERMS · English -->
        <template v-else>
          <h1>Terms of use</h1>
          <p class="muted">Last updated: {{ updatedEn }}</p>
          <ol>
            <li><b>The service.</b> BillTracker helps you keep track of bills, due dates and spending. It is provided free of charge and "as is".</li>
            <li><b>No payments.</b> The app does not pay bills or move money. The bank connection is read-only.</li>
            <li><b>Accuracy.</b> Details read automatically (from photos, emails or the bank) may contain mistakes. Always check amounts and due dates on the bill itself before paying. We are not liable for late fees, penalties or disconnections caused by errors or by the app being unavailable.</li>
            <li><b>Your account.</b> You are responsible for keeping your sign-in details safe and use the app only for your own data.</li>
            <li><b>Bank connection.</b> Provided through Enable Banking Oy, whose own terms also apply. You can disconnect at any time.</li>
            <li><b>Deletion.</b> You can delete your account in Settings at any time. We may suspend accounts that abuse the service.</li>
            <li><b>Changes.</b> These terms may change; the date above shows the latest change.</li>
            <li><b>Law.</b> Greek law applies.</li>
          </ol>
          <p>Contact: <a :href="`mailto:${contact}`">{{ contact }}</a></p>
        </template>
      </article>
    </div>
  </div>
</template>

<style scoped>
.legal :deep(h1) { font-size: 1.5rem; font-weight: 700; color: #fff; }
.legal :deep(h2) { font-size: 1rem; font-weight: 600; color: #e5e7eb; margin-top: 1.5rem; }
.legal :deep(ul) { list-style: disc; padding-left: 1.25rem; }
.legal :deep(ol) { list-style: decimal; padding-left: 1.25rem; }
.legal :deep(li) { margin: 0.4rem 0; }
.legal :deep(a) { color: var(--color-accent-400); text-decoration: underline; }
.legal :deep(b) { color: #e5e7eb; }
.legal .muted { color: #6b7280; font-size: 0.75rem; }
</style>
