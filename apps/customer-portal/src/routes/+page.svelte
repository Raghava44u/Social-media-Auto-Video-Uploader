<script lang="ts">
  import { onMount, onDestroy } from 'svelte';

  const apiBase = 'http://localhost:8080/api/v1';

  let token = $state('');
  let loadingSession = $state(true);
  let authError = $state('');
  let ytConfigured = $state(false);
  let accounts = $state<any[]>([]);
  let videos = $state<any[]>([]);
  let stats = $state<any>(null);
  let search = $state('');
  let accountMessage = $state('');
  let accountError = $state('');
  let folderPath = $state('');
  let timezone = $state('Asia/Kolkata');
  let privacyStatus = $state<'private' | 'unlisted' | 'public'>('private');
  let scannedItems = $state<any[]>([]);
  let folderError = $state('');
  let folderMessage = $state('');
  let uploadingFile = $state('');
  let scanning = $state(false);
  let autoWatchEnabled = $state(false);
  let sseStatus = $state<'disconnected' | 'live'>('disconnected');
  let es: EventSource | null = null;
  let pendingOAuth = $state<{ auth_url: string; configured: boolean } | null>(null);

  let todayVideos = $derived(scannedItems.filter((x) => x.status === 'upload_today'));
  let futureVideos = $derived(scannedItems.filter((x) => x.status === 'schedule_future'));
  let pastVideos = $derived(scannedItems.filter((x) => x.status === 'past_date'));
  let otherVideos = $derived(scannedItems.filter((x) => x.status === 'already_uploaded' || x.status === 'invalid_name'));

  let ytConnected = $derived(accounts.some((a) => a.platform === 'youtube' && a.status === 'connected'));

  async function initSession() {
    loadingSession = true;
    authError = '';
    try {
      const cfgRes = await fetch(`${apiBase}/public/config`);
      if (cfgRes.ok) {
        const cfg = await cfgRes.json();
        ytConfigured = Boolean(cfg.youtube_oauth_configured);
        if (cfg.allow_guest_mode) {
          const sessRes = await fetch(`${apiBase}/auth/local-session`, { method: 'POST' });
          if (sessRes.ok) {
            const data = await sessRes.json();
            token = data.access_token;
            await loadDashboard();
            connectSSE();
          }
        }
      }
    } catch {
      authError = 'Cannot reach the local backend service. Make sure it is running on port 8080.';
    } finally {
      loadingSession = false;
    }
  }

  onMount(() => {
    const params = new URLSearchParams(window.location.search);
    const ytStatus = params.get('youtube');
    const ytChannel = params.get('channel');
    const ytErr = params.get('youtube_error');
    if (ytStatus === 'connected') {
      accountMessage = ytChannel
        ? `YouTube channel "${ytChannel}" synced successfully.`
        : 'YouTube channel synced successfully.';
      window.history.replaceState({}, '', window.location.pathname);
    } else if (ytErr) {
      accountError = ytErr;
      window.history.replaceState({}, '', window.location.pathname);
    }
    initSession();
  });

  async function loadDashboard() {
    if (!token) return;
    const headers = { Authorization: `Bearer ${token}` };
    const [ovRes, vidRes, accRes, watchRes] = await Promise.all([
      fetch(`${apiBase}/tenant/overview`, { headers }),
      fetch(`${apiBase}/videos?search=${encodeURIComponent(search)}`, { headers }),
      fetch(`${apiBase}/accounts`, { headers }),
      fetch(`${apiBase}/local-folder/watch`, { headers })
    ]);
    if (ovRes.ok) {
      const ov = await ovRes.json();
      stats = ov.stats;
    }
    if (vidRes.ok) {
      const v = await vidRes.json();
      videos = v.items ?? [];
    }
    if (accRes.ok) {
      const a = await accRes.json();
      accounts = a.accounts ?? [];
    }
    if (watchRes.ok) {
      const w = await watchRes.json();
      if (w.configured && w.watch) {
        if (!folderPath) folderPath = w.watch.folder_path;
        autoWatchEnabled = Boolean(w.watch.auto_enabled);
      }
    }
  }

  function connectSSE() {
    if (es) es.close();
    es = new EventSource(`${apiBase}/events/stream?token=${encodeURIComponent(token)}`);
    es.addEventListener('connected', () => (sseStatus = 'live'));
    es.addEventListener('update', () => loadDashboard());
    es.onerror = () => (sseStatus = 'disconnected');
  }

  async function requestYouTubeOAuth() {
    accountMessage = '';
    accountError = '';
    const res = await fetch(`${apiBase}/oauth/youtube/start`, {
      headers: { Authorization: `Bearer ${token}` }
    });
    if (res.ok) {
      const data = await res.json();
      pendingOAuth = { auth_url: data.auth_url, configured: Boolean(data.configured) };
    } else {
      accountError = 'Unable to start Google Sign-In right now.';
    }
  }

  async function disconnectAccount(accountId: string) {
    const res = await fetch(`${apiBase}/accounts/${encodeURIComponent(accountId)}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` }
    });
    if (res.ok) {
      accountMessage = 'YouTube account disconnected.';
      await loadDashboard();
    }
  }

  async function saveFolderAndAutoWatch() {
    folderError = '';
    folderMessage = '';
    if (!folderPath.trim()) {
      folderError = 'Please enter a local folder path on your PC.';
      return;
    }
    const res = await fetch(`${apiBase}/local-folder/watch`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({
        folder_path: folderPath.trim(),
        privacy_status: privacyStatus,
        timezone,
        auto_enabled: true
      })
    });
    const data = await res.json();
    if (!res.ok) {
      folderError = data.error || 'Could not save folder.';
      return;
    }
    autoWatchEnabled = true;
    folderMessage = 'Folder saved. Background auto-uploader is active (Today first → Future dates earliest-first, 3-minute gap).';
    await scanLocalFolder();
  }

  async function scanLocalFolder() {
    folderError = '';
    if (!folderPath.trim()) {
      folderError = 'Please enter a local folder path on your PC.';
      return;
    }
    scanning = true;
    try {
      const res = await fetch(`${apiBase}/local-folder/scan`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ folder_path: folderPath.trim(), timezone })
      });
      const data = await res.json();
      if (!res.ok) {
        folderError = data.error || 'Failed to scan folder.';
        scannedItems = [];
        return;
      }
      scannedItems = data.items ?? [];
    } catch {
      folderError = 'Could not reach the local backend to scan the folder.';
    } finally {
      scanning = false;
    }
  }

  async function uploadScannedVideo(item: any, forceUpload = false) {
    folderError = '';
    folderMessage = '';
    uploadingFile = item.filename;
    try {
      const res = await fetch(`${apiBase}/local-folder/upload`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({
          folder_path: folderPath.trim(),
          filename: item.filename,
          privacy_status: privacyStatus,
          timezone,
          force_upload: forceUpload
        })
      });
      const data = await res.json();
      if (!res.ok) {
        folderError = data.error || `Upload failed for ${item.filename}`;
        return;
      }
      folderMessage = `Uploaded "${item.filename}" → ${data.status} (renamed to "${data.new_name}").`;
      await Promise.all([loadDashboard(), scanLocalFolder()]);
    } catch {
      folderError = `Network error while uploading ${item.filename}`;
    } finally {
      uploadingFile = '';
    }
  }

  function formatBytes(b: number): string {
    if (!b) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB'];
    const i = Math.min(Math.floor(Math.log(b) / Math.log(1024)), units.length - 1);
    return `${(b / Math.pow(1024, i)).toFixed(1)} ${units[i]}`;
  }

  onDestroy(() => {
    if (es) es.close();
  });
