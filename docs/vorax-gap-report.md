# VORAX — Phase 0 Audit: File-Level Map and Gap Report

Status authority: `NIDAW VORAX — Complete Implementation Plan` (this document supersedes overlapping
Auth/Security/Driver-Substitute roadmap sections; stricter rule wins, resolutions recorded here).
Legend: **present** = exists and conforms · **partial** = exists but non-conforming/incomplete ·
**missing** = does not exist · **non-conforming** = exists but violates spec.

All findings below were verified against repository state at commit `3e96144` (2026-12-08).

---

## 1. Module inventory (what exists today)

### 1.1 Backend — `services/api/internal/modules/vorax/`
| File | Content | Assessment |
|---|---|---|
| `domain/order_policy.go` | `CalculateTotals` cart pricing | **non-conforming** — uses `float64` money (`PricedLine.UnitPrice float64`, lines 17–24); spec §5 requires integer minor units, no floats |
| `application/order_service.go` | `CreateOrderCommand`, validation, `OrderWriter` port | **partial** — no idempotency key on creation (§5 Phase 4/17), no pricing snapshot hand-off |
| `application/read_service.go` | Restaurant/menu/order/tracking read models | **non-conforming** — `float64` prices throughout (`Restaurant.DeliveryFee`, `MenuItem.Price`, `OrderSummary.*`) |
| `infrastructure/postgres/order_writer.go` | Atomic tx order insert | **partial** — transactional ✓, server-side price re-validation ✓; **no idempotency**, **no immutable JSON item/pricing snapshot**, status written as `'pending'` (not in §Phase 5 lifecycle vocabulary), `float64` scan targets |
| `infrastructure/postgres/readers.go` | SQL readers | partial (same float issue) |
| `interfaces/http/router.go` | Discovery, menu, create-order, list, tracking endpoints | **partial** — auth-scoped customer endpoints ✓; no night multiplier, no payment selection, no cancel/transition endpoints, no dispatch hooks |
| Tests: `order_policy_test.go`, `order_service_test.go`, `read_service_test.go` | unit coverage of current behavior | present |

Registered in `cmd/server/main.go:47,335` (`voraxhttp.RegisterRoutes`). Mounted under `/api/v1/vorax`.

### 1.2 Adjacent backend modules relevant to VORAX
| Area | Location | Assessment |
|---|---|---|
| NIDUS ride dispatch / availability | `internal/modules/nidus/application/commands/dispatch.go`, `ride_lifecycle.go` | present for rides; **no shared eligibility service** consumed by VORAX (missing entirely — see §1.5) |
| Driver substitute relationships | `nidus/domain/entities/substitute.go`, migration `034_driver_substitutes.sql` | **non-conforming for VORAX** — has `vehicle_label` but **no `substitute_vehicle_class` column** (verified: zero hits for `substitute_vehicle_class` across `services/`, `apps/`, `packages/`) |
| Driver documents | migration `026_driver_documents.sql` | **non-conforming** — `status ∈ {pending,verified,rejected,expired}` only; **no `requirement_status ∈ {required, optional_voluntary}`**, no vehicle-class linkage |
| Ledger / commission account | `ledger/domain/entities/ledger.go`, `ledger/application/services/`, migration `004_ledger_schema.sql` | **partial** — generic ledger with `idempotency_key` unique index (004:60,74); **no driver commission account keyed to `driver_id`**, no `amount_owed` / `credit_balance` separation, no top-up state machine, no restriction/hard-ceiling logic (grep: zero hits for `amount_owed`, `credit_balance`, `CommissionAccount`) |
| Payments adapters | `payment/`, `payments/`, `shared/integrations/payments/` | present (Telebirr/Chapa et al.); **no restaurant/courier beneficiary split** (§Phase 8) |
| Pricing | `pricing/dynamic_pricing_service.go`, `nidus/.../pricing_service.go` | **non-conforming** vs Phase 10: nidus `pricing_service.go:787` night window `hour >= 22 || hour <= 5` returns **1.2×** (and 1.25 weekend variant in `pricing/dynamic_pricing_service.go:201–205`); spec requires **1.5× over 22:00–06:00 Africa/Addis_Ababa**, base-fare-only, policy-versioned. Timezone evaluated from caller clock (`UTC` conversions at `pricing_service.go:421`), **never `LoadLocation("Africa/Addis_Ababa")`** |
| Event bus / outbox | `shared/eventbus/`, migrations `018_ledger_event_outbox.sql`, `020_corpus_event_outbox.sql`, `024_logix_event_outbox.sql` | present infra; **no vorax outbox/migration** |
| Auth | `modules/auth/`, migrations `031_phone_identity`, `032_rider_activation`, `033_device_sessions` | present; per §0.1 remains authoritative "how" for OTP/sessions/biometrics — no VORAX contradiction found; resolutions needed none so far |
| Driver-onboarding | `modules/driver-onboarding/` | present; **no vehicle-class concept** (see §1.4) |

