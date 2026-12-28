# PaySplit PRD v1.2 — original section 8 acceptance criteria

Verbatim excerpt from the supplied PRD.

### 8.1 Registration, Email Verification and Onboarding

#### FR-01 — Register an account and verify email

**Priority:** Must have\
**User story:** As a new user, I want to register and verify my email so that I can create a PaySplit account.

**Acceptance criteria:**

**Registration form**

The registration form contains:

- First name — required.
- Last name — required.
- Email address — required.
- Password — required.
- Confirm password — required.

Email addresses must be validated. Password requirements must be displayed and enforced. Password and confirm password must match. Required fields must be validated before submission. Duplicate registration attempts must be handled safely.

After successful registration, PaySplit sends an email verification link or code.

**Email verification**

The user can verify their email using a valid, unexpired link or code. Invalid or expired verification attempts do not verify the email. The user can request another verification message, subject to rate limits. The user cannot proceed to profile setup until their email is verified.

#### FR-02 — Access the dashboard and continue onboarding

**Priority:** Must have\
**User story:** As a user, I want to access my dashboard after verifying my email and continue onboarding when I am ready.

**Acceptance criteria:**

- After successful email verification, the user can access the dashboard or continue directly to profile setup.
- The dashboard indicates when profile setup or identity verification is incomplete.
- The user can resume onboarding without restarting completed steps.
- The user can access permitted dashboard and configuration features while verification is incomplete.
- Restricted financial actions remain blocked until required verification and eligibility checks are approved.
- The interface clearly explains which actions are unavailable and what the user must do to unlock them.

#### FR-03 — Set up profile and country

**Priority:** Must have\
**User story:** As a user, I want to provide my country and phone number so that PaySplit can apply the correct onboarding and verification process.

**Acceptance criteria:**

- The profile setup form contains Country and Phone number, both required.
- Phone numbers are validated according to the selected country's format.
- Country and phone number are saved against the user's profile.

#### FR-04 — Complete regional identity verification and liveness

**Priority:** Must have\
**User story:** As a user, I want to complete the identity-verification process so that I can access PaySplit's financial functionality.

**Acceptance criteria:**

**Nigeria identity verification**

If the selected country is Nigeria, PaySplit displays two options: BVN and NIN. The user must select one option. Selecting BVN displays a required BVN field; selecting NIN displays a required NIN field. The user is not required to submit both identifiers for the initial verification step. The selected identifier is submitted to the approved verification provider.

Where the configured provider process requires a verification code, the user can enter and submit the code. Invalid or expired codes do not advance the process. Successful identity verification advances the user to liveness where required.

**International identity verification**

If the selected country is international, PaySplit displays the identity fields configured for that jurisdiction. Depending on the country and provider, fields may include legal name, date of birth, residential address, identity document details, document capture, verification code or additional challenge. Only applicable and supported fields are displayed. Required fields are clearly identified and validated. The user is informed if further information or manual review is required.

**Liveness verification**

Both Nigeria and international verification paths lead to the common liveness stage where required. The user receives clear instructions before starting. Required camera permissions are requested. The user can retry when permitted by the provider. Pending review is displayed as pending, not approved. Liveness is not marked successful until the required provider result is received. Overall KYC status becomes Approved only after all mandatory checks have passed.

**Completion**

Once mandatory onboarding and verification requirements are satisfied, the user receives access to the full financial functionality available to them. The user can return to an incomplete verification process without unnecessarily repeating completed steps. The system maintains the correct verification status and eligibility restrictions.

#### FR-05 — Display and maintain verification status

**Priority:** Must have\
**User story:** As a user, I want to see my verification status so that I know whether I need to take further action.

**Acceptance criteria:**

- The system supports statuses including Not started, In progress, Pending review, Action required, Approved, Rejected and Re-verification required where applicable.
- Displayed status reflects the authoritative provider result.
- The user receives a clear next step when action is required.
- Provider-specific statuses are mapped consistently.
- A status change updates the user's eligibility for applicable financial actions.
- Sensitive identity information is masked and protected.

### 8.2 Financial Eligibility and Restrictions

#### FR-06 — Enforce verification and financial eligibility

