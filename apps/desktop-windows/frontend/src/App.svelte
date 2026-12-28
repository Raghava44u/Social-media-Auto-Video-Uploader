<script lang="ts">
  import { onMount } from 'svelte';

  type PageId =
    | 'login'
    | 'onboarding'
    | 'dashboard'
    | 'accounts'
    | 'folders'
    | 'queue'
    | 'calendar'
    | 'history'
    | 'protection'
    | 'notifications'
    | 'billing'
    | 'settings'
    | 'support';

  interface VideoJob {
    id: string;
    original_filename: string;
    current_filename: string;
    local_folder_path: string;
    file_size_bytes: number;
    duration_seconds: number;
    resolution: string;
    state: string;
    detected_at: string;
    scheduled_publish_at?: string;
    upload_progress_pct: number;
    upload_speed_bps: number;
    eta_seconds: number;
    youtube_status: string;
    youtube_url?: string;
    instagram_status: string;
    instagram_url?: string;
    compliance_decision: 'PENDING' | 'GREEN' | 'YELLOW' | 'RED';
    failure_reason?: string;
    retry_count: number;
    generated_metadata: {
      youtube: { title: string; description: string; hashtags: string[] };
      instagram: { caption: string; hashtags: string[] };
    };
  }

  let activePage = $state<PageId>('dashboard');
  let darkMode = $state(true);
  let autoPublish = $state(false);
  let autoStartWindows = $state(true);
  let timezone = $state('Asia/Kolkata');
  let publishTime = $state('live');
  let sameDateInterval = $state(3);
  let searchQuery = $state('');
  let stateFilter = $state('ALL');
  let calendarView = $state<'month' | 'week' | 'day'>('month');
  let onboardingStep = $state(1);
  let consentAccepted = $state(false);
  let ownershipConfirmed = $state(false);

  let jobs = $state<VideoJob[]>([]);
  let monitoredFolders = $state<string[]>([]);
  let newFolderPath = $state('');
  let editingJob = $state<VideoJob | null>(null);
  let agentStatus = $state<'online' | 'offline'>('online');
  let remainingCredits = $state(3);
  let ytConfirmOpen = $state(false);
  let igConfirmOpen = $state(false);
  let ytConnected = $state(false);
  let igConnected = $state(false);
  let signedIn = $state(false);
  let backendURL = $state('http://localhost:8080');
  let authEmail = $state('');
  let authPassword = $state('');
  let authFullName = $state('');
  let authMode = $state<'login' | 'register'>('login');
  let authMessage = $state('');
  let oauthMessage = $state('');

  const navItems: { id: PageId; label: string }[] = [
    { id: 'dashboard', label: 'Overview Dashboard' },
    { id: 'queue', label: 'Video Queue' },
    { id: 'calendar', label: 'Publishing Calendar' },
    { id: 'folders', label: 'Monitored Folders' },
    { id: 'accounts', label: 'Connected Accounts' },
    { id: 'history', label: 'Upload History' },
    { id: 'protection', label: 'Channel Protection' },
    { id: 'notifications', label: 'Notifications' },
    { id: 'billing', label: 'Subscription & Billing' },
    { id: 'onboarding', label: 'First-Time Onboarding' },
    { id: 'settings', label: 'Application Settings' },
    { id: 'support', label: 'Help & Support' },
    { id: 'login', label: 'Account / Sign In' }
  ];

  let stats = $derived({
    total: jobs.length,
    detected: jobs.filter((j) => j.state === 'DETECTED' || j.state === 'WAITING_FOR_FILE_STABILITY').length,
    waiting: jobs.filter((j) => ['VALIDATING', 'DUPLICATE_CHECK', 'CREDIT_RESERVED', 'QUEUED', 'READY'].includes(j.state)).length,
    analysing: jobs.filter((j) => ['EXTRACTING_CONTENT', 'TRANSCRIBING', 'GENERATING_METADATA', 'COMPLIANCE_CHECK'].includes(j.state)).length,
    uploading: jobs.filter((j) => j.state === 'UPLOADING').length,
    scheduled: jobs.filter((j) => j.state === 'SCHEDULED').length,
    uploaded: jobs.filter((j) => j.state === 'UPLOAD_ACCEPTED').length,
    published: jobs.filter((j) => j.state === 'PUBLISHED' || j.state === 'COMPLETED').length,
    failed: jobs.filter((j) => j.state === 'FAILED').length,
    duplicates: jobs.filter((j) => j.state === 'DUPLICATE').length,
    review: jobs.filter((j) => j.state === 'REVIEW_REQUIRED').length
  });

  let filteredJobs = $derived(
    jobs.filter((j) => {
      const matchesState = stateFilter === 'ALL' || j.state === stateFilter;
      const q = searchQuery.trim().toLowerCase();
      const matchesQuery =
        !q ||
        j.original_filename.toLowerCase().includes(q) ||
        j.current_filename.toLowerCase().includes(q) ||
        (j.generated_metadata?.youtube?.title ?? '').toLowerCase().includes(q);
      return matchesState && matchesQuery;
    })
  );

  async function refreshFromWails() {
    const w = window as unknown as {
      go?: {
        main?: {
          App?: {
            ListLocalJobs?: () => Promise<VideoJob[]>;
            GetSavedState?: () => Promise<{ backend_url?: string; signed_in?: boolean; monitored_folder?: string }>;
          };
        };
      };
    };
    if (w.go?.main?.App?.GetSavedState) {
      try {
        const st = await w.go.main.App.GetSavedState();
        if (st?.backend_url) backendURL = st.backend_url;
        signedIn = Boolean(st?.signed_in);
        if (st?.monitored_folder && !monitoredFolders.includes(st.monitored_folder)) {
          monitoredFolders = [st.monitored_folder];
        }
      } catch {
        // ignore
      }
    }
    if (w.go?.main?.App?.ListLocalJobs) {
      try {
        const res = await w.go.main.App.ListLocalJobs();
        jobs = res ?? [];
      } catch {
        // Keep current list on transient IPC error
      }
    }
  }

  async function submitAuth(e: SubmitEvent) {
    e.preventDefault();
    authMessage = '';
    const w = window as unknown as {
      go?: {
        main?: {
          App?: {
            SignIn?: (u: string, em: string, pw: string) => Promise<string>;
            RegisterAccount?: (u: string, fn: string, em: string, pw: string) => Promise<string>;
          };
        };
      };
    };
    try {
      if (authMode === 'login' && w.go?.main?.App?.SignIn) {
        await w.go.main.App.SignIn(backendURL, authEmail, authPassword);
      } else if (authMode === 'register' && w.go?.main?.App?.RegisterAccount) {
        await w.go.main.App.RegisterAccount(backendURL, authFullName, authEmail, authPassword);
      }
      signedIn = true;
      authMessage = 'Signed in! Now go to Connected Accounts to connect YouTube or Instagram.';
    } catch (err) {
      authMessage = `Error: ${err}`;
    }
  }

  async function confirmOAuth(platform: 'youtube' | 'instagram') {
    oauthMessage = '';
    const w = window as unknown as {
      go?: {
        main?: {
          App?: {
            ConnectPlatformOAuth?: (p: string) => Promise<{ configured?: boolean; auth_url?: string }>;
          };
        };
      };
    };
    if (!w.go?.main?.App?.ConnectPlatformOAuth) return;
    try {
      const res = await w.go.main.App.ConnectPlatformOAuth(platform);
      if (res?.configured) {
        oauthMessage = `Opened ${platform.toUpperCase()} OAuth login in your browser. Complete login there.`;
        if (platform === 'youtube') ytConnected = true;
        if (platform === 'instagram') igConnected = true;
      } else {
        oauthMessage = `${platform.toUpperCase()} OAuth credentials (GOOGLE_CLIENT_ID / META_APP_ID) are not configured on the backend yet.`;
      }
    } catch (err) {
      oauthMessage = `${err}`;
    } finally {
      ytConfirmOpen = false;
      igConfirmOpen = false;
    }
  }

  onMount(() => {
    refreshFromWails();
    const rt = (window as unknown as { runtime?: { EventsOn?: (name: string, cb: (data: VideoJob) => void) => void } }).runtime;
    if (rt?.EventsOn) {
      rt.EventsOn('video:detected', (job) => {
        jobs = [job, ...jobs.filter((x) => x.id !== job.id)];
      });
      rt.EventsOn('video:updated', (job) => {
        jobs = jobs.map((x) => (x.id === job.id ? job : x));
      });
      rt.EventsOn('video:progress', (job) => {
        jobs = jobs.map((x) => (x.id === job.id ? job : x));
      });
    }
  });

  async function addFolder() {
    if (!newFolderPath.trim()) return;
    const w = window as unknown as { go?: { main?: { App?: { AddMonitoredFolder?: (p: string) => Promise<void> } } } };
    if (w.go?.main?.App?.AddMonitoredFolder) {
      await w.go.main.App.AddMonitoredFolder(newFolderPath.trim());
    }
    monitoredFolders = [...monitoredFolders, newFolderPath.trim()];
    newFolderPath = '';
  }

  function formatBytes(b: number): string {
    if (!b) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB'];
    const i = Math.min(Math.floor(Math.log(b) / Math.log(1024)), units.length - 1);
    return `${(b / Math.pow(1024, i)).toFixed(1)} ${units[i]}`;
  }