### 1.3 Migrations — `data/migrations/postgres/` (001…034 + down files)
| Table | Migration | Assessment vs Phase 2 |
|---|---|---|
| `restaurants` | `001_initial_schema.sql:157` | **non-conforming** — admin-seeded only; no owner/auth linkage, no compliance-approval fields, no payout destination; money columns `DECIMAL(10,2)` (`delivery_fee`, `min_order_amount`) → must be integer minor units |
| `menu_items` | `001:186` | **non-conforming** — flat table; **no `menus`, `menu_item_modifiers`, `menu_item_prices`, `restaurant_branches`, `restaurant_hours`**; `price DECIMAL(10,2)` |
| `orders` | `001:210` | **non-conforming** — `subtotal/delivery_fee/total_amount DECIMAL(10,2)`; status default `'pending'`; **no item/pricing JSON snapshots**, no idempotency key, no cancellation/refund/dispute states |
| `order_items` | `001:236` | partial — `unit_price DECIMAL(10,2)`, references live `menu_items` (price can drift; spec demands immutable snapshot) |
| `deliveries` | — | **missing** entirely (no table, no `courier_vehicle_class` snapshot) |
| `commission_obligations` | — | **missing** |
| `drivers.vehicle_class`, `vehicle_class_locked_at` | — | **missing** (zero grep hits for `vehicle_class` in any `.sql` or Go file) |
| `vehicle_class_requirements` lookup | — | **missing** |
| `driver_substitute_relationships.substitute_vehicle_class` | `034` | **missing column** |
| Night-pricing policy storage (base, multiplier, calculated, timezone, policy version) | — | **missing** (nidus fare snapshot `027_nidus_fare_snapshot.sql` exists but no night-policy-version fields; VORAX side absent) |

Reversibility convention: newer migrations ship `_down` counterparts (021–034 pattern); VORAX additions must follow it.

### 1.4 Vehicle-class policy (§2) — overall: **missing**
No representation anywhere: registration flow (`driver-onboarding`, `auth/otp_handlers.go`), document model
(`026`), dispatch (`nidus/.../dispatch.go`), apps. Car/motorbike/bicycle distinction, motorbike ride gating on
NIDUS verification, bicycle ride hard-reject, always-required identity + background check — none implemented.

### 1.5 Mode toggle (§3) — overall: **missing**
Backend: no mode state, no Ride/Delivery/Offline model, no atomic release endpoint (only unrelated hit in
`autonomous/application/av_orchestrator.go`). Shared eligibility service (`CanReceiveAssignment`,
`CanGoOnline`) does not exist in any form.

### 1.6 Event contracts — `packages/event-contracts/catalog.json`
Catalog v1 lists 7 events (corpus ×3, logix ×2, ride.matched, …). **Zero `vorax.*` event types**
(single textual mention of topic `vorax.orders` inside `corpus.booking.approved`). Phase 16 requires
`vorax.order.*`, `vorax.delivery.*`, `vorax.commission.created`, `vorax.payment.status_changed` — **missing**.

### 1.7 Apps
| App | Location | Assessment |
|---|---|---|
| Consumer Flutter | `apps/consumer_app/lib/features/vorax/` (restaurant entity, repo, bloc, menu/list/history/tracking pages) | **partial** — discovery/menu/tracking surface exists; no checkout price breakdown w/ night multiplier, no payment selection; float-based models mirror backend issue |
| Driver Flutter (single app, rides+deliveries) | `apps/driver_app/lib/features/` = auth, documents, earnings, home, profile, ride, security | **missing** — no delivery feature, no mode toggle, no offer card, no commission account/top-up UI, no vehicle-class rendering from backend |
| Admin React console | `apps/admin_console/src/pages/` = Adjustment, DisputeQueue, Reconciliation, WithdrawalApprovals | **partial** — oversight skeleton exists; no restaurant compliance queue, no vehicle-class document administration, no delivery ops |
| Restaurant web app (PWA, §8A) | — | **missing** — no directory under `apps/` (verified `find apps -iname "*restaurant*"` empty) |