**Priority:** Must have\
**User story:** As PaySplit, I must ensure that users complete the required verification before performing restricted financial transactions.

**Actions allowed after email verification but before KYC approval**

Subject to applicable policy, users may log in and access the dashboard, view their profile and settings, view verification status and continue onboarding, view product explanations and onboarding guidance, create or edit Wallet configurations, add or edit Beneficiary details, and create or edit draft split rules.

These are configuration and viewing permissions; they do not authorise financial execution.

**Restricted actions before KYC approval**

Unless explicitly permitted by the provider and applicable policy, users must not be able to activate or execute financial split rules, receive funds through a virtual account where approved verification is required, initiate external Beneficiary transfers, move money from a Wallet to the salary account, or perform other restricted financial actions.

**Acceptance criteria:**

- Every restricted action is checked by the backend.
- A user cannot bypass restrictions by sending a direct API request.
- The interface explains the restriction and the required next step.
- Saved configurations do not execute while required eligibility is missing.
- Once required verification and authorisation conditions are satisfied, permitted actions become available.
- KYC approval alone does not bypass available-balance, transaction-limit or payment-authorisation controls.

### 8.3 Dedicated Salary Collection Account and Expected Salary Date

#### FR-07 — Provision a dedicated salary collection account

**Priority:** Must have\
**User story:** As an eligible user, I want a dedicated virtual account so that my employer can pay my salary directly into PaySplit.

**Acceptance criteria:**

- Each eligible user is assigned a dedicated virtual collection account through PaySplit's approved banking or payment partner.
- The account is intended to receive the user's salary.
- PaySplit initiates account provisioning after required eligibility and verification conditions are satisfied.
- Users are not required to manually open an external bank account.
- On successful provisioning, account name, account number and bank name are displayed.
- Users can copy and share their salary account details with their employer or payroll department.
- The account is associated with the correct PaySplit user and financial records.
- Incoming salary payments are recorded against the correct user.
- Funds are not treated as available for splitting until required provider and ledger confirmations are received.
- Duplicate payment notifications do not create duplicate incoming transactions or split executions.
- If account provisioning fails or remains pending, the user sees the correct status and next step.
- Users can access their salary account details after setup.

#### FR-08 — Set and manage expected salary date

**Priority:** Must have\
**User story:** As a user, I want to set the date I normally expect my salary so that PaySplit can show when my next salary and split are expected.

**Acceptance criteria:**

- The user can set an expected salary date using a day of the month, from 1 to 31.
- The date represents the user's expected monthly salary payment date.
- The user can edit the expected date from the relevant account or salary settings.
- The dashboard displays the next expected salary date.
- The Split section displays the next expected split date based on the expected salary date.
- If the selected day does not exist in a particular month, the expected date uses the last calendar day of that month.
- The expected date is an estimate and must not be treated as confirmation that salary has been received.
- PaySplit must not execute an automatic split solely because the expected date has arrived.
- Automatic execution only begins after a qualifying salary payment has been confirmed and funds are available.
- If salary has not arrived by the expected date, the interface must show that salary is still awaited rather than displaying a successful or completed split.
- The user can update their expected salary date if their employer changes the payroll schedule.

### 8.4 Wallets and Beneficiaries

#### FR-09 — Create and manage Wallets

**Priority:** Must have\
**User story:** As a user, I want to create Wallets with different purposes and optionally set a target amount so that I can organise and track my financial goals.

**Acceptance criteria:**

The Wallet creation form contains:

- Wallet name — required.
- Wallet category — required.
- Target amount — optional.
- Description — optional.

Supported categories include Savings, Emergency, Rent, Bills, Education, Travel, Investment and Other.

Users can select a category and enter a Wallet name. If the user enters a target amount, it must be a valid positive amount in the Wallet’s supported currency. A newly created Wallet starts with a zero balance. A successfully created Wallet appears in the user's Wallet list and is available as a split-rule destination.

After entering the Wallet details, the user can choose:

- **Save Wallet:** create the Wallet and return to the Wallet experience. The user can create a split rule for it later.
- **Save Wallet and Create Split Rule:** create the Wallet and proceed directly to the split-rule flow with that Wallet selected as the destination.