</script>

<div class={darkMode ? 'shell' : 'shell light'}>
  <aside class="sidebar">
    <div class="brand">
      <h1>Auto Video Uploader</h1>
      <span class={agentStatus === 'online' ? 'badge online' : 'badge'}>{agentStatus.toUpperCase()}</span>
    </div>
    <nav>
      {#each navItems as item}
        <button
          class={activePage === item.id ? 'nav-btn active' : 'nav-btn'}
          onclick={() => (activePage = item.id)}
        >
          {item.label}
        </button>
      {/each}
    </nav>
    <div class="sidebar-footer">
      <button class="secondary-btn" onclick={() => (darkMode = !darkMode)}>
        {darkMode ? 'Light Theme' : 'Dark Theme'}
      </button>
      <label class="toggle">
        <input type="checkbox" bind:checked={autoPublish} />
        <span>Auto-Publishing {autoPublish ? 'ON' : 'PAUSED'}</span>
      </label>
    </div>
  </aside>

  <main class="content">
    {#if activePage === 'dashboard'}
      <header class="page-header">
        <div>
          <h2>Real-Time Customer Dashboard</h2>
          <p class="muted">Create your videos. Drop them into a folder. We handle everything else.</p>
        </div>
        <div class="header-actions">
          <span class="pill">Credits: {remainingCredits}</span>
          <span class="pill">Interval: {sameDateInterval} min</span>
          <span class="pill">{timezone} @ {publishTime}</span>
        </div>
      </header>

      {#if !signedIn || (!ytConnected && !igConnected)}
        <section class="panel" style="margin-bottom: 1rem; border-color: #f59e0b;">
          <strong>Action Required:</strong>
          {#if !signedIn}
            Please <button class="mini-btn" onclick={() => (activePage = 'login')}>Sign In / Register</button> first, then
          {/if}
          connect your <button class="mini-btn" onclick={() => (activePage = 'accounts')}>YouTube / Instagram Account</button> so videos can be uploaded.
        </section>
      {/if}

      <section class="stats-grid">
        <div class="stat-card"><span>In Monitored Folders</span><strong>{stats.total}</strong></div>
        <div class="stat-card"><span>Newly Detected</span><strong>{stats.detected}</strong></div>
        <div class="stat-card"><span>Waiting</span><strong>{stats.waiting}</strong></div>
        <div class="stat-card"><span>Analysing / Whisper</span><strong>{stats.analysing}</strong></div>
        <div class="stat-card"><span>Uploading</span><strong>{stats.uploading}</strong></div>
        <div class="stat-card"><span>Scheduled</span><strong>{stats.scheduled}</strong></div>
        <div class="stat-card"><span>Uploaded</span><strong>{stats.uploaded}</strong></div>
        <div class="stat-card"><span>Publicly Published</span><strong>{stats.published}</strong></div>
        <div class="stat-card warn"><span>Review Required</span><strong>{stats.review}</strong></div>
        <div class="stat-card danger"><span>Failed</span><strong>{stats.failed}</strong></div>
        <div class="stat-card"><span>Duplicates Prevented</span><strong>{stats.duplicates}</strong></div>
      </section>

      <section class="panel">
        <div class="toolbar">
          <input type="search" placeholder="Search filename or generated title..." bind:value={searchQuery} />
          <select bind:value={stateFilter}>
            <option value="ALL">All States</option>
            <option value="DETECTED">Detected</option>
            <option value="QUEUED">Queued</option>
            <option value="UPLOADING">Uploading</option>
            <option value="SCHEDULED">Scheduled</option>
            <option value="UPLOAD_ACCEPTED">Uploaded</option>
            <option value="PUBLISHED">Published</option>
            <option value="REVIEW_REQUIRED">Review Required</option>
            <option value="DUPLICATE">Duplicate</option>
            <option value="FAILED">Failed</option>
          </select>
        </div>

        {#if filteredJobs.length === 0}
          <div class="empty-state">
            <p>No videos detected yet. Add a monitored folder and drop a date-named video (e.g., <code>29_12_26.mp4</code>).</p>
          </div>
        {:else}
          <div class="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Original / Current File</th>
                  <th>Size & Duration</th>
                  <th>Status & Progress</th>
                  <th>Scheduled (UTC)</th>
                  <th>YouTube</th>
                  <th>Instagram</th>
                  <th>Compliance</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {#each filteredJobs as job}
                  <tr>
                    <td>
                      <strong>{job.original_filename}</strong>
                      <div class="muted small">{job.current_filename}</div>
                    </td>
                    <td>{formatBytes(job.file_size_bytes)} · {Math.round(job.duration_seconds)}s</td>
                    <td>
                      <span class="status-tag">{job.state}</span>
                      {#if job.state === 'UPLOADING'}
                        <progress value={job.upload_progress_pct} max="100"></progress>
                        <span class="small">{job.upload_progress_pct}%</span>
                      {/if}
                    </td>
                    <td>{job.scheduled_publish_at ?? '—'}</td>
                    <td>{job.youtube_status}</td>
                    <td>{job.instagram_status}</td>
                    <td><span class="comp-{job.compliance_decision}">{job.compliance_decision}</span></td>
                    <td>
                      <button class="mini-btn" onclick={() => (editingJob = job)}>Edit</button>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </section>
    {:else if activePage === 'calendar'}
      <header class="page-header">
        <h2>Publishing Calendar</h2>
        <div class="header-actions">
          <button class="secondary-btn" onclick={() => (calendarView = 'month')}>Month</button>
          <button class="secondary-btn" onclick={() => (calendarView = 'week')}>Week</button>
          <button class="secondary-btn" onclick={() => (calendarView = 'day')}>Day</button>
        </div>
      </header>
      <section class="panel">
        <p class="muted">Active view: <strong>{calendarView.toUpperCase()}</strong> · Same-date interval: <strong>{sameDateInterval} minutes</strong></p>
        {#each jobs.filter((j) => j.scheduled_publish_at) as job}
          <div class="calendar-item">
            <span>{job.scheduled_publish_at}</span>
            <strong>{job.original_filename}</strong>
            <span>YT: {job.youtube_status} | IG: {job.instagram_status}</span>
          </div>
        {:else}
          <div class="empty-state">No scheduled publications yet.</div>
        {/each}
      </section>
    {:else if activePage === 'folders'}
      <header class="page-header"><h2>Monitored Folders</h2></header>
      <section class="panel">
        <div class="toolbar">
          <input type="text" placeholder="C:\Users\You\Videos\AutoUpload" bind:value={newFolderPath} />
          <button class="primary-btn" onclick={addFolder}>Add Folder</button>
        </div>
        <ul>
          {#each monitoredFolders as folder}
            <li>{folder}</li>
          {:else}
            <li class="muted">No folders added yet.</li>
          {/each}
        </ul>
      </section>
    {:else if activePage === 'onboarding'}
      <header class="page-header"><h2>First-Time Customer Onboarding (Step {onboardingStep}/6)</h2></header>
      <section class="panel">
        <p>1. Sign In → 2. Select Subscription → 3. Connect YouTube/Instagram (Official OAuth) → 4. Select Local Folder → 5. Configure Timezone & Time → 6. Accept Automation Consent.</p>
        <label class="toggle">
          <input type="checkbox" bind:checked={ownershipConfirmed} />
          <span>I confirm I own or hold publishing rights to videos placed in monitored folders.</span>
        </label>
        <label class="toggle">
          <input type="checkbox" bind:checked={consentAccepted} />
          <span>I authorize automatic uploading and scheduling of date-named videos in monitored folders.</span>
        </label>
        <button class="primary-btn" disabled={!ownershipConfirmed || !consentAccepted} onclick={() => (autoPublish = true)}>
          Enable Automatic Publishing
        </button>
      </section>
    {:else if activePage === 'accounts'}
      <header class="page-header"><h2>Connected Social Media Accounts</h2></header>
      <section class="panel">
        <p class="muted">Connections use official OAuth only. Review requested permissions and click Confirm to authorize.</p>
        <div class="header-actions" style="margin-top: 1rem;">
          <button class="primary-btn" onclick={() => (ytConfirmOpen = true)}>
            {ytConnected ? 'YouTube Connected (Reconnect)' : 'Connect YouTube'}
          </button>
          <button class="primary-btn" onclick={() => (igConfirmOpen = true)}>
            {igConnected ? 'Instagram Connected (Reconnect)' : 'Connect Instagram (Business/Creator)'}
          </button>
        </div>

        {#if ytConfirmOpen}
          <div class="panel" style="margin-top: 1rem;">
            <h3>Confirm YouTube Permissions</h3>
            <ul>
              <li><code>youtube.upload</code> — Upload and schedule videos &amp; Shorts on your channel</li>
              <li><code>youtube.readonly</code> — Verify your channel ID and title</li>
            </ul>
            <div class="header-actions">
              <button class="primary-btn" onclick={() => confirmOAuth('youtube')}>Confirm &amp; Connect YouTube</button>
              <button class="secondary-btn" onclick={() => (ytConfirmOpen = false)}>Cancel</button>
            </div>
          </div>
        {/if}

        {#if igConfirmOpen}
          <div class="panel" style="margin-top: 1rem;">
            <h3>Confirm Instagram Permissions</h3>
            <p class="muted small">Requires an Instagram Business or Creator account (personal accounts are not supported by Meta API).</p>
            <ul>
              <li><code>instagram_business_basic</code> — Verify your Business/Creator profile</li>
              <li><code>instagram_business_content_publish</code> — Publish Reels to your account</li>
            </ul>
            <div class="header-actions">
              <button class="primary-btn" onclick={() => confirmOAuth('instagram')}>Confirm &amp; Connect Instagram</button>
              <button class="secondary-btn" onclick={() => (igConfirmOpen = false)}>Cancel</button>
            </div>
          </div>
        {/if}

        {#if oauthMessage}
          <p style="margin-top: 1rem;">{oauthMessage}</p>
        {/if}
      </section>
    {:else if activePage === 'login'}
      <header class="page-header"><h2>Account / Sign In</h2></header>
      <section class="panel settings-form">
        <div class="header-actions">
          <button class={authMode === 'login' ? 'primary-btn' : 'secondary-btn'} onclick={() => (authMode = 'login')}>Sign In</button>
          <button class={authMode === 'register' ? 'primary-btn' : 'secondary-btn'} onclick={() => (authMode = 'register')}>Register</button>
        </div>
        <form class="settings-form" onsubmit={submitAuth}>
          <label>Backend Server URL <input type="url" required bind:value={backendURL} /></label>
          {#if authMode === 'register'}
            <label>Full Name <input type="text" required bind:value={authFullName} /></label>
          {/if}
          <label>Email <input type="email" required bind:value={authEmail} /></label>
          <label>Password (min 8 chars) <input type="password" required minlength="8" bind:value={authPassword} /></label>
          <button class="primary-btn" type="submit">{authMode === 'login' ? 'Sign In' : 'Create Account'}</button>
        </form>
        {#if authMessage}<p>{authMessage}</p>{/if}
      </section>
    {:else if activePage === 'billing'}
      <header class="page-header"><h2>Subscription &amp; Billing</h2></header>
      <section class="panel">
        <p><strong>Payment methods are currently disabled.</strong> You are on Free Early Access ({remainingCredits} credits remaining).</p>
      </section>
    {:else if activePage === 'settings'}
      <header class="page-header"><h2>Application Settings</h2></header>
      <section class="panel settings-form">
        <label>Timezone <input type="text" bind:value={timezone} /></label>
        <label>Default Publish Time ("live" or 24h HH:MM) <input type="text" bind:value={publishTime} /></label>
        <label>Same-Date Interval (minutes, min 2) <input type="number" min="2" bind:value={sameDateInterval} /></label>
        <label class="toggle">
          <input type="checkbox" bind:checked={autoStartWindows} />
          <span>Start automatically with Windows (runs in system tray)</span>
        </label>
      </section>
    {:else}
      <header class="page-header"><h2>{navItems.find((n) => n.id === activePage)?.label}</h2></header>
      <section class="panel">
        <p class="muted">Connected to local SQLite WAL storage and centralized Go API. All actions respect strict tenant isolation and official API policies.</p>
      </section>
    {/if}

    {#if editingJob}
      <div class="modal">
        <div class="modal-card">
          <h3>Edit Metadata: {editingJob.original_filename}</h3>
          <label>YouTube Title <input type="text" bind:value={editingJob.generated_metadata.youtube.title} /></label>
          <label>YouTube Description <textarea rows="3" bind:value={editingJob.generated_metadata.youtube.description}></textarea></label>
          <label>Instagram Caption <textarea rows="3" bind:value={editingJob.generated_metadata.instagram.caption}></textarea></label>
          <div class="header-actions">
            <button class="primary-btn" onclick={() => (editingJob = null)}>Save</button>
            <button class="secondary-btn" onclick={() => (editingJob = null)}>Close</button>
          </div>
        </div>
      </div>
    {/if}
  </main>
</div>

<style>
  .shell { display: flex; min-height: 100vh; background: #0f172a; color: #e2e8f0; font-family: system-ui, -apple-system, sans-serif; }
  .shell.light { background: #f8fafc; color: #0f172a; }
  .sidebar { width: 250px; background: #1e293b; padding: 1rem; display: flex; flex-direction: column; gap: 1rem; border-right: 1px solid #334155; }
  .shell.light .sidebar { background: #ffffff; border-right: 1px solid #e2e8f0; }
  .brand h1 { font-size: 1rem; margin: 0 0 0.25rem; }
  .badge { font-size: 0.7rem; padding: 0.15rem 0.5rem; border-radius: 999px; background: #475569; }
  .badge.online { background: #16a34a; color: #fff; }
  nav { display: flex; flex-direction: column; gap: 0.25rem; flex: 1; }
  .nav-btn { text-align: left; background: transparent; border: none; color: inherit; padding: 0.55rem 0.75rem; border-radius: 0.4rem; cursor: pointer; font-size: 0.88rem; }
  .nav-btn.active { background: #2563eb; color: #fff; }
  .content { flex: 1; padding: 1.5rem; overflow-y: auto; }
  .page-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 1.25rem; flex-wrap: wrap; gap: 1rem; }
  .muted { color: #94a3b8; }
  .small { font-size: 0.78rem; }
  .header-actions { display: flex; gap: 0.5rem; align-items: center; flex-wrap: wrap; }
  .pill { background: #1e293b; border: 1px solid #334155; padding: 0.35rem 0.75rem; border-radius: 999px; font-size: 0.82rem; }
  .stats-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 0.75rem; margin-bottom: 1.25rem; }
  .stat-card { background: #1e293b; border: 1px solid #334155; border-radius: 0.6rem; padding: 0.85rem; display: flex; flex-direction: column; gap: 0.35rem; }
  .shell.light .stat-card, .shell.light .panel, .shell.light .pill { background: #ffffff; border-color: #cbd5e1; }
  .stat-card span { font-size: 0.78rem; color: #94a3b8; }
  .stat-card strong { font-size: 1.4rem; }
  .stat-card.warn strong { color: #f59e0b; }
  .stat-card.danger strong { color: #ef4444; }
  .panel { background: #1e293b; border: 1px solid #334155; border-radius: 0.6rem; padding: 1rem; }
  .toolbar { display: flex; gap: 0.75rem; margin-bottom: 1rem; }
  input, select, textarea { background: #0f172a; color: inherit; border: 1px solid #334155; border-radius: 0.4rem; padding: 0.45rem 0.65rem; }
  .shell.light input, .shell.light select, .shell.light textarea { background: #f8fafc; border-color: #cbd5e1; }
  .table-wrap { overflow-x: auto; }
  table { width: 100%; border-collapse: collapse; font-size: 0.86rem; }
  th, td { text-align: left; padding: 0.6rem; border-bottom: 1px solid #334155; }
  .primary-btn { background: #2563eb; color: #fff; border: none; padding: 0.5rem 1rem; border-radius: 0.4rem; cursor: pointer; }
  .secondary-btn { background: #334155; color: #fff; border: none; padding: 0.45rem 0.85rem; border-radius: 0.4rem; cursor: pointer; }
  .mini-btn { background: #334155; color: #fff; border: none; padding: 0.25rem 0.55rem; border-radius: 0.3rem; cursor: pointer; }
  .toggle { display: flex; align-items: center; gap: 0.5rem; font-size: 0.84rem; margin: 0.5rem 0; }
  .empty-state { padding: 2rem; text-align: center; color: #94a3b8; }
  .settings-form { display: flex; flex-direction: column; gap: 0.85rem; max-width: 480px; }
  .settings-form label { display: flex; flex-direction: column; gap: 0.3rem; }
  .modal { position: fixed; inset: 0; background: rgba(0, 0, 0, 0.65); display: grid; place-items: center; }
  .modal-card { background: #1e293b; padding: 1.5rem; border-radius: 0.75rem; width: min(520px, 92vw); display: flex; flex-direction: column; gap: 0.75rem; }
  .calendar-item { display: flex; justify-content: space-between; padding: 0.6rem 0; border-bottom: 1px solid #334155; }
</style>