---

## 2. §6 config-key presence audit (all 15 decisions)

Search scope: `config/`, `env.example`, `services/api/internal/shared/config/`. Result: **every one of the 15
keys is ABSENT** (0 matches each):

| # | Key | Status | Consequence (per §0.3) |
|---|---|---|---|
| 1 | `payments.restaurant_destination` | absent | Block Phase 8 digital settlement; read via config with placeholder-marked default |
| 2 | `payments.courier_destination` | absent | Block Phase 8 courier earnings |
| 3 | `payments.cash_model` | absent | Block Phase 8 cash flows |
| 4 | `commission.restaurant_rate` | absent | Block Phase 8/9 restaurant split |
| 5 | `commission.courier_rate` | absent | Block Phase 9 charge generation |
| 6 | `commission.thresholds.*` (warning/restriction/hard-ceiling) | absent | Block Phase 9 restriction logic |
| 7 | `commission.topup_expiry_hours` | absent | Block Phase 9 top-up expiry |
| 8 | `commission.topup_reuse_check` | absent | Block Phase 9 verification reuse rule |
| 9 | `refunds.authorization`, `refunds.reconciliation` | absent | Block Phase 5 refund terminal states, Phase 15 disputes |
| 10 | `pricing.base_fee.*`, `pricing.distance.*`, `pricing.vehicle.*` | absent | Block Phase 4 checkout fee calc, Phase 10 VORAX base fee |
| 11 | `kyc.delivery_minimum` | absent | Block Phase 14A activation minimums |
| 12 | `kyc.background_check_required` | absent | Block Phase 14A gating |
| 13 | `nidus.motorbike_ride_path` | absent | Block Phase 2/3/14A motorbike ride enablement wiring |
| 14 | `documents.optional_verification` | absent | Block Phase 13/14A optional-doc handling depth |
| 15 | `restaurant.payout_change_policy` | absent | Block Phase 3/8/8A payout-change UX |

Implementation stance adopted (option (a) of §0.3): every dependent code path reads its named config key
through the typed configuration loader with a **placeholder-marked default** and refuses to execute the
dependent business effect while unset; nothing is invented. No rates/thresholds/fees were authored by this
audit.

---

## 3. §1 domain-boundary conformance (current state)

- VORAX module currently writes only `orders`/`order_items` (its own tables) ✓ (no cross-module private writes found).
- VORAX consumes no published ports yet — direct DB access to shared tables (`restaurants`, `menu_items`, `drivers` FK) without contract layer ⇒ **partial**: acceptable reads today, but Phase 1 ports are missing (fixed in Phase 1 below).
- No private imports of another module's internals by vorax ✓ (imports limited to own module + `internal/shared/*`).
- Packages/event-contracts exists ✓ but has no vorax entries ✗ (Phase 16 gap, catalog extended in Phase 1 with versioned schemas pending real producers).

## 4. §2/§3 conformance summary

Both are **missing** end-to-end (schema, backend services, driver app UI). Recorded gaps:
`vehicle_class` gap confirmed; `substitute_vehicle_class` gap confirmed; no eligibility service; no mode state.

## 5. Contradiction resolutions (§0.1)

| Topic | This plan | Prior roadmap | Resolution |
|---|---|---|---|
| OTP/session/biometric mechanics | silent on how | Auth roadmap §2/§12 binding | Keep existing auth implementation untouched; VORAX consumes IdentityPort only |
| Driver document statuses | adds `requirement_status` dimension | `026` has verification `status` only | Stricter rule: both dimensions coexist; additive migration (Phase 2), no rewrite of existing rows |
| Substitute model | needs `substitute_vehicle_class` | `034` has `vehicle_label` | Additive column + backfill policy deferred to §6 #13-dependent work; not invented |

## 6. Gap register (rollup, phase-tagged)