A Wallet can have no more than one split rule. If a rule already exists for the Wallet, the user is directed to reconfigure that rule rather than create another one. Users can edit supported Wallet details, including the target amount. A Wallet with a non-zero balance or pending transactions cannot be silently deleted. Wallets are linked to the correct user.

#### FR-10 — View Wallet details and activity

**Priority:** Must have\
**User story:** As a user, I want to open a Wallet and understand its balance, purpose, target progress and activity.

**Acceptance criteria:**

The Wallet detail view displays:

- Wallet name and category.
- Target amount and progress, where a target is set.
- Available balance.
- Total amount allocated to the Wallet.
- Total amount moved back to the salary account.
- Pending or unavailable amounts, where applicable.
- Linked split rule, if one exists.
- Recent Wallet activity and access to full transaction history.

When a target is set, progress is calculated using the Wallet’s current balance against its target amount. The target is informational: it does not lock funds, prevent transfers or change split execution. The user can edit or remove the target. If no target is set, target progress is not displayed.

The user can access supported Wallet settings. Balances and activity agree with authoritative financial records.

#### FR-11 — Move money from a Wallet back to the salary account

**Priority:** Should have, subject to provider support\
**User story:** As a user, I want to move money from my Wallet back to my salary account so that I can access funds I previously allocated.

**Acceptance criteria:**

- The user can initiate a move from an eligible Wallet to their own dedicated salary account.
- The action is labelled clearly, such as **Move to Salary Account**.
- The user enters the amount to move.
- The confirmation screen shows the source Wallet, destination salary account, amount and applicable fees.
- The system validates the Wallet's available balance, pending transactions, user eligibility and provider permissions.
- An amount exceeding the available Wallet balance is rejected.
- The transaction is recorded as an internal movement from the Wallet to the salary account, not as an external Beneficiary transfer.
- The Wallet balance and salary account balance are updated according to the authoritative transaction state.
- Pending, failed and successful movements are displayed accurately.
- Duplicate requests cannot move the same funds more than once.
- If the provider does not support this movement, the capability must not be presented as available until an approved alternative is established.

#### FR-12 — Add and manage Beneficiaries

**Priority:** Must have\
**User story:** As a user, I want to save Beneficiaries with their payment details and categories so that I can select them when creating split rules.

**Acceptance criteria:**

The Beneficiary creation form contains:

- Beneficiary name — required.
- Beneficiary category — required.
- Bank name — required.
- Account number — required.
- Account name — populated through account lookup where supported.
- Payment narration or reference — optional.

Supported categories include Family, Personal, Rent, Utilities, Education, Bills and Other.

The user can select a supported bank and enter the account number. PaySplit validates account details through the approved provider where account lookup is supported. Where account lookup returns an account name, PaySplit displays it for confirmation before saving. Invalid or unsupported payment details prevent successful creation and display an actionable message.

After entering the Beneficiary details, the user can choose:

- **Save Beneficiary:** create the Beneficiary and return to the Beneficiary experience. The user can create a split rule for it later.
- **Save Beneficiary and Create Split Rule:** create the Beneficiary and proceed directly to the split-rule flow with that Beneficiary selected as the destination.

A Beneficiary can have no more than one split rule. If a rule already exists for the Beneficiary, the user is directed to reconfigure that rule rather than create another one.

Creating a Beneficiary does not initiate a transfer. A saved Beneficiary appears in the Beneficiary list and is available as a split-rule destination. Sensitive account details are protected and masked where appropriate. Users can edit supported details. Critical changes to bank or account details are revalidated where required. Removing a Beneficiary does not delete historical transactions.

#### FR-13 — View Beneficiary details

**Priority:** Must have\
**User story:** As a user, I want to open a Beneficiary and see their details, linked rule and transfer history.

**Acceptance criteria:**

The detail view displays Beneficiary category, bank name, account number masked by default, account name where available, payment narration or reference where provided, date added, and linked split rule if one exists.

