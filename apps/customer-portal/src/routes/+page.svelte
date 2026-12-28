<script lang="ts">
  import { onDestroy } from 'svelte';

  const apiBase = 'http://localhost:8080/api/v1';

  let token = $state('');
  let email = $state('');
  let password = $state('');
  let authError = $state('');
  let stats = $state<any>(null);
  let subscription = $state<any>(null);
  let devices = $state<any[]>([]);
  let videos = $state<any[]>([]);
  let search = $state('');
  let sseStatus = $state<'disconnected' | 'live'>('disconnected');
  let es: EventSource | null = null;
  let pendingOAuth = $state<{ platform: 'youtube' | 'instagram'; permissions: string[]; auth_url: string; configured: boolean } | null>(null);

  async function requestOAuthConsent(platform: 'youtube' | 'instagram') {
    const res = await fetch(`${apiBase}/oauth/${platform}/start`, {
      headers: { Authorization: `Bearer ${token}` }
    });
    if (res.ok) {
      const data = await res.json();
      pendingOAuth = {
        platform,
        permissions: data.requested_permissions ?? [],
        auth_url: data.auth_url,
        configured: data.configured
      };
    }
  }

  async function login(e: SubmitEvent) {
    e.preventDefault();
    authError = '';
    const res = await fetch(`${apiBase}/auth/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email, password })
    });
    const data = await res.json();
    if (!res.ok) {
      authError = data.error || 'Login failed';
      return;
    }
    token = data.access_token;
    await loadDashboard();
    connectSSE();
  }

  async function loadDashboard() {
    if (!token) return;
    const headers = { Authorization: `Bearer ${token}` };
    const [ovRes, vidRes] = await Promise.all([
      fetch(`${apiBase}/tenant/overview`, { headers }),
      fetch(`${apiBase}/videos?search=${encodeURIComponent(search)}`, { headers })
    ]);
    if (ovRes.ok) {
      const ov = await ovRes.json();
      stats = ov.stats;
      subscription = ov.subscription;
      devices = ov.devices ?? [];
    }
    if (vidRes.ok) {
      const v = await vidRes.json();
      videos = v.items ?? [];
    }
  }

  function connectSSE() {
    if (es) es.close();
    es = new EventSource(`${apiBase}/events/stream?token=${encodeURIComponent(token)}`);
    es.addEventListener('connected', () => (sseStatus = 'live'));
    es.addEventListener('update', () => {
      loadDashboard();
    });
    es.onerror = () => (sseStatus = 'disconnected');
  }

  onDestroy(() => {
    if (es) es.close();
  });
</script>

<div class="portal">
  <header class="topbar">
    <h1>Customer Portal</h1>
    <div class="meta">
      <span class="pill">Stream: {sseStatus.toUpperCase()}</span>
      {#if stats}
        <span class="pill">Windows Agent: {stats.agent_status}</span>
        {#if stats.last_sync_at}
          <span class="pill">Last Sync: {stats.last_sync_at}</span>
        {/if}
      {/if}
    </div>
  </header>

  {#if !token}
    <form class="login-card" onsubmit={login}>
      <h2>Sign In to Your Workspace</h2>
      <input type="email" placeholder="Email" required bind:value={email} />
      <input type="password" placeholder="Password" required bind:value={password} />
      <button type="submit">Sign In</button>
      {#if authError}<p class="err">{authError}</p>{/if}
    </form>
  {:else}
    <p class="notice">
      Note: Local folder monitoring runs on your installed Windows desktop agent. This web portal displays synchronized state and device connectivity.
    </p>

    {#if stats}
      <section class="grid">
        <div class="card"><span>Videos in Folders</span><strong>{stats.total_videos_in_folders}</strong></div>
        <div class="card"><span>Scheduled</span><strong>{stats.scheduled}</strong></div>
        <div class="card"><span>Uploaded</span><strong>{stats.uploaded}</strong></div>
        <div class="card"><span>Published</span><strong>{stats.published}</strong></div>
        <div class="card"><span>Duplicates Prevented</span><strong>{stats.duplicates_prevented}</strong></div>
        <div class="card"><span>Remaining Credits</span><strong>{stats.remaining_credits}</strong></div>
      </section>
    {/if}

    <section class="panel">
      <h3>Connected Social Accounts (Official OAuth with Permission Confirmation)</h3>
      <div class="meta">
        <button onclick={() => requestOAuthConsent('youtube')}>Connect YouTube Channel</button>
        <button onclick={() => requestOAuthConsent('instagram')}>Connect Instagram (Business/Creator)</button>
        <a class="pill" href="https://github.com/Raghava44u/Social-media-Auto-Video-Uploader/releases/latest" target="_blank" rel="noopener">
          Download Windows App (GitHub Releases)
        </a>
      </div>
      {#if pendingOAuth}
        <div class="consent-box">
          <h4>Confirm {pendingOAuth.platform.toUpperCase()} Permissions</h4>
          <ul>
            {#each pendingOAuth.permissions as perm}
              <li>{perm}</li>
            {/each}
          </ul>
          <div class="meta">
            {#if pendingOAuth.configured}
              <a class="pill" href={pendingOAuth.auth_url} target="_blank" rel="noopener">Confirm & Authorize on {pendingOAuth.platform}</a>
            {:else}
              <span class="muted">OAuth client credentials not configured on backend yet.</span>
            {/if}
            <button onclick={() => (pendingOAuth = null)}>Cancel</button>
          </div>
        </div>
      {/if}
    </section>

    <section class="panel">
      <h3>Connected Windows Devices</h3>
      {#each devices as d}
        <div class="row">{d.device_name} — <strong>{d.status}</strong> (Last sync: {d.last_sync_at ?? 'Never'})</div>
      {:else}
        <p class="muted">No Windows desktop agent connected yet.</p>
      {/each}
    </section>

    <section class="panel">
      <div class="toolbar">
        <h3>Synchronized Video Jobs</h3>
        <input type="search" placeholder="Search videos..." bind:value={search} oninput={loadDashboard} />
      </div>
      {#each videos as v}
        <div class="row">
          <strong>{v.original_filename}</strong> → {v.state} (YT: {v.youtube_status} | IG: {v.instagram_status})
        </div>
      {:else}
        <p class="muted">No synchronized videos found.</p>
      {/each}
    </section>
  {/if}
</div>

<style>
  .portal { font-family: system-ui, sans-serif; background: #0f172a; color: #e2e8f0; min-height: 100vh; padding: 1.5rem 2rem; }
  .topbar { display: flex; justify-content: space-between; align-items: center; margin-bottom: 1.25rem; }
  .meta { display: flex; gap: 0.5rem; flex-wrap: wrap; }
  .pill { background: #1e293b; border: 1px solid #334155; padding: 0.3rem 0.7rem; border-radius: 999px; font-size: 0.8rem; }
  .login-card { max-width: 400px; background: #1e293b; padding: 1.5rem; border-radius: 0.75rem; display: flex; flex-direction: column; gap: 0.75rem; }
  input { background: #0f172a; color: #fff; border: 1px solid #334155; padding: 0.5rem; border-radius: 0.4rem; }
  button { background: #2563eb; color: #fff; border: none; padding: 0.6rem; border-radius: 0.4rem; cursor: pointer; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(160px, 1fr)); gap: 0.75rem; margin-bottom: 1rem; }
  .card, .panel { background: #1e293b; border: 1px solid #334155; border-radius: 0.6rem; padding: 1rem; margin-bottom: 1rem; }
  .card span { font-size: 0.8rem; color: #94a3b8; display: block; }
  .card strong { font-size: 1.4rem; }
  .row { padding: 0.5rem 0; border-bottom: 1px solid #334155; }
  .notice { color: #93c5fd; font-size: 0.88rem; margin-bottom: 1rem; }
  .err { color: #f87171; }
  .muted { color: #94a3b8; }
</style>
