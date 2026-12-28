<script lang="ts">
  import { onMount } from 'svelte';

  type PageId =
    | 'overview'
    | 'folder'
    | 'queue'
    | 'calendar'
    | 'accounts'
    | 'protection'
    | 'settings';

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
    youtube_status: string;
    youtube_url?: string;
    instagram_status: string;
    compliance_decision: 'PENDING' | 'GREEN' | 'YELLOW' | 'RED';
    failure_reason?: string;
    generated_metadata?: {
      youtube?: {
        title?: string;
        description?: string;
        hashtags?: string[];
        tags?: string[];
      };
    };
  }

  let activePage = $state<PageId>('overview');
  let darkMode = $state(true);
  let ytConnected = $state(false);
  let ytChannelName = $state('');
  let folderPath = $state('');
  let privacyStatus = $state<'private' | 'unlisted' | 'public'>('private');
  let folderSaved = $state(false);
  let watcherActive = $state(false);
  let toast = $state<{ type: 'ok' | 'warn' | 'err'; text: string } | null>(null);
  let jobs = $state<VideoJob[]>([]);
  let searchQuery = $state('');
  let stateFilter = $state('ALL');
  let editingJob = $state<VideoJob | null>(null);
  let ytModalOpen = $state(false);
  let connectingYT = $state(false);
  let autoStartWindows = $state(true);
  let cooldownMinutes = $state(3);
  let backendURL = $state('http://localhost:8080');

  const navItems: { id: PageId; label: string; icon: string }[] = [
    { id: 'overview', label: 'Overview', icon: 'dashboard' },
    { id: 'folder', label: 'Watch Folder', icon: 'folder' },
    { id: 'queue', label: 'Upload Queue', icon: 'queue' },
    { id: 'calendar', label: 'Schedule', icon: 'calendar' },
    { id: 'accounts', label: 'YouTube Sync', icon: 'youtube' },
    { id: 'protection', label: 'Safety Checks', icon: 'shield' },
    { id: 'settings', label: 'Settings', icon: 'settings' }
  ];

  let stats = $derived({
    total: jobs.length,
    today: jobs.filter((j) => ['DETECTED', 'QUEUED', 'UPLOADING', 'WAITING_FOR_FILE_STABILITY'].includes(j.state)).length,
    scheduled: jobs.filter((j) => j.state === 'SCHEDULED').length,
    uploaded: jobs.filter((j) => ['UPLOAD_ACCEPTED', 'PUBLISHED', 'COMPLETED'].includes(j.state)).length,
    review: jobs.filter((j) => ['REVIEW_REQUIRED', 'PAST_DATE'].includes(j.state)).length,
    failed: jobs.filter((j) => j.state === 'FAILED').length
  });

  let filteredJobs = $derived(
    jobs.filter((j) => {
      const matchState = stateFilter === 'ALL' || j.state === stateFilter;
      const q = searchQuery.trim().toLowerCase();
      const matchQuery =
        !q ||
        j.original_filename.toLowerCase().includes(q) ||
        j.current_filename.toLowerCase().includes(q) ||
        (j.generated_metadata?.youtube?.title ?? '').toLowerCase().includes(q);
      return matchState && matchQuery;
    })
  );

  function showToast(type: 'ok' | 'warn' | 'err', text: string) {
    toast = { type, text };
    setTimeout(() => {
      if (toast?.text === text) toast = null;
    }, 5000);
  }

  function wailsApp() {
    return (
      window as unknown as {
        go?: {
          main?: {
            App?: {
              ListLocalJobs?: () => Promise<VideoJob[]>;
              GetSavedState?: () => Promise<{ backend_url?: string; signed_in?: boolean; monitored_folder?: string }>;
              AddMonitoredFolder?: (p: string) => Promise<void>;
              ConnectPlatformOAuth?: (p: string) => Promise<{ configured?: boolean; auth_url?: string }>;
              SetWindowsAutoStart?: (enabled: boolean) => Promise<void>;
            };
          };
        };
      }
    ).go?.main?.App;
  }

  async function refreshState() {
    const app = wailsApp();
    if (app?.GetSavedState) {
      try {
        const st = await app.GetSavedState();
        if (st?.backend_url) backendURL = st.backend_url;
        if (st?.monitored_folder) {
          folderPath = st.monitored_folder;
          folderSaved = true;
          watcherActive = true;
        }
      } catch {
        // ignore transient startup read errors
      }
    }
    if (app?.ListLocalJobs) {
      try {
        jobs = (await app.ListLocalJobs()) ?? [];
      } catch {
        // ignore
      }
    }
    // Also check backend HTTP API if running locally (so preview & live sync work seamlessly)
    try {
      const cfgRes = await fetch(`${backendURL}/api/v1/public/config`);
      if (cfgRes.ok) {
        const cfg = await cfgRes.json();
        if (cfg.allow_guest_mode) {
          const sRes = await fetch(`${backendURL}/api/v1/auth/local-session`, { method: 'POST' });
          if (sRes.ok) {
            const { access_token } = await sRes.json();
            const [accRes, vidRes, wRes] = await Promise.all([
              fetch(`${backendURL}/api/v1/accounts`, { headers: { Authorization: `Bearer ${access_token}` } }),
              fetch(`${backendURL}/api/v1/videos`, { headers: { Authorization: `Bearer ${access_token}` } }),
              fetch(`${backendURL}/api/v1/local-folder/watch`, { headers: { Authorization: `Bearer ${access_token}` } })
            ]);
            if (accRes.ok) {
              const a = await accRes.json();
              const yt = (a.accounts ?? []).find((x: { platform: string; status: string }) => x.platform === 'youtube' && x.status === 'connected');
              if (yt) {
                ytConnected = true;
                ytChannelName = yt.display_name || 'YouTube Channel';
              }
            }
            if (vidRes.ok && jobs.length === 0) {
              const v = await vidRes.json();
              jobs = v.items ?? [];
            }
            if (wRes.ok) {
              const w = await wRes.json();
              if (w.configured && w.watch?.folder_path) {
                if (!folderPath) folderPath = w.watch.folder_path;
                folderSaved = true;
                watcherActive = Boolean(w.watch.auto_enabled);
              }
            }
          }
        }
      }
    } catch {
      // Running fully offline
    }
  }

  onMount(() => {
    refreshState();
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

  async function connectYouTubeWithGoogle() {
    connectingYT = true;
    try {
      const app = wailsApp();
      if (app?.ConnectPlatformOAuth) {
        const res = await app.ConnectPlatformOAuth('youtube');
        if (res?.configured) {
          ytConnected = true;
          ytModalOpen = false;
          showToast('ok', 'Google Sign-In opened in your browser. Complete authorization to finish syncing.');
        } else {
          showToast('warn', 'Google Sign-In is temporarily unavailable on this server.');
        }
        return;
      }
      // Browser fallback when previewing the desktop UI
      const sRes = await fetch(`${backendURL}/api/v1/auth/local-session`, { method: 'POST' });
      const { access_token } = await sRes.json();
      const oRes = await fetch(`${backendURL}/api/v1/oauth/youtube/start`, {
        headers: { Authorization: `Bearer ${access_token}` }
      });
      const oData = await oRes.json();
      if (oData.configured && oData.auth_url) {
        window.open(oData.auth_url, '_blank');
        ytModalOpen = false;
        showToast('ok', 'Opened Google Sign-In in your browser.');
      } else {
        showToast('warn', 'Google Sign-In is temporarily unavailable on this server.');
      }
    } catch {
      showToast('err', 'Could not reach the background service. Please try again.');
    } finally {
      connectingYT = false;
    }
  }

  async function saveWatchedFolder() {
    const trimmed = folderPath.trim();
    if (!trimmed) {
      showToast('warn', 'Please paste a folder path on your PC first.');
      return;
    }
    try {
      const app = wailsApp();
      if (app?.AddMonitoredFolder) {
        await app.AddMonitoredFolder(trimmed);
      }
      // Also persist to local backend watcher if available
      const sRes = await fetch(`${backendURL}/api/v1/auth/local-session`, { method: 'POST' }).catch(() => null);
      if (sRes?.ok) {
        const { access_token } = await sRes.json();
        const wRes = await fetch(`${backendURL}/api/v1/local-folder/watch`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${access_token}` },
          body: JSON.stringify({
            folder_path: trimmed,
            privacy_status: privacyStatus,
            timezone: 'Asia/Kolkata',
            auto_enabled: true
          })
        });
        if (!wRes.ok) {
          const err = await wRes.json().catch(() => ({}));
          showToast('err', err.error || 'Could not watch that folder.');
          return;
        }
      }
      folderSaved = true;
      watcherActive = true;
      showToast('ok', 'Folder saved! Background auto-uploader is now active.');
    } catch {
      folderSaved = true;
      watcherActive = true;
      showToast('ok', 'Folder saved locally.');
    }
  }

  async function toggleAutoStart() {
    autoStartWindows = !autoStartWindows;
    const app = wailsApp();
    if (app?.SetWindowsAutoStart) {
      await app.SetWindowsAutoStart(autoStartWindows).catch(() => {});
    }
  }

  function formatBytes(b: number): string {
    if (!b) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB'];
    const i = Math.min(Math.floor(Math.log(b) / Math.log(1024)), units.length - 1);
    return `${(b / Math.pow(1024, i)).toFixed(1)} ${units[i]}`;
  }

  function stateLabel(state: string): string {
    switch (state) {
      case 'UPLOAD_ACCEPTED': return 'Uploaded';
      case 'SCHEDULED': return 'Scheduled';
      case 'PUBLISHED': return 'Published';
      case 'UPLOADING': return 'Uploading';
      case 'QUEUED': return 'Queued';
      case 'REVIEW_REQUIRED': return 'Review';
      case 'FAILED': return 'Failed';
      default: return state.replaceAll('_', ' ');
    }
  }

  function stateClass(state: string): string {
    if (['UPLOAD_ACCEPTED', 'PUBLISHED', 'COMPLETED'].includes(state)) return 'pill-ok';
    if (['SCHEDULED', 'UPLOADING', 'QUEUED'].includes(state)) return 'pill-blue';
    if (['REVIEW_REQUIRED', 'PAST_DATE'].includes(state)) return 'pill-warn';
    if (state === 'FAILED') return 'pill-err';
    return 'pill-muted';
  }
</script>

<div class={darkMode ? 'app' : 'app light'}>
  <!-- Sidebar -->
  <aside class="sidebar">
    <div class="brand">
      <div class="logo-mark" aria-hidden="true">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
          <path d="M12 19V5"/>
          <path d="m5 12 7-7 7 7"/>
        </svg>
      </div>
      <div class="brand-text">
        <span class="brand-name">AutoUploader</span>
        <span class="brand-sub">Desktop Studio</span>
      </div>
    </div>

    <nav class="nav">
      {#each navItems as item}
        <button
          class={activePage === item.id ? 'nav-item active' : 'nav-item'}
          onclick={() => (activePage = item.id)}
        >
          <span class="nav-icon" aria-hidden="true">
            {#if item.icon === 'dashboard'}
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2"><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></svg>
            {:else if item.icon === 'folder'}
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2"><path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/></svg>
            {:else if item.icon === 'queue'}
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2"><path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/></svg>
            {:else if item.icon === 'calendar'}
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2"><rect x="3" y="4" width="18" height="18" rx="2"/><path d="M16 2v4M8 2v4M3 10h18"/></svg>
            {:else if item.icon === 'youtube'}
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2"><path d="M22.54 6.42a2.78 2.78 0 0 0-1.94-2C18.88 4 12 4 12 4s-6.88 0-8.6.46a2.78 2.78 0 0 0-1.94 2A29 29 0 0 0 1 11.75a29 29 0 0 0 .46 5.33A2.78 2.78 0 0 0 3.4 19c1.72.46 8.6.46 8.6.46s6.88 0 8.6-.46a2.78 2.78 0 0 0 1.94-2 29 29 0 0 0 .46-5.25 29 29 0 0 0-.46-5.33z"/><polygon points="9.75 15.02 15.5 11.75 9.75 8.48 9.75 15.02"/></svg>
            {:else if item.icon === 'shield'}
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/></svg>
            {:else}
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>
            {/if}
          </span>
          <span>{item.label}</span>
          {#if item.id === 'accounts' && ytConnected}
            <span class="dot dot-ok" title="YouTube connected"></span>
          {:else if item.id === 'folder' && watcherActive}
            <span class="dot dot-live" title="Watcher active"></span>
          {/if}
        </button>
      {/each}
    </nav>

    <div class="sidebar-footer">
      <div class="watcher-chip">
        <span class={watcherActive ? 'pulse-dot' : 'dot dot-muted'}></span>
        <div>
          <div class="chip-title">{watcherActive ? 'Auto-Watcher Active' : 'Waiting for Folder'}</div>
          <div class="chip-sub">{cooldownMinutes} min gap · Date priority</div>
        </div>
      </div>
      <button class="theme-btn" onclick={() => (darkMode = !darkMode)}>
        {darkMode ? 'Switch to Light' : 'Switch to Dark'}
      </button>
    </div>
  </aside>

  <!-- Main Workspace -->
  <main class="main">
    <header class="topbar">
      <div>
        <h1 class="page-title">
          {#if activePage === 'overview'}Studio Overview
          {:else if activePage === 'folder'}Watch Folder
          {:else if activePage === 'queue'}Upload Queue
          {:else if activePage === 'calendar'}Publishing Schedule
          {:else if activePage === 'accounts'}YouTube Connection
          {:else if activePage === 'protection'}Safety &amp; Compliance
          {:else}Settings{/if}
        </h1>
        <p class="page-subtitle">Drop videos named <code>DD_MM_YYYY.mp4</code> — we analyze, write metadata, and upload automatically.</p>
      </div>
      <div class="topbar-actions">
        {#if ytConnected}
          <span class="status-badge connected">
            <span class="dot dot-ok"></span>
            {ytChannelName || 'YouTube Connected'}
          </span>
        {:else}
          <button class="google-btn" onclick={() => (ytModalOpen = true)}>
            <svg width="16" height="16" viewBox="0 0 48 48" aria-hidden="true">
              <path fill="#FFC107" d="M43.6 20.1H42V20H24v8h11.3C33.6 32.9 29.2 36 24 36c-6.6 0-12-5.4-12-12s5.4-12 12-12c3.1 0 5.8 1.2 8 3l5.7-5.7C34.1 6.1 29.3 4 24 4 13 4 4 13 4 24s9 20 20 20 20-9 20-20c0-1.3-.1-2.6-.4-3.9z"/>
              <path fill="#FF3D00" d="M6.3 14.7l6.6 4.8C14.7 15.1 19 12 24 12c3.1 0 5.8 1.2 8 3l5.7-5.7C34.1 6.1 29.3 4 24 4 16.3 4 9.7 8.3 6.3 14.7z"/>
              <path fill="#4CAF50" d="M24 44c5.2 0 9.9-2 13.4-5.2l-6.2-5.2C29.2 35.1 26.7 36 24 36c-5.2 0-9.6-3.1-11.3-7.5l-6.5 5C9.5 39.6 16.2 44 24 44z"/>
              <path fill="#1976D2" d="M43.6 20.1H42V20H24v8h11.3c-.8 2.2-2.2 4.1-4.1 5.6l6.2 5.2C37 39.2 44 34 44 24c0-1.3-.1-2.6-.4-3.9z"/>
            </svg>
            Sign in with Google
          </button>
        {/if}
      </div>
    </header>

    {#if toast}
      <div class="toast toast-{toast.type}">
        <span>{toast.text}</span>
        <button class="toast-close" onclick={() => (toast = null)}>×</button>
      </div>
    {/if}

    {#if activePage === 'overview'}
      <!-- 2-Step Quick Setup Hero -->
      <section class="setup-grid">
        <div class={ytConnected ? 'setup-card done' : 'setup-card'}>
          <div class="step-row">
            <span class="step-num">{ytConnected ? '✓' : '1'}</span>
            <span class="step-tag">{ytConnected ? 'Synced' : 'Required'}</span>
          </div>
          <h3>Sync YouTube Channel</h3>
          <p class="muted">
            {#if ytConnected}
              Connected to <strong>{ytChannelName}</strong>. Ready to upload and schedule videos automatically.
            {:else}
              No account signup needed — just sign in with Google once to connect your YouTube channel.
            {/if}
          </p>
          <div class="card-actions">
            <button class={ytConnected ? 'btn-ghost' : 'google-btn'} onclick={() => (ytModalOpen = true)}>
              {ytConnected ? 'Manage Channel' : 'Connect with Google'}
            </button>
          </div>
        </div>

        <div class={folderSaved ? 'setup-card done' : 'setup-card'}>
          <div class="step-row">
            <span class="step-num">{folderSaved ? '✓' : '2'}</span>
            <span class="step-tag">{watcherActive ? 'Watching Live' : 'Set Once'}</span>
          </div>
          <h3>Local Video Folder</h3>
          <p class="muted">
            {#if folderSaved}
              Watching <code>{folderPath}</code> in the background. New <strong>today</strong> &amp; <strong>future</strong> videos auto-upload with AI metadata.
            {:else}
              Pick your PC folder once. Today's videos upload immediately, future dates auto-schedule, and past dates wait for review.
            {/if}
          </p>
          <div class="card-actions">
            <button class="btn-primary" onclick={() => (activePage = 'folder')}>
              {folderSaved ? 'Change Folder' : 'Choose Folder'}
            </button>
          </div>
        </div>
      </section>

      <!-- Stats -->
      <section class="stats-row">
        <div class="stat"><span>Total Tracked</span><strong>{stats.total}</strong></div>
        <div class="stat accent-blue"><span>In Progress</span><strong>{stats.today}</strong></div>
        <div class="stat accent-purple"><span>Scheduled</span><strong>{stats.scheduled}</strong></div>
        <div class="stat accent-green"><span>Uploaded</span><strong>{stats.uploaded}</strong></div>
        <div class="stat accent-amber"><span>Past Date Review</span><strong>{stats.review}</strong></div>
      </section>

      <!-- Recent Activity -->
      <section class="panel">
        <div class="panel-head">
          <h2>Recent Videos &amp; AI Metadata</h2>
          <div class="panel-tools">
            <input type="search" placeholder="Search filename or AI title..." bind:value={searchQuery} />
            <select bind:value={stateFilter}>
              <option value="ALL">All Statuses</option>
              <option value="UPLOADING">Uploading</option>
              <option value="SCHEDULED">Scheduled</option>
              <option value="UPLOAD_ACCEPTED">Uploaded</option>
              <option value="REVIEW_REQUIRED">Needs Review</option>
              <option value="FAILED">Failed</option>
            </select>
          </div>
        </div>

        {#if filteredJobs.length === 0}
          <div class="empty">
            <div class="empty-icon">🎬</div>
            <h3>Waiting for your first video</h3>
            <p class="muted">Drop a file like <code>28_12_2026.mp4</code> into your watched folder. It will be analyzed by AI, titled, tagged, and uploaded automatically.</p>
          </div>
        {:else}
          <div class="job-list">
            {#each filteredJobs as job}
              <article class="job-card">
                <div class="job-top">
                  <div>
                    <div class="job-title">
                      <strong>{job.generated_metadata?.youtube?.title || job.original_filename}</strong>
                      <span class="pill {stateClass(job.state)}">{stateLabel(job.state)}</span>
                    </div>
                    <div class="job-meta">
                      <span>{job.original_filename}</span>
                      {#if job.current_filename && job.current_filename !== job.original_filename}
                        <span>→ {job.current_filename}</span>
                      {/if}
                      <span>· {formatBytes(job.file_size_bytes)}</span>
                      {#if job.scheduled_publish_at}
                        <span>· Scheduled: {new Date(job.scheduled_publish_at).toLocaleString()}</span>
                      {/if}
                    </div>
                  </div>
                  <div class="job-actions">
                    {#if job.youtube_url}
                      <a class="btn-ghost sm" href={job.youtube_url} target="_blank" rel="noopener">Watch</a>
                    {/if}
                    <button class="btn-ghost sm" onclick={() => (editingJob = job)}>Details</button>
                  </div>
                </div>
                {#if job.generated_metadata?.youtube?.hashtags?.length || job.generated_metadata?.youtube?.tags?.length}
                  <div class="tag-row">
                    {#each job.generated_metadata?.youtube?.hashtags ?? [] as ht}
                      <span class="tag hash">{ht}</span>
                    {/each}
                    {#each (job.generated_metadata?.youtube?.tags ?? []).slice(0, 5) as tg}
                      <span class="tag">{tg}</span>
                    {/each}
                  </div>
                {/if}
                {#if job.state === 'UPLOADING'}
                  <div class="progress-track">
                    <div class="progress-fill" style="width: {job.upload_progress_pct}%"></div>
                  </div>
                {/if}
              </article>
            {/each}
          </div>
        {/if}
      </section>

    {:else if activePage === 'folder'}
      <section class="panel">
        <div class="panel-head">
          <h2>Background Watch Folder</h2>
          {#if watcherActive}
            <span class="pill pill-ok">Active · Auto-Uploading</span>
          {/if}
        </div>
        <p class="muted">
          Set your folder once. The desktop app silently monitors it every 15 seconds:
        </p>
        <div class="rules-grid">
          <div class="rule-box ok"><strong>Today's Date</strong><span>Analyzed by AI &amp; uploaded immediately based on current time.</span></div>
          <div class="rule-box blue"><strong>Future Date</strong><span>Scheduled automatically on YouTube, earliest date first, with a 3-min gap.</span></div>
          <div class="rule-box warn"><strong>Previous Date</strong><span>Never auto-uploaded — held on your dashboard for your review.</span></div>
        </div>

        <div class="form-row">
          <input class="grow" type="text" placeholder="Example: E:\Youtube-Kids\Auto-upload" bind:value={folderPath} />
          <select bind:value={privacyStatus} aria-label="Default Visibility">
            <option value="private">Private (Safe Test)</option>
            <option value="unlisted">Unlisted</option>
            <option value="public">Public</option>
          </select>
          <button class="btn-primary" onclick={saveWatchedFolder}>Save Folder</button>
        </div>
      </section>

    {:else if activePage === 'accounts'}
      <section class="panel">
        <div class="panel-head">
          <h2>Connected YouTube Account</h2>
        </div>
        <p class="muted">Sign in with Google to authorize automatic video uploads and scheduling. No separate account signup is required.</p>
        <div class="account-card">
          <div class="account-left">
            <div class="yt-badge">YT</div>
            <div>
              <strong>{ytConnected ? ytChannelName : 'No YouTube Channel Synced'}</strong>
              <div class="muted small">{ytConnected ? 'Connected via official Google OAuth' : 'Click Sign in with Google to sync your channel'}</div>
            </div>
          </div>
          <button class={ytConnected ? 'btn-ghost' : 'google-btn'} onclick={() => (ytModalOpen = true)}>
            {ytConnected ? 'Reconnect' : 'Sign in with Google'}
          </button>
        </div>
      </section>

    {:else if activePage === 'calendar'}
      <section class="panel">
        <div class="panel-head"><h2>Upcoming Scheduled Releases</h2></div>
        {#each jobs.filter((j) => j.scheduled_publish_at) as job}
          <div class="schedule-row">
            <span class="sched-date">{new Date(job.scheduled_publish_at!).toLocaleString()}</span>
            <strong>{job.generated_metadata?.youtube?.title || job.original_filename}</strong>
            <span class="pill {stateClass(job.state)}">{stateLabel(job.state)}</span>
          </div>
        {:else}
          <div class="empty">
            <div class="empty-icon">📅</div>
            <h3>No scheduled videos yet</h3>
            <p class="muted">Add a video with a future date like <code>29_12_2026.mp4</code> to your folder and it will appear here automatically.</p>
          </div>
        {/each}
      </section>

    {:else if activePage === 'queue'}
      <section class="panel">
        <div class="panel-head">
          <h2>Live Upload Queue</h2>
          <span class="muted small">Date-priority · {cooldownMinutes}-minute gap between uploads</span>
        </div>
        {#each jobs as job}
          <div class="schedule-row">
            <span><strong>{job.original_filename}</strong></span>
            <span class="muted small">{formatBytes(job.file_size_bytes)}</span>
            <span class="pill {stateClass(job.state)}">{stateLabel(job.state)}</span>
          </div>
        {:else}
          <div class="empty"><p class="muted">Queue is empty.</p></div>
        {/each}
      </section>

    {:else if activePage === 'protection'}
      <section class="panel">
        <div class="panel-head"><h2>Channel Safety &amp; Duplicate Protection</h2></div>
        <div class="rules-grid">
          <div class="rule-box ok"><strong>5-Layer Duplicate Guard</strong><span>SHA-256 hash, filename status suffixes, and upload history prevent accidental re-uploads.</span></div>
          <div class="rule-box blue"><strong>AI Compliance Check</strong><span>Titles, descriptions, hashtags, and tags are checked before every upload.</span></div>
          <div class="rule-box warn"><strong>Past-Date Hold</strong><span>Old files are never silently pushed to your live channel.</span></div>
        </div>
      </section>

    {:else if activePage === 'settings'}
      <section class="panel settings-panel">
        <div class="panel-head"><h2>Application Settings</h2></div>
        <label class="setting-row">
          <div>
            <strong>Start with Windows</strong>
            <div class="muted small">Launch quietly in the background when your PC starts.</div>
          </div>
          <input type="checkbox" checked={autoStartWindows} onchange={toggleAutoStart} />
        </label>
        <label class="setting-row">
          <div>
            <strong>Gap Between Uploads (minutes)</strong>
            <div class="muted small">Minimum cooldown between consecutive uploads.</div>
          </div>
          <input type="number" min="2" max="60" bind:value={cooldownMinutes} class="num-input" />
        </label>
        <label class="setting-row">
          <div>
            <strong>Dark Theme</strong>
            <div class="muted small">Switch between dark studio mode and light mode.</div>
          </div>
          <input type="checkbox" bind:checked={darkMode} />
        </label>
      </section>
    {/if}
  </main>

  <!-- Google OAuth Modal -->
  {#if ytModalOpen}
    <div class="modal-backdrop" role="dialog" aria-modal="true">
      <div class="modal">
        <h3>Sync Your YouTube Channel</h3>
        <p class="muted">You will be redirected to Google to sign in and grant these official permissions:</p>
        <ul class="perm-list">
          <li>Upload and schedule videos on your YouTube channel</li>
          <li>Read your YouTube channel name and ID</li>
        </ul>
        <div class="modal-actions">
          <button class="btn-ghost" onclick={() => (ytModalOpen = false)}>Cancel</button>
          <button class="google-btn" onclick={connectYouTubeWithGoogle} disabled={connectingYT}>
            {connectingYT ? 'Opening Google...' : 'Continue with Google'}
          </button>
        </div>
      </div>
    </div>
  {/if}

  <!-- Metadata Details Modal -->
  {#if editingJob}
    <div class="modal-backdrop" role="dialog" aria-modal="true">
      <div class="modal">
        <h3>{editingJob.original_filename}</h3>
        <div class="meta-block">
          <div class="muted small">AI-Generated Title</div>
          <strong>{editingJob.generated_metadata?.youtube?.title || '—'}</strong>
        </div>
        <div class="meta-block">
          <div class="muted small">Description</div>
          <p>{editingJob.generated_metadata?.youtube?.description || '—'}</p>
        </div>
        {#if editingJob.generated_metadata?.youtube?.tags?.length}
          <div class="tag-row">
            {#each editingJob.generated_metadata.youtube.tags as tg}
              <span class="tag">{tg}</span>
            {/each}
          </div>
        {/if}
        <div class="modal-actions">
          {#if editingJob.youtube_url}
            <a class="btn-primary" href={editingJob.youtube_url} target="_blank" rel="noopener">Open on YouTube</a>
          {/if}
          <button class="btn-ghost" onclick={() => (editingJob = null)}>Close</button>
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  :global(*) { box-sizing: border-box; }
  :global(body) { margin: 0; font-family: 'Inter', system-ui, -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif; }

  .app {
    display: flex;
    min-height: 100vh;
    background: radial-gradient(circle at top right, #172554 0%, #0b1120 45%, #090d16 100%);
    color: #f1f5f9;
  }
  .app.light {
    background: #f1f5f9;
    color: #0f172a;
  }

  /* Sidebar */
  .sidebar {
    width: 248px;
    flex-shrink: 0;
    background: rgba(15, 23, 42, 0.85);
    border-right: 1px solid rgba(148, 163, 184, 0.14);
    padding: 1.25rem 0.9rem;
    display: flex;
    flex-direction: column;
    gap: 1.5rem;
    backdrop-filter: blur(12px);
  }
  .app.light .sidebar { background: #ffffff; border-right-color: #e2e8f0; }

  .brand { display: flex; align-items: center; gap: 0.7rem; padding: 0 0.4rem; }
  .logo-mark {
    width: 36px; height: 36px; border-radius: 10px;
    background: linear-gradient(135deg, #3b82f6 0%, #6366f1 100%);
    color: #fff; display: grid; place-items: center;
    box-shadow: 0 6px 20px rgba(59, 130, 246, 0.35);
  }
  .brand-text { display: flex; flex-direction: column; }
  .brand-name { font-weight: 700; font-size: 0.98rem; letter-spacing: -0.01em; }
  .brand-sub { font-size: 0.72rem; color: #94a3b8; }

  .nav { display: flex; flex-direction: column; gap: 0.25rem; flex: 1; }
  .nav-item {
    display: flex; align-items: center; gap: 0.65rem;
    background: transparent; border: none; color: inherit;
    padding: 0.6rem 0.75rem; border-radius: 10px;
    cursor: pointer; font-size: 0.88rem; font-weight: 500;
    transition: background 0.15s ease, color 0.15s ease;
    text-align: left;
  }
  .nav-item:hover { background: rgba(148, 163, 184, 0.12); }
  .nav-item.active {
    background: linear-gradient(90deg, rgba(59, 130, 246, 0.22), rgba(99, 102, 241, 0.12));
    color: #60a5fa;
    box-shadow: inset 0 0 0 1px rgba(96, 165, 250, 0.35);
  }
  .app.light .nav-item.active { background: #eff6ff; color: #2563eb; }
  .nav-icon { display: grid; place-items: center; opacity: 0.85; }

  .sidebar-footer { display: flex; flex-direction: column; gap: 0.65rem; }
  .watcher-chip {
    display: flex; align-items: center; gap: 0.6rem;
    padding: 0.65rem 0.75rem; border-radius: 10px;
    background: rgba(30, 41, 59, 0.75);
    border: 1px solid rgba(148, 163, 184, 0.14);
  }
  .app.light .watcher-chip { background: #f8fafc; border-color: #e2e8f0; }
  .chip-title { font-size: 0.78rem; font-weight: 600; }
  .chip-sub { font-size: 0.7rem; color: #94a3b8; }

  .dot { width: 8px; height: 8px; border-radius: 999px; margin-left: auto; flex-shrink: 0; }
  .dot-ok { background: #22c55e; }
  .dot-live { background: #3b82f6; }
  .dot-muted { background: #64748b; margin-left: 0; }
  .pulse-dot {
    width: 8px; height: 8px; border-radius: 999px; background: #22c55e;
    box-shadow: 0 0 0 4px rgba(34, 197, 94, 0.22); flex-shrink: 0;
  }

  .theme-btn {
    background: transparent; border: 1px solid rgba(148, 163, 184, 0.2);
    color: #94a3b8; padding: 0.45rem; border-radius: 8px; font-size: 0.78rem; cursor: pointer;
  }
  .theme-btn:hover { color: inherit; border-color: rgba(148, 163, 184, 0.45); }

  /* Main */
  .main { flex: 1; padding: 1.75rem 2rem; overflow-y: auto; max-width: 1220px; }
  .topbar { display: flex; justify-content: space-between; align-items: flex-start; gap: 1rem; flex-wrap: wrap; margin-bottom: 1.5rem; }
  .page-title { margin: 0; font-size: 1.6rem; font-weight: 700; letter-spacing: -0.02em; }
  .page-subtitle { margin: 0.3rem 0 0; color: #94a3b8; font-size: 0.9rem; }
  .muted { color: #94a3b8; }
  .small { font-size: 0.8rem; }

  .status-badge.connected {
    display: inline-flex; align-items: center; gap: 0.5rem;
    padding: 0.45rem 0.9rem; border-radius: 999px;
    background: rgba(34, 197, 94, 0.12); color: #4ade80;
    border: 1px solid rgba(34, 197, 94, 0.3); font-size: 0.85rem; font-weight: 600;
  }

  /* Toast */
  .toast {
    display: flex; justify-content: space-between; align-items: center;
    padding: 0.75rem 1rem; border-radius: 10px; margin-bottom: 1.25rem; font-size: 0.88rem;
  }
  .toast-ok { background: rgba(34, 197, 94, 0.15); border: 1px solid rgba(34, 197, 94, 0.35); color: #86efac; }
  .toast-warn { background: rgba(245, 158, 11, 0.15); border: 1px solid rgba(245, 158, 11, 0.35); color: #fcd34d; }
  .toast-err { background: rgba(239, 68, 68, 0.15); border: 1px solid rgba(239, 68, 68, 0.35); color: #fca5a5; }
  .toast-close { background: none; border: none; color: inherit; font-size: 1.2rem; cursor: pointer; }

  /* Cards & Panels */
  .setup-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(290px, 1fr)); gap: 1rem; margin-bottom: 1.25rem; }
  .setup-card {
    background: rgba(30, 41, 59, 0.55); border: 1px solid rgba(148, 163, 184, 0.16);
    border-radius: 14px; padding: 1.25rem; display: flex; flex-direction: column; gap: 0.6rem;
    backdrop-filter: blur(8px);
  }
  .setup-card.done { border-color: rgba(34, 197, 94, 0.35); }
  .app.light .setup-card, .app.light .panel, .app.light .stat { background: #ffffff; border-color: #e2e8f0; }

  .step-row { display: flex; justify-content: space-between; align-items: center; }
  .step-num {
    width: 26px; height: 26px; border-radius: 999px; display: grid; place-items: center;
    background: #2563eb; color: #fff; font-size: 0.78rem; font-weight: 700;
  }
  .setup-card.done .step-num { background: #16a34a; }
  .step-tag { font-size: 0.72rem; color: #94a3b8; text-transform: uppercase; letter-spacing: 0.05em; }
  .setup-card h3 { margin: 0; font-size: 1.05rem; }
  .setup-card p { margin: 0; font-size: 0.87rem; line-height: 1.45; flex: 1; }
  .card-actions { margin-top: 0.35rem; }

  .stats-row { display: grid; grid-template-columns: repeat(auto-fit, minmax(145px, 1fr)); gap: 0.85rem; margin-bottom: 1.25rem; }
  .stat {
    background: rgba(30, 41, 59, 0.55); border: 1px solid rgba(148, 163, 184, 0.14);
    border-radius: 12px; padding: 1rem; display: flex; flex-direction: column; gap: 0.35rem;
  }
  .stat span { font-size: 0.78rem; color: #94a3b8; }
  .stat strong { font-size: 1.65rem; font-weight: 700; letter-spacing: -0.02em; }
  .accent-blue strong { color: #60a5fa; }
  .accent-purple strong { color: #a78bfa; }
  .accent-green strong { color: #4ade80; }
  .accent-amber strong { color: #fbbf24; }

  .panel {
    background: rgba(30, 41, 59, 0.55); border: 1px solid rgba(148, 163, 184, 0.16);
    border-radius: 14px; padding: 1.35rem; backdrop-filter: blur(8px);
  }
  .panel-head { display: flex; justify-content: space-between; align-items: center; gap: 1rem; flex-wrap: wrap; margin-bottom: 1rem; }
  .panel-head h2 { margin: 0; font-size: 1.1rem; }
  .panel-tools { display: flex; gap: 0.5rem; flex-wrap: wrap; }

  /* Inputs & Buttons */
  input, select {
    background: rgba(15, 23, 42, 0.8); color: inherit;
    border: 1px solid rgba(148, 163, 184, 0.25);
    border-radius: 9px; padding: 0.55rem 0.8rem; font-size: 0.88rem;
  }
  .app.light input, .app.light select { background: #f8fafc; border-color: #cbd5e1; }
  .form-row { display: flex; gap: 0.65rem; flex-wrap: wrap; margin-top: 1rem; }
  .grow { flex: 1; min-width: 260px; }

  .btn-primary {
    background: linear-gradient(135deg, #2563eb 0%, #4f46e5 100%);
    color: #fff; border: none; border-radius: 9px;
    padding: 0.58rem 1.1rem; font-weight: 600; font-size: 0.88rem;
    cursor: pointer; text-decoration: none; display: inline-flex; align-items: center;
  }
  .btn-primary:hover { filter: brightness(1.08); }
  .btn-ghost {
    background: rgba(148, 163, 184, 0.12); color: inherit;
    border: 1px solid rgba(148, 163, 184, 0.22); border-radius: 9px;
    padding: 0.52rem 0.95rem; font-weight: 500; font-size: 0.85rem;
    cursor: pointer; text-decoration: none; display: inline-flex; align-items: center;
  }
  .btn-ghost.sm { padding: 0.35rem 0.7rem; font-size: 0.78rem; }
  .google-btn {
    background: #ffffff; color: #1f2937; border: 1px solid #cbd5e1;
    border-radius: 9px; padding: 0.55rem 1rem; font-weight: 600; font-size: 0.88rem;
    display: inline-flex; align-items: center; gap: 0.55rem; cursor: pointer;
    box-shadow: 0 2px 8px rgba(0, 0, 0, 0.16);
  }
  .google-btn:hover { background: #f8fafc; }

  /* Jobs */
  .job-list { display: flex; flex-direction: column; gap: 0.75rem; }
  .job-card {
    background: rgba(15, 23, 42, 0.65); border: 1px solid rgba(148, 163, 184, 0.14);
    border-radius: 12px; padding: 1rem;
  }
  .app.light .job-card { background: #f8fafc; border-color: #e2e8f0; }
  .job-top { display: flex; justify-content: space-between; align-items: flex-start; gap: 1rem; flex-wrap: wrap; }
  .job-title { display: flex; align-items: center; gap: 0.55rem; flex-wrap: wrap; font-size: 0.98rem; }
  .job-meta { margin-top: 0.3rem; font-size: 0.8rem; color: #94a3b8; display: flex; gap: 0.4rem; flex-wrap: wrap; }
  .job-actions { display: flex; gap: 0.4rem; }
  .tag-row { display: flex; flex-wrap: wrap; gap: 0.35rem; margin-top: 0.65rem; }
  .tag {
    font-size: 0.73rem; padding: 0.18rem 0.55rem; border-radius: 999px;
    background: rgba(148, 163, 184, 0.14); color: #cbd5e1;
  }
  .tag.hash { background: rgba(59, 130, 246, 0.16); color: #93c5fd; }
  .app.light .tag { color: #334155; }

  .pill { font-size: 0.72rem; font-weight: 600; padding: 0.18rem 0.55rem; border-radius: 999px; }
  .pill-ok { background: rgba(34, 197, 94, 0.16); color: #4ade80; }
  .pill-blue { background: rgba(59, 130, 246, 0.16); color: #60a5fa; }
  .pill-warn { background: rgba(245, 158, 11, 0.16); color: #fbbf24; }
  .pill-err { background: rgba(239, 68, 68, 0.16); color: #f87171; }
  .pill-muted { background: rgba(148, 163, 184, 0.16); color: #94a3b8; }

  .progress-track { height: 5px; border-radius: 999px; background: rgba(148, 163, 184, 0.2); margin-top: 0.7rem; overflow: hidden; }
  .progress-fill { height: 100%; background: linear-gradient(90deg, #3b82f6, #6366f1); border-radius: 999px; }

  /* Rules / Rows */
  .rules-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 0.85rem; margin: 1rem 0; }
  .rule-box {
    padding: 0.9rem 1rem; border-radius: 10px;
    background: rgba(15, 23, 42, 0.65); border-left: 3px solid #64748b;
    display: flex; flex-direction: column; gap: 0.3rem; font-size: 0.84rem;
  }
  .rule-box.ok { border-left-color: #22c55e; }
  .rule-box.blue { border-left-color: #3b82f6; }
  .rule-box.warn { border-left-color: #f59e0b; }
  .rule-box span { color: #94a3b8; }

  .account-card {
    display: flex; justify-content: space-between; align-items: center; gap: 1rem; flex-wrap: wrap;
    padding: 1rem; border-radius: 12px; margin-top: 1rem;
    background: rgba(15, 23, 42, 0.65); border: 1px solid rgba(148, 163, 184, 0.14);
  }
  .account-left { display: flex; align-items: center; gap: 0.85rem; }
  .yt-badge {
    width: 42px; height: 42px; border-radius: 10px;
    background: #dc2626; color: #fff; font-weight: 800; font-size: 0.85rem;
    display: grid; place-items: center;
  }

  .schedule-row {
    display: flex; justify-content: space-between; align-items: center; gap: 1rem;
    padding: 0.8rem 0; border-bottom: 1px solid rgba(148, 163, 184, 0.12);
    font-size: 0.88rem;
  }
  .sched-date { color: #94a3b8; font-size: 0.82rem; min-width: 170px; }

  .settings-panel { max-width: 680px; }
  .setting-row {
    display: flex; justify-content: space-between; align-items: center; gap: 1rem;
    padding: 1rem 0; border-bottom: 1px solid rgba(148, 163, 184, 0.12);
  }
  .num-input { width: 80px; text-align: center; }

  .empty { text-align: center; padding: 2.75rem 1rem; }
  .empty-icon { font-size: 2rem; margin-bottom: 0.5rem; }
  .empty h3 { margin: 0 0 0.35rem; font-size: 1.05rem; }

  /* Modal */
  .modal-backdrop {
    position: fixed; inset: 0; background: rgba(2, 6, 23, 0.72);
    backdrop-filter: blur(4px); display: grid; place-items: center; z-index: 50; padding: 1rem;
  }
  .modal {
    width: min(460px, 100%); background: #0f172a; color: #f1f5f9;
    border: 1px solid rgba(148, 163, 184, 0.2); border-radius: 14px;
    padding: 1.5rem; display: flex; flex-direction: column; gap: 0.9rem;
    box-shadow: 0 24px 48px rgba(0, 0, 0, 0.45);
  }
  .modal h3 { margin: 0; }
  .perm-list { margin: 0; padding-left: 1.2rem; color: #cbd5e1; font-size: 0.88rem; line-height: 1.7; }
  .modal-actions { display: flex; justify-content: flex-end; gap: 0.6rem; margin-top: 0.35rem; }
  .meta-block p { margin: 0.25rem 0 0; font-size: 0.88rem; line-height: 1.5; color: #cbd5e1; }
  code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.82em; background: rgba(148, 163, 184, 0.14); padding: 0.12rem 0.38rem; border-radius: 5px; }
</style>