The user can edit or remove the Beneficiary where permitted. If no rule exists, the user can create one from the Beneficiary detail view. If a rule exists, the user can view and reconfigure that rule from the detail view. The page shows recent transfers and provides access to the full transfer history. Each transfer can be opened to view its transaction details and receipt. Beneficiaries do not display an internal PaySplit Wallet balance. A separate verification-status section is not required in the Beneficiary detail view.

### 8.5 Split Rules and Execution

#### FR-14 — Create a split rule

**Priority:** Must have\
**User story:** As a user, I want to create a split rule so that PaySplit can distribute my salary to a selected Wallet or Beneficiary according to my instructions.

**Acceptance criteria:**

The rule-creation form contains:

- Rule name — required.
- Destination type — Wallet or Beneficiary.
- Destination — required selection from the user's saved destinations.
- Allocation method — Fixed amount or Percentage.
- Allocation value — required.
- Priority — required.

Each rule has exactly one destination and one allocation method. Each Wallet or Beneficiary can have no more than one split rule. The system prevents creating a second rule for a destination that already has one. Users who want to allocate to multiple destinations create separate rules for each destination.

If a user starts rule creation from a Wallet or Beneficiary detail view, that destination is preselected. The form validates required fields and invalid allocation values. The user can review the complete rule before activation. The rule is saved against the correct user. A rule cannot execute until required financial eligibility and payment conditions are satisfied.

#### FR-15 — Configure allocation and priority

**Priority:** Must have\
**User story:** As a user, I want to choose how much salary goes to each destination and set the order in which my rules execute.

**Acceptance criteria:**

- The user can choose either Fixed amount or Percentage.
- Fixed amount rules specify an amount.
- Percentage rules specify a percentage of the original confirmed salary payment.
- Percentage calculations use the original eligible salary amount before any split rules are executed.
- The percentage calculation base does not reduce after a higher-priority rule executes.
- Priority determines execution order, with Priority 1 being the highest and Priority 10 being the lowest.
- Rules execute in ascending priority order.
- If two rules have the same priority, the earlier-created rule executes first.
- The user can change a rule's priority.
- The rule list displays the current priority order.
- Priority cannot override KYC, payment authorisation, available-funds or transaction-limit restrictions.
- The system prevents total successful allocations from exceeding funds available for distribution.

#### FR-16 — Review and activate a split rule

**Priority:** Must have\
**User story:** As a user, I want to review my split rule before activating it so that I understand where my salary will go.

**Acceptance criteria:**

- The review displays the rule name, destination, category where applicable, allocation method, allocation value and priority.
- The user must explicitly confirm activation.
- Missing fields and invalid allocation values prevent activation.
- If required KYC or payment authorisation is incomplete, the system blocks financial execution and explains why.
- Saving a draft does not initiate a financial transaction.
- The user can edit or cancel before activation.

#### FR-17 — View and manage split rules

**Priority:** Must have\
**User story:** As a user, I want to view and manage my split rules so that I can control how my salary is distributed.

**Acceptance criteria:**

The rules list displays rule name, destination, allocation method and value, priority and status. The user can view All, Active, Paused and Draft rules where applicable. The user can open a rule to inspect its complete configuration and execution history.

The user can edit, pause, resume or delete a rule where permitted. A user can reconfigure a destination’s existing rule from that destination’s detail view. Pausing a rule prevents future executions after the pause takes effect. Deleting a rule does not delete historical execution records or transactions. A rule that cannot execute due to verification, funds or provider issues is not misleadingly displayed as fully operational.

#### FR-18 — Execute automatic and manual splits

**Priority:** Must have\
**User story:** As a user, I want PaySplit to execute my active split rules automatically when my salary arrives, and allow me to initiate a split manually when eligible funds are available.

**Acceptance criteria:**

**Automatic execution**

- A confirmed and available salary payment triggers the automatic split process for the applicable pay cycle.
- Only active rules are considered.
- Rules are evaluated in priority order.
- The same salary payment or pay cycle cannot trigger duplicate split execution.
- The system checks available funds, eligibility, limits and payment permissions before execution.
- The system records each rule execution and its resulting transaction.
- Pending or failed allocations are not counted as successful allocations.
- Provider timeouts are reconciled before potentially duplicate retries.

**Manual Run Now**