| ID | Gap | Severity | Fix phase |
|---|---|---|---|
| G-01 | Float money in vorax domain/app/infra + `DECIMAL(10,2)` schema | P1 | Phase 2 + refactor in Phase 4 checkout |
| G-02 | No order idempotency (creation) | P1 | Phase 2 (key) + Phase 4/5 |
| G-03 | No immutable item/pricing snapshots | P1 | Phase 2 |
| G-04 | Order status vocabulary ≠ Phase 5 machine | P1 | Phase 5 |
| G-05 | `vehicle_class` / `vehicle_class_locked_at` absent everywhere | P1 | Phase 2/6 |
| G-06 | `substitute_vehicle_class` absent | P2 | Phase 2 |
| G-07 | `driver_documents.requirement_status` (required vs optional_voluntary) absent | P1 | Phase 2/14A |
| G-08 | Shared eligibility service absent | P1 | Phase 1 (port) / Phase 6–7 (impl) |
| G-09 | Mode toggle absent (backend + driver app) | P1 | Phase 1 (port) / Phase 6/12 |
| G-10 | Deliveries table + courier_vehicle_class snapshot absent | P1 | Phase 2 |
| G-11 | Commission account (driver-keyed, amount_owed/credit_balance, top-ups, thresholds) absent | P1 | Phase 2/9 |
| G-12 | Night pricing: wrong multiplier (1.2), wrong window boundary semantics, UTC not Addis, no policy version, absent in VORAX | P1 | Phase 10 |
| G-13 | Restaurant self-serve onboarding/branches/hours/menu CRUD/order queue absent (backend + PWA) | P1 | Phase 3/8A |
| G-14 | Payment beneficiary split absent | P1 | Phase 8 |
| G-15 | No `vorax.*` event contracts / outbox | P2 | Phase 1 (catalog) / Phase 16 (producers) |
| G-16 | All 15 §6 config keys absent | blocking-dependency | Phase 1 (typed config) |
| G-17 | Driver app lacks delivery/offers/commission UI | P1 | Phase 12 |
| G-18 | Admin console lacks restaurant compliance & vehicle-class doc administration | P2 | Phase 13 |
| G-19 | Consumer app checkout lacks full breakdown/night/payment selection | P2 | Phase 4/12 |
| G-20 | Restaurant web app (PWA) absent | P1 | Phase 3/12 (§8A) |

## 7. Verification notes (reproducibility)

- `go build ./...` in `services/api` succeeds (baseline compiles clean before Phase 1 changes).
- Greps backing claims: `vehicle_class` → 0 hits (`*.sql`, Go); `substitute_vehicle_class` → 0; 
  `amount_owed|credit_balance|CommissionAccount` → 0; all 15 §6 keys → 0 in config surfaces;
  `find apps -maxdepth 2 -iname '*restaurant*'` → empty; catalog.json contains no `vorax.` event type.

---

# Phase 1 — Domain Contracts (implemented)

Deliverables landed with this audit:

1. **`services/api/internal/modules/vorax/application/ports.go`** — consumed ports, defined where used:
   `IdentityPort`, `NidusAvailabilityPort`, `EligibilityPort` (`CanReceiveAssignment`, `CanGoOnline`),
   `CommissionAccountPort`, `PaymentsPort`, `NotificationsPort`, `LocationPort`, `PromotionsPort`.
   Pure interfaces + value types; no NIDUS/Auth/Ledger internal imports (boundary rule §1).
2. **`services/api/internal/modules/vorax/application/config.go`** — typed accessor for all 15 §6 decision
   keys with placeholder-marked defaults (`PLACEHOLDER_NOT_SET` sentinel); dependent operations must call
   `IsPlaceholder` and block rather than invent values (§0.3). Night-policy constants (timezone id,
   window bounds, multiplier numerator/denominator) are declared as spec-fixed *policy shape*, with the
   rate-bearing values still resolved through config at Phase 10 wiring.
3. **`packages/event-contracts/catalog.json`** — added versioned v1 schemas for the planned
   `vorax.order.*`, `vorax.delivery.*`, `vorax.commission.created`, `vorax.payment.status_changed` families,
   explicitly marked `producer_status: "planned"` until Phase 5/7/9/16 persist real transitions behind them
   (rule: no event claimed backed by no transition).

Next gate: owner acceptance of this gap report before Phase 2 (schema) begins.
