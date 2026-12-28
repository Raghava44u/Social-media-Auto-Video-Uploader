# Known Limitations

1. **Unsigned Windows Installer**: No EV/OV code-signing certificate is configured in this repository; Windows SmartScreen may warn on unsigned builds.
2. **External Credentials**: Live OpenAI, Google/YouTube OAuth, Meta/Instagram Graph API, and Razorpay live keys are not bundled; test/simulated modes are used when credentials are absent.
3. **Instagram Scheduling**: Official Meta Graph API publishing is scheduled locally by the Windows desktop agent, so the PC must be online at the scheduled time.
4. **PostgreSQL Store Adapter**: The backend ships with full SQL migrations and an in-memory `Store` implementation; a `pgxpool` SQL store adapter can be wired to `Store` for production persistence.