- The user can initiate a split using a Run Now action.
- Run Now evaluates active rules against eligible salary funds currently available and not previously allocated.
- The system must not allocate the same funds more than once.
- The user is shown a review of the rules and expected allocations before confirming the manual execution.
- The system validates available funds and other applicable restrictions before proceeding.
- A manual execution is recorded separately from an automatic execution.
- Manual execution must not cause the same salary payment to be split again.
- The user receives a clear result showing successful, pending, failed and skipped allocations.

#### FR-19 — Handle insufficient funds and remaining salary

**Priority:** Must have\
**User story:** As a user, I want PaySplit to handle insufficient salary funds predictably so that my allocations do not exceed the money I received.

**Acceptance criteria:**

- PaySplit evaluates rules in priority order.
- Each rule is checked against funds remaining after previous successful allocations.
- A fixed-amount rule is executed only if its full requested amount is available.
- If the full amount is unavailable, the rule is skipped rather than partially fulfilled.
- A skipped rule is recorded as **Skipped — Insufficient Funds**, with its requested and available amounts.
- The system continues evaluating subsequent rules against the remaining available funds.
- Percentage-based rules calculate their requested amount from the original confirmed salary payment, but must still pass the available-funds check when their turn arrives.
- The overall split is marked Successful when all applicable allocations succeed; Partially Completed when at least one allocation succeeds but another is skipped or fails; Failed when no allocation succeeds and the execution cannot complete; and Pending when relevant transactions are awaiting confirmation.
- Any salary remaining after execution stays in the dedicated salary collection account.
- The remaining amount is not automatically moved to a Wallet or Beneficiary.
- Rounding must follow a consistent rule and must never cause allocations to exceed available funds.

#### FR-20 — View split execution history and details

**Priority:** Must have\
**User story:** As a user, I want to view previous salary splits and their allocation breakdowns so that I understand what happened during each pay cycle.

**Acceptance criteria:**

The Split History displays each execution with execution date, salary amount received or used, total allocated to Wallets, total transferred to Beneficiaries, remaining salary and overall execution status.

The user can open an execution to view its full breakdown. The breakdown shows each rule, destination, requested amount, actual amount, priority and status. Skipped rules show the reason. Pending and failed transfers show their latest available status. The user can access related transaction details and receipts. Historical split records remain available even if a rule or destination is later edited or deleted.

### 8.6 Dashboard and Transaction History

#### FR-21 — View the dashboard

**Priority:** Must have\
**User story:** As a user, I want to see a clear overview of my salary, allocations, balances and upcoming split so that I can understand my financial position.

**Acceptance criteria:**

The dashboard provides a summary of dedicated salary account details and current balance, salary received over a clearly labelled period, total amount successfully allocated, total Wallet balance, salary remaining in the collection account, next expected salary date and split date, recent split activity, Wallets and their available balances, recent transactions and their statuses, and verification or setup prompts when action is required.

Salary account details can be copied or shared. The expected salary date is clearly labelled as expected, not confirmed. The dashboard distinguishes salary received from internal Wallet allocations and external Beneficiary transfers. Internal allocations must not be counted as new incoming money. Dashboard values agree with authoritative financial records. Pending and failed transactions must not be represented as successful balance increases. Users without a salary account or required setup receive an appropriate prompt. A relevant Run Now action is available when the user has eligible, unallocated salary funds.

#### FR-22 — View transaction history

**Priority:** Must have\
**User story:** As a user, I want to view all my financial transactions in one place so that I can track every movement of my salary.

**Acceptance criteria:**

The central transaction history includes salary received, automatic Wallet allocations, Beneficiary transfers, Wallet-to-salary-account movements, applicable fees, refunds and reversals, and failed, pending and retrying transactions.

Each transaction displays transaction reference, description, transaction type, category or destination, source, destination, date and time, amount and status.

Users can filter by transaction type, status, Wallet or Beneficiary, and date range; search available descriptions and transaction references; open a transaction to inspect its full details; access receipts for supported completed transactions; and download account statements in CSV or PDF.

Failed and reversed transactions remain visible for traceability. Duplicate provider events must not create duplicate transaction records.

