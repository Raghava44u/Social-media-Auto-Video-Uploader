# Release Process

1. All Go tests and Svelte/SvelteKit builds must pass in `.github/workflows/ci-release.yml`.
2. Secret scanning (`gitleaks`) must pass with zero findings.
3. The `windows-latest` job compiles `SocialMediaAutoVideoUploader.exe` (`GOOS=windows GOARCH=amd64`), builds `Social-Media-Auto-Video-Uploader-Setup-x64.exe` via NSIS (`installer/installer.nsi`), and generates `SHA256SUMS.txt`.
4. Production releases are published only after manual verification and approval.
