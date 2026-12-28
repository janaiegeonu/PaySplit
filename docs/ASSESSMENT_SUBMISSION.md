# Assessment submission and demo guide

## Portal deliverables

- [ ] Public repository: https://github.com/janaiegeonu/PaySplit
- [ ] Live URL: https://pay-split-pied.vercel.app/
- [ ] Record and link a 3–5 minute demonstration video (not yet supplied).
- [ ] Required tool-choice write-up: [TOOL_CHOICES.md](TOOL_CHOICES.md).
- [ ] Optional supplementary PDF/ZIP/tar.gz, maximum 20 MB; unnecessary if the public repository contains the required material.

The portal screenshot indicates the deadline was December 25, 2026 at 2:42 PM and late submission remains available. Submit promptly; evaluation of late work is at the assessor's discretion.

## Four-minute demonstration plan

| Time | Screen | Narration cues |
|---|---|---|
| 0:00–0:30 | Landing page | PaySplit helps users automatically organize salary into wallets and beneficiaries using fixed or percentage rules. This is an assessment sandbox. |
| 0:30–1:05 | Login and onboarding | Demonstrate sign-in, verification status and dedicated salary account using an approved test user. Explain eligibility restrictions. |
| 1:05–1:45 | Wallets, beneficiaries, rules | Show a wallet, rule review, fixed and percentage allocation and priority. Explain that payday is an estimate, not a funding trigger. |
| 1:45–2:35 | Admin portal | Show existing processed test pay-in; explain independent API reconciliation when webhook delivery failed. Do not send another payment just for the recording. |
| 2:35–3:15 | Customer dashboard and history | Show gross NGN 200,000, fee NGN 2,800, net NGN 197,200 and failed beneficiary deduction of zero. Show receipt, split history and statement. If new successful wallet evidence exists, show it separately. |
| 3:15–3:40 | Settings and mobile view | Demonstrate voice preferences and responsive layout if working; avoid exposing customer details. |
| 3:40–4:15 | GitHub README and architecture | Explain Go, React, PostgreSQL, hosting, ledger and tests. Disclose outstanding webhook/payout limitations. |

Record at readable resolution, use an approved sandbox account, hide credentials and personal identifiers, and verify playback and link permissions. Add the actual video URL to README before submission. Never publish admin credentials; arrange reviewer access privately.

## Suggested reviewer notes

PaySplit is a full-stack salary allocation application built with Go, React/TypeScript and PostgreSQL. The live sandbox is https://pay-split-pied.vercel.app/ and the repository includes setup instructions, architecture, tool choices and acceptance evidence. A recorded NGN 200,000 sandbox salary was reconciled through independent Flutterwave verification, resulting in NGN 197,200 after fees. External payouts remain disabled, and direct webhook delivery is an outstanding provider limitation. Automated builds, routing and dependency scans passed. Demo video: [insert actual accessible video link].

## Final checks

Confirm the repository is public and current, inspect tracked files for secrets and private records (including history), rotate any exposed credentials, ensure reviewer access and video link work, and submit through the portal. Do not claim full PRD sign-off without evidence. Do not upload raw acceptance logs or live credentials.