#### FR-23 — View transaction details and receipts

**Priority:** Must have\
**User story:** As a user, I want to open a transaction and access its receipt so that I have a reliable record of each financial movement.

**Acceptance criteria:**

The transaction detail view displays transaction reference, transaction type, amount, current status, date and time, source account or Wallet, destination account, Wallet or Beneficiary where applicable, related split rule or execution where applicable, payment provider reference where available, and applicable fees.

Failed transactions display a reason or next step where supported. An uncertain provider response is not presented as a definitive failure. A receipt is available for successful transactions where supported. The receipt contains the relevant transaction reference, amount, date, source, destination and status. Users can download or share available receipts. Receipts must reflect the authoritative transaction record. Users can download account statements in CSV or PDF for a selected period. Statement totals must reconcile with the underlying transaction records.

### 8.7 Settings and Notifications

#### FR-24 — Manage notification preferences

**Priority:** Must have\
**User story:** As a user, I want to manage optional notifications so that I receive useful updates about my account and transactions.

**Acceptance criteria:**

Settings includes a Notification Preferences section. Supported channels may include email, push notifications and SMS, depending on launch capabilities.

The following transactional email notifications are supported:

- Welcome and email verification.
- Verification result.
- Salary received.
- Receipt for each successful disbursement.
- Failed-transfer alert.
- Monthly split summary.

Users can manage optional notification preferences where supported. Mandatory security, legal, compliance and service notices are distinguished from optional notifications. Duplicate notifications for the same event are avoided. Sensitive identity and account information is not unnecessarily exposed in notifications. Notification preferences do not change the execution or status of financial transactions.

#### FR-25 — Manage profile, salary account and settings

**Priority:** Must have\
**User story:** As a user, I want to manage my profile, salary account and account preferences so that my information remains accurate.

**Acceptance criteria:**

Users can view and update supported profile information, view their verification status and any required next steps, view and copy their dedicated salary account details, and set or change their expected salary date.

Sensitive changes require appropriate confirmation or authentication. The interface explains the impact of consequential account changes. Account closure follows the applicable policy and preserves required financial records.

### 8.8 Security, Ledger and Reliability

#### FR-26 — Protect user data and enforce access controls

**Priority:** Must have\
**User story:** As a user, I want my personal and financial information protected from unauthorised access.

**Acceptance criteria:**

Users can access only resources they are authorised to view or change. Backend access controls apply to Wallets, Beneficiaries, split rules, salary accounts and transactions. Sensitive identity and payment details are masked where appropriate. Secrets and provider credentials are not exposed in client applications or ordinary logs. Sensitive operations are auditable. Unauthorised access attempts are rejected.

#### FR-27 — Maintain an accurate double-entry ledger

**Priority:** Must have\
**User story:** As PaySplit, I must maintain a reliable and auditable record of every financial movement and account balance.

**Acceptance criteria:**

Every financial movement is represented in the ledger. The ledger uses a double-entry accounting model. Every transaction has a unique reference. Salary receipts, internal Wallet allocations, Wallet-to-salary-account movements and external Beneficiary transfers are distinguishable. Ledger entries balance according to the accounting model. Pending, successful, failed and reversed transactions are represented accurately. Reversals and refunds create appropriate corresponding ledger entries rather than silently overwriting historical records. Wallet balances and salary account balances are derived from authoritative ledger records. Transaction history, dashboard balances and split execution records remain consistent. Financial records are retained according to applicable policies.

#### FR-28 — Prevent duplicate execution and handle transfer failures safely

**Priority:** Must have\
**User story:** As a user, I want salary splits and transfers to be safe and reliable so that my money is not allocated or paid twice.

**Acceptance criteria:**

Each salary payment has a unique reference. The same salary payment cannot trigger duplicate automatic split executions. The same pay-cycle execution cannot be processed twice. Each external transfer has a unique idempotency reference. Retrying a transfer must not create a second payment to the same Beneficiary for the same instruction. Pending or uncertain provider responses must be reconciled before retrying. Failed transfers must be handled without leaving incorrect permanent balance deductions. The system records retry attempts and their outcomes. Provider delays and outages do not result in misleading transaction statuses. Every execution and transfer can be traced to the originating salary payment and split rule.

