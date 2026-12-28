<script lang="ts">
  const apiBase = 'http://localhost:8080/api/v1';

  let token = $state('');
  let email = $state('');
  let password = $state('');
  let totpCode = $state('');
  let error = $state('');
  let overview = $state<any>(null);
  let tenants = $state<any[]>([]);
  let killSwitches = $state<Record<string, boolean>>({});
  let expDesc = $state('');
  let expCategory = $state('hosting');
  let expAmountRupees = $state(0);

  async function login(e: SubmitEvent) {
    e.preventDefault();
    error = '';
    const res = await fetch(`${apiBase}/auth/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email, password, totp_code: totpCode })
    });
    const data = await res.json();
    if (!res.ok) {
      error = data.error || 'Admin login failed';
      return;
    }
    token = data.access_token;
    await loadAdmin();
  }

  async function loadAdmin() {
    const headers = { Authorization: `Bearer ${token}` };
    const [ovRes, tRes] = await Promise.all([
      fetch(`${apiBase}/admin/overview`, { headers }),
      fetch(`${apiBase}/admin/tenants`, { headers })
    ]);
    if (ovRes.ok) {
      overview = await ovRes.json();
      killSwitches = overview.kill_switches ?? {};
    }
    if (tRes.ok) {
      const t = await tRes.json();
      tenants = t.tenants ?? [];
    }
  }

  async function toggleSwitch(key: string) {
    const next = !killSwitches[key];
    await fetch(`${apiBase}/admin/kill-switches`, {
      method: 'PUT',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({ key, enabled: next })
    });
    killSwitches = { ...killSwitches, [key]: next };
  }

  async function addExpense(e: SubmitEvent) {
    e.preventDefault();
    await fetch(`${apiBase}/admin/expenses`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({
        category: expCategory,
        description: expDesc,
        amount_paise: Math.round(expAmountRupees * 100),
        expense_date: new Date().toISOString().slice(0, 10)
      })
    });
    expDesc = '';
    expAmountRupees = 0;
    await loadAdmin();
  }
</script>

<div class="admin">
  <header>
    <h1>Super Admin Control Center</h1>
  </header>

  {#if !token}
    <form class="card login" onsubmit={login}>
      <h2>Administrator Sign In (MFA)</h2>
      <input type="email" placeholder="Admin Email" required bind:value={email} />
      <input type="password" placeholder="Password" required bind:value={password} />
      <input type="text" placeholder="6-digit TOTP Code (if enabled)" bind:value={totpCode} />
      <button type="submit">Authenticate</button>
      {#if error}<p class="err">{error}</p>{/if}
    </form>
  {:else if overview}
    <section class="grid">
      <div class="card"><span>Total Tenants</span><strong>{overview.total_tenants}</strong></div>
      <div class="card"><span>Paying Customers</span><strong>{overview.paying_customers}</strong></div>
      <div class="card"><span>Gross Revenue</span><strong>₹{(overview.profit_summary.gross_revenue_paise / 100).toFixed(2)}</strong></div>
      <div class="card"><span>AI Expenses</span><strong>₹{(overview.profit_summary.ai_expenses_paise / 100).toFixed(2)}</strong></div>
      <div class="card"><span>Operating Profit</span><strong>₹{(overview.profit_summary.operating_profit_paise / 100).toFixed(2)}</strong></div>
      <div class="card"><span>₹10,000 Target Progress</span><strong>{overview.profit_summary.target_progress_pct.toFixed(1)}%</strong></div>
    </section>

    <section class="card">
      <h2>Emergency Kill Switches</h2>
      <p class="warn">Note: Pausing our application does not automatically cancel videos already scheduled natively on YouTube.</p>
      <div class="switches">
        {#each Object.entries(killSwitches) as [k, val]}
          <button class={val ? 'danger' : ''} onclick={() => toggleSwitch(k)}>
            {k}: {val ? 'PAUSED (ACTIVE)' : 'RUNNING'}
          </button>
        {/each}
      </div>
    </section>

    <section class="card">
      <h2>Record Operating Expense & Export P&L</h2>
      <form class="inline" onsubmit={addExpense}>
        <select bind:value={expCategory}>
          <option value="hosting">Hosting</option>
          <option value="storage">Storage</option>
          <option value="notifications">Notifications</option>
          <option value="other">Other</option>
        </select>
        <input type="text" placeholder="Description" required bind:value={expDesc} />
        <input type="number" step="0.01" placeholder="Amount (INR)" required bind:value={expAmountRupees} />
        <button type="submit">Add Expense</button>
      </form>
      <a class="export" href={`${apiBase}/admin/reports/pnl.csv`} target="_blank">Download P&L CSV</a>
    </section>

    <section class="card">
      <h2>Tenants ({tenants.length})</h2>
      {#each tenants as t}
        <div class="row">
          <strong>{t.name}</strong> ({t.status}) — Paid: ₹{(t.total_paid_paise / 100).toFixed(2)} | AI Cost: ₹{(t.ai_expense_paise / 100).toFixed(2)}
        </div>
      {/each}
    </section>
  {/if}
</div>

<style>
  .admin { font-family: system-ui, sans-serif; background: #090d16; color: #e2e8f0; min-height: 100vh; padding: 1.5rem 2rem; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 0.75rem; margin-bottom: 1rem; }
  .card { background: #111827; border: 1px solid #1f2937; border-radius: 0.6rem; padding: 1rem; margin-bottom: 1rem; }
  .login { max-width: 400px; display: flex; flex-direction: column; gap: 0.75rem; }
  .card span { font-size: 0.8rem; color: #94a3b8; display: block; }
  .card strong { font-size: 1.35rem; }
  input, select { background: #0f172a; color: #fff; border: 1px solid #334155; padding: 0.5rem; border-radius: 0.4rem; }
  button { background: #2563eb; color: #fff; border: none; padding: 0.55rem 0.9rem; border-radius: 0.4rem; cursor: pointer; }
  button.danger { background: #dc2626; }
  .switches { display: flex; gap: 0.75rem; flex-wrap: wrap; }
  .inline { display: flex; gap: 0.5rem; flex-wrap: wrap; margin-bottom: 0.75rem; }
  .warn { color: #fbbf24; font-size: 0.85rem; }
  .err { color: #f87171; }
  .row { padding: 0.5rem 0; border-bottom: 1px solid #1f2937; }
  .export { color: #60a5fa; font-size: 0.9rem; }
</style>
