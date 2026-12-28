<script lang="ts">
  import { onMount } from 'svelte';

  const apiBase = 'http://localhost:8080/api/v1';

  let activeTab = $state<'home' | 'download' | 'docs' | 'legal' | 'auth'>('home');
  let plans = $state<any[]>([
    { code: 'free_trial', name: 'Free Trial', price_paise: 0, billing_interval: 'trial', unique_video_credits: 3, max_accounts_per_platform: 1 },
    { code: 'starter', name: 'Starter', price_paise: 4900, billing_interval: 'monthly', unique_video_credits: 15, max_accounts_per_platform: 1 },
    { code: 'creator', name: 'Creator', price_paise: 9900, billing_interval: 'monthly', unique_video_credits: 40, max_accounts_per_platform: 2 },
    { code: 'pro', name: 'Pro', price_paise: 19900, billing_interval: 'monthly', unique_video_credits: 100, max_accounts_per_platform: 5 }
  ]);
  let release = $state<any>({
    version: '1.0.0',
    platform: 'Windows 10 / Windows 11 (64-bit)',
    filename: 'Social-Media-Auto-Video-Uploader-Setup-x64.exe',
    size_bytes: 0,
    sha256_checksum: 'pending-release-build',
    code_signed: false,
    download_url: 'https://github.com/Raghava44u/Social-media-Auto-Video-Uploader/releases/latest',
    changelog: 'Initial release with YouTube, YouTube Shorts, and Instagram Reels automation.'
  });

  let regEmail = $state('');
  let regName = $state('');
  let regPassword = $state('');
  let authMsg = $state('');

  onMount(async () => {
    try {
      const [pRes, rRes] = await Promise.all([
        fetch(`${apiBase}/public/plans`),
        fetch(`${apiBase}/public/releases/latest`)
      ]);
      if (pRes.ok) {
        const d = await pRes.json();
        if (d.plans?.length) plans = d.plans;
      }
      if (rRes.ok) {
        release = await rRes.json();
      }
    } catch {
      // Backend offline fallback uses static plan & release metadata
    }
  });

  async function register(e: SubmitEvent) {
    e.preventDefault();
    authMsg = '';
    try {
      const res = await fetch(`${apiBase}/auth/register`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email: regEmail, full_name: regName, password: regPassword })
      });
      const data = await res.json();
      authMsg = res.ok ? 'Account created! Redirecting to Customer Portal...' : data.error || 'Registration failed';
    } catch {
      authMsg = 'Unable to reach backend API.';
    }
  }
</script>