### 8.9 Admin

#### FR-29 — Authenticate and manage admin access

**Priority:** Must have\
**User story:** As an authorized PaySplit administrator, I want to securely access the admin dashboard and manage my account.

**Acceptance criteria:**

- The admin dashboard is separate from the customer-facing dashboard and accessible only to authorized administrators.
- Administrators can sign in using their admin credentials.
- Administrators can initiate a forgot-password flow and securely reset their password.
- The system protects admin access using appropriate authentication, session and access-control measures.
- Admin access and sensitive administrative actions are logged.
- Customer accounts cannot access admin functionality.

#### FR-30 — View platform users and user details

**Priority:** Must have\
**User story:** As an authorized administrator, I want to view registered users and their verification status so that I can understand platform activity and identify users eligible for salary pay-in testing.

**Acceptance criteria:**

The admin dashboard displays:

- Total registered users.
- Number of verified users.
- Number of unverified users.
- Total salary paid through PaySplit, based on confirmed salary receipts.

The administrator can search for and open a registered user. The user list clearly distinguishes verification status. Only users who are verified and have a successfully provisioned salary account are eligible for an admin-initiated salary pay-in. Users who are not eligible must not be selectable for that action, and the reason must be clear.

The user detail view displays the user’s profile and verification status, salary account details, salary transactions, Wallets, Beneficiaries, split rules and split execution history, subject to the administrator’s permissions.

#### FR-31 — View salary transactions and destination configuration

**Priority:** Must have\
**User story:** As an authorized administrator, I want to inspect salary transactions, Wallets, Beneficiaries and split rules for each user so that I can review how salary is configured and processed.

**Acceptance criteria:**

- The administrator can view all salary transactions across the platform.
- The administrator can filter or search salary transactions by user, date and status where supported.
- The administrator can open a salary transaction to inspect its details and provider reference where available.
- For a selected user, the administrator can view all their Wallets and Beneficiaries.
- The administrator can view each destination’s category and relevant details, with sensitive account data appropriately masked.
- The administrator can view each destination’s linked split rule, including allocation method, value, priority and status.
- The administrator can see whether each rule was executed for a salary payment and inspect the result, including successful, pending, failed or skipped status and applicable reason.
- Historical transactions and execution records remain available if a user later edits or removes a destination or rule.

#### FR-32 — Initiate and review salary pay-ins

**Priority:** Must have\
**User story:** As an authorized administrator, I want to initiate a salary pay-in to a verified user’s PaySplit salary account and inspect the resulting split so that I can test the end-to-end salary and split flow.

**Acceptance criteria:**

- The administrator can select only a verified user with a successfully provisioned salary account.
- Before initiating a pay-in, the administrator can review the selected user’s salary account and active split rules, including destination, allocation method, value and priority.
- The administrator can enter a salary amount and initiate a pay-in to the selected user’s salary account through the payment provider.
- The pay-in must exercise the provider event flow used to confirm an incoming salary payment.
- Once the pay-in is confirmed, PaySplit processes the user’s active split rules using the same split logic as the customer flow.
- The dashboard displays the amount submitted and confirmed, each rule’s requested and allocated amount, destination, allocation status, skipped-rule reason where applicable, remaining salary and overall split status.
- The administrator can open a run to inspect its details and outcome.
- Each run is recorded with the selected user, amount, administrator, timestamp, provider reference and result.
- The dashboard must not imply that a pay-in or split succeeded until the relevant provider and PaySplit processing results are confirmed.
- Administrative test activity must be isolated according to the configured provider environment and must not be represented as a live customer salary receipt unless it is one.

#### FR-33 — Manage admin profile and settings

**Priority:** Must have\
**User story:** As an administrator, I want to manage my profile and password so that my account information remains current and secure.

**Acceptance criteria:**

The admin settings area allows the administrator to:

- View and edit first name.
- View and edit last name.
- View and edit phone number.
- Change or reset their password through the approved password-management flow.

Sensitive changes require appropriate confirmation or authentication. Changes to admin account settings are recorded in the audit log.