</script>

<div class="shell">
  <div class="container">
    <header class="topbar">
      <div class="brand">
        <div class="logo-mark" aria-hidden="true">
          <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
            <path d="M12 19V5"/>
            <path d="m5 12 7-7 7 7"/>
          </svg>
        </div>
        <div>
          <h1>AutoUploader</h1>
          <p class="subtitle">Drop date-named videos — we analyze, write metadata, and upload automatically.</p>
        </div>
      </div>
      <div class="status-group">
        <span class={sseStatus === 'live' ? 'badge live' : 'badge'}>
          <span class={sseStatus === 'live' ? 'dot dot-ok' : 'dot'}></span>
          {sseStatus === 'live' ? 'Live' : 'Connecting'}
        </span>
        {#if ytConnected}
          <span class="badge live">YouTube Synced</span>
        {/if}
      </div>
    </header>

    {#if loadingSession}
      <section class="card"><p class="muted">Connecting to local workspace…</p></section>
    {:else if authError}
      <section class="card"><p class="err">{authError}</p></section>
    {:else}
      <!-- Step 1 & Step 2 side by side -->
      <section class="two-col">
        <div class={ytConnected ? 'card done' : 'card'}>
          <div class="card-head">
            <span class={ytConnected ? 'step done' : 'step'}>{ytConnected ? '✓' : '1'}</span>
            <div>
              <h2>Sync YouTube Account</h2>
              <p class="muted">Sign in with Google once to connect your YouTube channel.</p>
            </div>
          </div>

          {#if accountMessage}<p class="ok">{accountMessage}</p>{/if}
          {#if accountError}<p class="err">{accountError}</p>{/if}

          <div class="actions">
            <button class="google-btn" onclick={requestYouTubeOAuth}>
              <svg width="16" height="16" viewBox="0 0 48 48" aria-hidden="true">
                <path fill="#FFC107" d="M43.6 20.1H42V20H24v8h11.3C33.6 32.9 29.2 36 24 36c-6.6 0-12-5.4-12-12s5.4-12 12-12c3.1 0 5.8 1.2 8 3l5.7-5.7C34.1 6.1 29.3 4 24 4 13 4 4 13 4 24s9 20 20 20 20-9 20-20c0-1.3-.1-2.6-.4-3.9z"/>
                <path fill="#FF3D00" d="M6.3 14.7l6.6 4.8C14.7 15.1 19 12 24 12c3.1 0 5.8 1.2 8 3l5.7-5.7C34.1 6.1 29.3 4 24 4 16.3 4 9.7 8.3 6.3 14.7z"/>
                <path fill="#4CAF50" d="M24 44c5.2 0 9.9-2 13.4-5.2l-6.2-5.2C29.2 35.1 26.7 36 24 36c-5.2 0-9.6-3.1-11.3-7.5l-6.5 5C9.5 39.6 16.2 44 24 44z"/>
                <path fill="#1976D2" d="M43.6 20.1H42V20H24v8h11.3c-.8 2.2-2.2 4.1-4.1 5.6l6.2 5.2C37 39.2 44 34 44 24c0-1.3-.1-2.6-.4-3.9z"/>
              </svg>
              <span>{ytConnected ? 'Reconnect Google' : 'Sign in with Google'}</span>
            </button>
          </div>

          {#if accounts.length > 0}
            <div class="list">
              {#each accounts as acc}
                <div class="list-row">
                  <div>
                    <strong>{acc.display_name}</strong>
                    <span class="tag ok">{acc.platform.toUpperCase()}</span>
                  </div>
                  <button class="btn-danger" onclick={() => disconnectAccount(acc.id)}>Disconnect</button>
                </div>
              {/each}
            </div>
          {/if}
        </div>

        <div class={autoWatchEnabled ? 'card done' : 'card'}>
          <div class="card-head">
            <span class={autoWatchEnabled ? 'step done' : 'step'}>{autoWatchEnabled ? '✓' : '2'}</span>
            <div>
              <h2>Watch Folder (Auto-Upload)</h2>
              <p class="muted">Save your folder once. Today uploads first, future dates schedule automatically with a 3-min gap.</p>
            </div>
          </div>

          <div class="form-row">
            <input
              class="grow"
              type="text"
              placeholder="Example: E:\Youtube-Kids\Auto-upload"
              bind:value={folderPath}
            />
            <select bind:value={privacyStatus} aria-label="Visibility">
              <option value="private">Private</option>
              <option value="unlisted">Unlisted</option>
              <option value="public">Public</option>
            </select>
          </div>
          <div class="actions">
            <button class="btn-primary" onclick={saveFolderAndAutoWatch}>
              {autoWatchEnabled ? 'Update Folder' : 'Save Folder'}
            </button>
            <button class="btn-ghost" onclick={scanLocalFolder} disabled={scanning}>
              {scanning ? 'Scanning…' : 'Refresh'}
            </button>
          </div>

          {#if autoWatchEnabled}
            <p class="ok small">Background watching is active — drop any <code>DD_MM_YYYY.mp4</code> file in this folder.</p>
          {/if}
          {#if folderError}<p class="err small">{folderError}</p>{/if}
          {#if folderMessage}<p class="ok small">{folderMessage}</p>{/if}
        </div>
      </section>

      <!-- Stats -->
      {#if stats}
        <section class="stats-grid">
          <div class="stat"><span>Total Tracked</span><strong>{stats.total_videos_in_folders}</strong></div>
          <div class="stat"><span>Scheduled</span><strong>{stats.scheduled}</strong></div>
          <div class="stat"><span>Uploaded</span><strong>{stats.uploaded}</strong></div>
          <div class="stat"><span>Published</span><strong>{stats.published}</strong></div>
          <div class="stat"><span>Duplicates Prevented</span><strong>{stats.duplicates_prevented}</strong></div>
        </section>
      {/if}

      <!-- Folder Queues (only shown when scanned) -->
      {#if scannedItems.length > 0}
        <section class="card">
          <h3>Detected Videos in Folder</h3>

          {#if todayVideos.length > 0}
            <div class="group">
              <h4 class="ok">Today's Videos — Uploads Immediately ({todayVideos.length})</h4>
              {#each todayVideos as item}
                <div class="list-row">
                  <div>
                    <strong>{item.filename}</strong>
                    <span class="muted small"> · {formatBytes(item.size_bytes)}</span>
                    <span class="tag ok">{item.normalized_date}</span>
                  </div>
                  <span class="muted small">{ytConnected ? 'Queued for auto-upload' : 'Sync YouTube first'}</span>
                </div>
              {/each}
            </div>
          {/if}

          {#if futureVideos.length > 0}
            <div class="group">
              <h4 class="blue">Future Dates — Scheduled Automatically ({futureVideos.length})</h4>
              {#each futureVideos as item}
                <div class="list-row">
                  <div>
                    <strong>{item.filename}</strong>
                    <span class="muted small"> · {formatBytes(item.size_bytes)}</span>
                    <span class="tag blue">{item.normalized_date}</span>
                  </div>
                  <span class="muted small">Auto-scheduled</span>
                </div>
              {/each}
            </div>
          {/if}

          {#if pastVideos.length > 0}
            <div class="group">
              <h4 class="warn">Previous Date Videos — Needs Review ({pastVideos.length})</h4>
              <p class="muted small">Skipped automatically because the date is before today.</p>
              {#each pastVideos as item}
                <div class="list-row">
                  <div>
                    <strong>{item.filename}</strong>
                    <span class="muted small"> · {formatBytes(item.size_bytes)}</span>
                    <span class="tag warn">{item.normalized_date}</span>
                  </div>
                  <button class="btn-ghost" onclick={() => uploadScannedVideo(item, true)} disabled={uploadingFile !== '' || !ytConnected}>
                    {uploadingFile === item.filename ? 'Uploading…' : 'Upload Manually'}
                  </button>
                </div>
              {/each}
            </div>
          {/if}

          {#if otherVideos.length > 0}
            <div class="group">
              <h4 class="muted">Other Files ({otherVideos.length})</h4>
              {#each otherVideos as item}
                <div class="list-row">
                  <strong>{item.filename}</strong>
                  <span class={item.status === 'already_uploaded' ? 'tag ok' : 'tag err'}>
                    {item.status === 'already_uploaded' ? 'Already Uploaded' : 'Rename to DD_MM_YYYY.mp4'}
                  </span>
                </div>
              {/each}
            </div>
          {/if}
        </section>
      {/if}

      <!-- Uploaded / Scheduled Jobs -->
      <section class="card">
        <div class="section-head">
          <h3>Uploaded &amp; Scheduled Videos</h3>
          <input type="search" placeholder="Search videos…" bind:value={search} oninput={loadDashboard} />
        </div>
        {#each videos as v}
          <div class="job-row">
            <div class="list-row">
              <div>
                <strong>{v.generated_metadata?.youtube?.title || v.original_filename}</strong>
                <span class="tag blue">{v.state}</span>
                <div class="muted small">
                  {v.original_filename}
                  {#if v.current_filename && v.current_filename !== v.original_filename} → {v.current_filename}{/if}
                </div>
              </div>
              {#if v.youtube_url}
                <a class="btn-ghost" href={v.youtube_url} target="_blank" rel="noopener">Watch on YouTube</a>
              {/if}
            </div>
            {#if v.generated_metadata?.youtube?.description || v.generated_metadata?.youtube?.hashtags?.length}
              <div class="ai-meta">
                {#if v.generated_metadata.youtube.description}
                  <div class="muted small">{v.generated_metadata.youtube.description}</div>
                {/if}
                {#if v.generated_metadata.youtube.hashtags?.length || v.generated_metadata.youtube.tags?.length}
                  <div class="tags">
                    {#each v.generated_metadata.youtube.hashtags ?? [] as ht}<span class="tag blue">{ht}</span>{/each}
                    {#each (v.generated_metadata.youtube.tags ?? []).slice(0, 6) as tg}<span class="tag">{tg}</span>{/each}
                  </div>
                {/if}
              </div>
            {/if}
          </div>
        {:else}
          <p class="muted">No uploaded videos yet.</p>
        {/each}
      </section>
    {/if}
  </div>

  {#if pendingOAuth}
    <div class="modal-backdrop" role="dialog" aria-modal="true">
      <div class="modal">
        <h3>Allow YouTube Access</h3>
        <p class="muted">You will be redirected to Google to sign in and authorize these permissions:</p>
        <ul>
          <li>Upload and schedule videos on your YouTube channel</li>
          <li>Read your YouTube channel name and ID</li>
        </ul>
        <div class="modal-actions">
          <button class="btn-ghost" onclick={() => (pendingOAuth = null)}>Cancel</button>
          {#if pendingOAuth.configured}
            <a class="google-btn" href={pendingOAuth.auth_url}>Continue with Google</a>
          {:else}
            <span class="warn small">Google Sign-In is not enabled on this server yet.</span>
          {/if}
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  :global(*) { box-sizing: border-box; }
  :global(body) { margin: 0; font-family: 'Inter', system-ui, -apple-system, sans-serif; }

  .shell {
    min-height: 100vh;
    background: radial-gradient(circle at top right, #172554 0%, #0b1120 45%, #090d16 100%);
    color: #f1f5f9;
    padding: 2rem 1.5rem;
  }
  .container { max-width: 1120px; margin: 0 auto; display: flex; flex-direction: column; gap: 1.25rem; }

  .topbar { display: flex; justify-content: space-between; align-items: center; gap: 1rem; flex-wrap: wrap; }
  .brand { display: flex; align-items: center; gap: 0.85rem; }
  .logo-mark {
    width: 40px; height: 40px; border-radius: 11px;
    background: linear-gradient(135deg, #3b82f6, #6366f1);
    color: #fff; display: grid; place-items: center;
    box-shadow: 0 6px 20px rgba(59, 130, 246, 0.35);
  }
  .topbar h1 { margin: 0; font-size: 1.45rem; letter-spacing: -0.02em; }
  .subtitle { margin: 0.15rem 0 0; color: #94a3b8; font-size: 0.88rem; }
  .status-group { display: flex; gap: 0.5rem; flex-wrap: wrap; }

  .badge {
    display: inline-flex; align-items: center; gap: 0.45rem;
    padding: 0.35rem 0.8rem; border-radius: 999px; font-size: 0.8rem; font-weight: 600;
    background: rgba(30, 41, 59, 0.8); border: 1px solid rgba(148, 163, 184, 0.2); color: #94a3b8;
  }
  .badge.live { color: #4ade80; border-color: rgba(34, 197, 94, 0.35); background: rgba(34, 197, 94, 0.1); }
  .dot { width: 8px; height: 8px; border-radius: 999px; background: #64748b; }
  .dot-ok { background: #22c55e; }

  .two-col { display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 1.1rem; }
  .card {
    background: rgba(30, 41, 59, 0.58); border: 1px solid rgba(148, 163, 184, 0.16);
    border-radius: 14px; padding: 1.35rem; backdrop-filter: blur(10px);
    display: flex; flex-direction: column; gap: 0.8rem;
  }
  .card.done { border-color: rgba(34, 197, 94, 0.38); }
  .card h2 { margin: 0; font-size: 1.08rem; }
  .card h3 { margin: 0; font-size: 1.05rem; }
  .card h4 { margin: 0 0 0.4rem; font-size: 0.9rem; }
  .card p { margin: 0; }
  .card-head { display: flex; gap: 0.75rem; align-items: flex-start; }
  .step {
    width: 28px; height: 28px; border-radius: 999px; flex-shrink: 0;
    background: #2563eb; color: #fff; font-weight: 700; font-size: 0.82rem;
    display: grid; place-items: center;
  }
  .step.done { background: #16a34a; }

  .form-row { display: flex; gap: 0.6rem; flex-wrap: wrap; }
  .grow { flex: 1; min-width: 210px; }
  .actions { display: flex; gap: 0.55rem; flex-wrap: wrap; align-items: center; }

  input, select {
    background: rgba(15, 23, 42, 0.85); color: #f1f5f9;
    border: 1px solid rgba(148, 163, 184, 0.25);
    border-radius: 9px; padding: 0.55rem 0.8rem; font-size: 0.88rem;
  }

  .btn-primary {
    background: linear-gradient(135deg, #2563eb, #4f46e5); color: #fff;
    border: none; border-radius: 9px; padding: 0.55rem 1rem; font-weight: 600; font-size: 0.88rem; cursor: pointer;
  }
  .btn-ghost {
    background: rgba(148, 163, 184, 0.12); color: #e2e8f0;
    border: 1px solid rgba(148, 163, 184, 0.22); border-radius: 9px;
    padding: 0.5rem 0.9rem; font-size: 0.85rem; cursor: pointer; text-decoration: none;
  }
  .btn-danger {
    background: rgba(239, 68, 68, 0.16); color: #fca5a5;
    border: 1px solid rgba(239, 68, 68, 0.35); border-radius: 8px;
    padding: 0.35rem 0.7rem; font-size: 0.8rem; cursor: pointer;
  }
  .google-btn {
    background: #ffffff; color: #1f2937; border: 1px solid #cbd5e1;
    border-radius: 9px; padding: 0.55rem 1rem; font-weight: 600; font-size: 0.88rem;
    display: inline-flex; align-items: center; gap: 0.55rem; cursor: pointer; text-decoration: none;
  }
  button:disabled { opacity: 0.5; cursor: not-allowed; }

  .stats-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 0.85rem; }
  .stat {
    background: rgba(30, 41, 59, 0.58); border: 1px solid rgba(148, 163, 184, 0.14);
    border-radius: 12px; padding: 1rem; display: flex; flex-direction: column; gap: 0.3rem;
  }
  .stat span { font-size: 0.78rem; color: #94a3b8; }
  .stat strong { font-size: 1.55rem; font-weight: 700; }

  .section-head { display: flex; justify-content: space-between; align-items: center; gap: 1rem; flex-wrap: wrap; }
  .list, .group { display: flex; flex-direction: column; gap: 0.45rem; border-top: 1px solid rgba(148, 163, 184, 0.14); padding-top: 0.7rem; }
  .list-row { display: flex; justify-content: space-between; align-items: center; gap: 0.75rem; flex-wrap: wrap; padding: 0.35rem 0; }
  .job-row { border-top: 1px solid rgba(148, 163, 184, 0.12); padding-top: 0.65rem; }
  .ai-meta { margin-top: 0.4rem; padding: 0.6rem 0.75rem; background: rgba(15, 23, 42, 0.7); border-radius: 9px; display: flex; flex-direction: column; gap: 0.35rem; }
  .tags { display: flex; flex-wrap: wrap; gap: 0.35rem; }

  .tag { font-size: 0.72rem; font-weight: 600; padding: 0.16rem 0.5rem; border-radius: 999px; background: rgba(148, 163, 184, 0.16); color: #cbd5e1; margin-left: 0.3rem; }
  .tag.ok { background: rgba(34, 197, 94, 0.16); color: #4ade80; }
  .tag.blue { background: rgba(59, 130, 246, 0.16); color: #60a5fa; }
  .tag.warn { background: rgba(245, 158, 11, 0.16); color: #fbbf24; }
  .tag.err { background: rgba(239, 68, 68, 0.16); color: #f87171; }

  .ok { color: #4ade80; }
  .blue { color: #60a5fa; }
  .warn { color: #fbbf24; }
  .err { color: #f87171; }
  .muted { color: #94a3b8; }
  .small { font-size: 0.82rem; }
  code { font-family: ui-monospace, Menlo, monospace; font-size: 0.85em; background: rgba(148, 163, 184, 0.16); padding: 0.1rem 0.35rem; border-radius: 5px; }

  .modal-backdrop { position: fixed; inset: 0; background: rgba(2, 6, 23, 0.72); backdrop-filter: blur(4px); display: grid; place-items: center; padding: 1rem; z-index: 50; }
  .modal { width: min(440px, 100%); background: #0f172a; border: 1px solid rgba(148, 163, 184, 0.22); border-radius: 14px; padding: 1.5rem; display: flex; flex-direction: column; gap: 0.85rem; }
  .modal h3 { margin: 0; }
  .modal ul { margin: 0; padding-left: 1.2rem; color: #cbd5e1; font-size: 0.88rem; line-height: 1.7; }
  .modal-actions { display: flex; justify-content: flex-end; gap: 0.6rem; align-items: center; }
</style>