<div class="site">
  <header class="topbar">
    <div class="brand">Social Media Auto Video Uploader</div>
    <nav>
      <button onclick={() => (activeTab = 'home')}>Features & Pricing</button>
      <button onclick={() => (activeTab = 'download')}>Windows Download</button>
      <button onclick={() => (activeTab = 'docs')}>Docs & FAQ</button>
      <button onclick={() => (activeTab = 'legal')}>Privacy & Legal</button>
      <button class="cta" onclick={() => (activeTab = 'auth')}>Register / Sign In</button>
    </nav>
  </header>

  {#if activeTab === 'home'}
    <section class="hero">
      <h1>Create your videos. Drop them into a folder. We handle everything else.</h1>
      <p>
        Automated Windows desktop agent + AI metadata & compliance engine for YouTube videos, YouTube Shorts,
        and Instagram Reels. Official APIs only. Strict duplicate protection.
      </p>
      <div class="hero-actions">
        <button class="cta" onclick={() => (activeTab = 'download')}>Download for Windows 10/11 (x64)</button>
        <button class="ghost" onclick={() => (activeTab = 'auth')}>Start Free Trial (3 Videos)</button>
      </div>
    </section>

    <section class="grid-3">
      <div class="card">
        <h3>Filename-Based Scheduling</h3>
        <p>Name files like <code>29_12_26.mp4</code> or <code>29_12_26_1.mp4</code>. Same-date videos are spaced sequentially (default 3 min).</p>
      </div>
      <div class="card">
        <h3>Local AI Video Understanding</h3>
        <p>FFmpeg + Faster-Whisper transcribe locally on CPU. Only transcripts & sampled frames go to OpenAI for title, caption & tags.</p>
      </div>
      <div class="card">
        <h3>Channel Protection & 5-Layer Dedup</h3>
        <p>SHA-256, perceptual visual hash, audio fingerprint, and centralized upload history prevent repeated uploads.</p>
      </div>
    </section>

    <section class="pricing">
      <h2>Plans (Payment Methods Currently Disabled — Free Early Access)</h2>
      <div class="grid-4">
        {#each plans as plan}
          <div class="card">
            <h3>{plan.name}</h3>
            <div class="price">{plan.code === 'free_trial' ? '₹0' : 'Disabled'}</div>
            <p>{plan.unique_video_credits} unique videos</p>
            <p>{plan.max_accounts_per_platform} account(s) per platform</p>
            <button class="cta" onclick={() => (activeTab = 'auth')}>Start Free Trial</button>
          </div>
        {/each}
      </div>
    </section>
  {:else if activeTab === 'download'}
    <section class="panel">
      <h2>Download Windows Installer (GitHub Releases Only)</h2>
      <p><strong>Latest Version:</strong> {release.version}</p>
      <p><strong>Supported OS:</strong> Windows 10 & Windows 11 (64-bit)</p>
      <p><strong>Installer:</strong> <code>{release.filename}</code></p>
      <p><strong>SHA-256 Checksum:</strong> <code>{release.sha256_checksum}</code></p>
      <p><strong>Code-Signing Status:</strong> {release.code_signed ? 'Signed' : 'Unsigned (verify SHA-256 before running)'}</p>
      <p><strong>Official Distribution:</strong> Downloads are served exclusively from our GitHub Releases page.</p>
      <a class="cta" href="https://github.com/Raghava44u/Social-media-Auto-Video-Uploader/releases/latest" target="_blank" rel="noopener">
        Download from GitHub Releases
      </a>
    </section>
  {:else if activeTab === 'docs'}
    <section class="panel">
      <h2>How It Works & FAQ</h2>
      <ul>
        <li><strong>Supported Naming:</strong> <code>DD_MM_YY.mp4</code>, <code>DD_MM_YY_1.mp4</code>, <code>DD_MM_YYYY.mp4</code></li>
        <li><strong>Instagram Requirement:</strong> Official Meta API requires an Instagram Business or Creator account (personal accounts are not supported).</li>
        <li><strong>Automatic Filename Updates:</strong> Files are renamed to <code>_uploaded</code>, <code>_scheduled</code>, or <code>_youtube_uploaded</code> only after state persistence.</li>
      </ul>
    </section>
  {:else if activeTab === 'legal'}
    <section class="panel">
      <h2>Privacy, Terms, Refund & Account Deletion</h2>
      <p><strong>Privacy Policy:</strong> Full video files remain on your Windows computer. Only transcripts and sampled frames are sent for metadata generation.</p>
      <p><strong>Terms of Service:</strong> Customers must own or hold rights to uploaded content and explicitly authorize automatic publishing.</p>
      <p><strong>Account Deletion:</strong> You may disconnect YouTube/Instagram OAuth tokens and delete your account at any time from the Customer Portal.</p>
    </section>
  {:else}
    <section class="panel auth-box">
      <h2>Create Your Account</h2>
      <form onsubmit={register}>
        <label>Full Name <input type="text" required bind:value={regName} /></label>
        <label>Email <input type="email" required bind:value={regEmail} /></label>
        <label>Password (min 8 chars) <input type="password" required minlength="8" bind:value={regPassword} /></label>
        <button class="cta" type="submit">Start Free Trial</button>
      </form>
      {#if authMsg}<p>{authMsg}</p>{/if}
    </section>
  {/if}
</div>

<style>
  .site { font-family: system-ui, -apple-system, sans-serif; background: #0b1120; color: #e2e8f0; min-height: 100vh; padding: 1.5rem 2rem; }
  .topbar { display: flex; justify-content: space-between; align-items: center; padding-bottom: 1.5rem; border-bottom: 1px solid #1e293b; flex-wrap: wrap; gap: 1rem; }
  .brand { font-weight: 700; font-size: 1.15rem; }
  nav { display: flex; gap: 0.75rem; flex-wrap: wrap; }
  nav button { background: transparent; color: #cbd5e1; border: none; cursor: pointer; padding: 0.45rem 0.75rem; }
  .cta { background: #2563eb; color: #fff !important; border: none; padding: 0.6rem 1.1rem; border-radius: 0.45rem; cursor: pointer; text-decoration: none; display: inline-block; }
  .ghost { background: #1e293b; color: #e2e8f0; border: 1px solid #334155; padding: 0.6rem 1.1rem; border-radius: 0.45rem; cursor: pointer; }
  .hero { padding: 3rem 0; max-width: 780px; }
  .hero h1 { font-size: 2.25rem; margin-bottom: 1rem; }
  .hero-actions { display: flex; gap: 1rem; margin-top: 1.5rem; flex-wrap: wrap; }
  .grid-3 { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 1rem; margin: 2rem 0; }
  .grid-4 { display: grid; grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); gap: 1rem; margin-top: 1rem; }
  .card, .panel { background: #111827; border: 1px solid #1f2937; border-radius: 0.75rem; padding: 1.25rem; }
  .price { font-size: 1.75rem; font-weight: 700; margin: 0.5rem 0; }
  .auth-box { max-width: 440px; }
  form { display: flex; flex-direction: column; gap: 0.85rem; }
  label { display: flex; flex-direction: column; gap: 0.3rem; }
  input { background: #0f172a; color: #fff; border: 1px solid #334155; padding: 0.5rem; border-radius: 0.4rem; }
</style>
