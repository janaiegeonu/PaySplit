# Tool-choice write-up

PaySplit | Talent Nation Build practical assessment | Janai Egeonu

The selection prioritizes financial correctness, a responsive user experience, auditable records and a deployable sandbox within assessment constraints.

| Tool / technology | Role | Why chosen / trade-off |
|---|---|---|
| Go 1.27.5 | Backend services | Static typing, explicit errors and concurrency support; straightforward deployment as a compiled binary. Requires deliberate transaction and cancellation handling. |
| chi | HTTP routing | Lightweight composition and middleware without imposing a large framework. Authorization remains application responsibility. |
| PostgreSQL 16 (local), Neon (hosted) | Financial records | ACID transactions, constraints and row locking support consistent ledger writes. Hosted database needs TLS, isolation and careful connection management. |
| pgx/v5 and goose | Database access and migrations | Explicit SQL and versioned schema evolution; suitable for auditing financial operations. Migrations must be tested separately. |
| React 19, TypeScript 7 | Customer UI | Component reuse and typed data contracts improve maintainability; runtime validation remains necessary. |
| Vite 8, Node 24, npm | Build and development | Fast development feedback, multi-entry builds and reproducible lockfile installs. Node version aligned across local and hosted environments. |
| CSS, Tailwind, Lucide, Recharts | Presentation | Responsive layouts, icons and readable financial charts; actual accessibility and mobile behavior require manual testing. |
| React Hook Form, Zod, TanStack Query, Axios | Frontend libraries present in repository | Form and data-fetching utilities; inclusion does not imply every package is used in every screen. |
| Flutterwave sandbox | Virtual salary accounts and test pay-ins | Nigeria-relevant provider APIs and independent verification. Webhook delivery and external payout limitations are explicitly disclosed; no real money. |
| Paystack | Additional provider / bank lookup integration | Alternative provider capabilities; not the demonstrated salary settlement rail. Sandbox permissions constrain coverage. |
| Bytid | Hosted identity verification and liveness | Provider-hosted verification avoids implementing biometric matching from scratch; eligibility and ownership still enforced by PaySplit. |
| Google OAuth/OIDC | Optional sign-in | Familiar authentication and standardized identity tokens; callback and session handling still require validation. |
| Brevo, ZeptoMail integration | Transactional email | Provider-based email delivery instead of operating mail infrastructure. Delivery depends on sender verification and provider configuration; do not assume both are active. |
| Kokoro JS, Transformers, ONNX Runtime, browser speech | Optional voice announcer | Natural speech and device fallback improve interaction. Model download, WASM support and autoplay constraints affect runtime. CUDA installation disabled for frontend builds. |
| Vercel | Static frontend and routing | Free-host assessment deployment, Git-based builds and clean routes. API proxy connects to Render. |
| Render | Go API hosting | Runs the long-lived backend separately from static UI; free-instance cold starts may affect latency. |
| GitHub, Git, VS Code, Ubuntu | Source control and development | Versioned changes, repeatable workflows and familiar tooling. Public repo must exclude secrets. |
| Figma | Design reference | Supports assessment UI alignment and deliberate component/layout decisions. |
| Go testing, Node regression checks, npm audit, govulncheck | Verification | Automated regression and known-vulnerability checks complement manual financial, identity and device acceptance; not a security certification. |

## Key engineering decisions

- Integer kobo rather than floating-point money; gross receipt, fees and net settlement remain distinct.
- Double-entry ledger and transaction boundaries rather than editable balance counters.
- Provider confirmation and independent API recovery rather than trusting an incoming webhook or browser request alone.
- Explicit eligibility and separate administrator permissions rather than UI-only access restrictions.
- Sandbox-only execution and disabled external payouts until provider authorization is demonstrated.

These decisions prioritize traceable financial outcomes, explicit provider capabilities and reproducible deployment.
