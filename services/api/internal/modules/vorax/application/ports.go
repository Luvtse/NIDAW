// Package application declares the ports VORAX consumes from other domains and the
// shared value types crossing those boundaries. Every cross-module interaction goes
// through one of these interfaces; no module internals are imported here.
package application

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// VehicleClass enumerates the courier vehicle classes defined by platform policy.
type VehicleClass string

const (
	VehicleClassCar       VehicleClass = "car"
	VehicleClassMotorbike VehicleClass = "motorbike"
	VehicleClassBicycle   VehicleClass = "bicycle"
)

// Valid reports whether the class is one of the three known values.
func (v VehicleClass) Valid() bool {
	switch v {
	case VehicleClassCar, VehicleClassMotorbike, VehicleClassBicycle:
		return true
	}
	return false
}

// ServiceMode is the driver app's operating preference. It is a preference only;
// permission to receive work is decided by EligibilityPort.
type ServiceMode string

const (
	ModeRide     ServiceMode = "ride"
	ModeDelivery ServiceMode = "delivery"
	ModeOffline  ServiceMode = "offline"
)

// AssignmentKind identifies the kind of work an eligibility or assignment decision concerns.
type AssignmentKind string

const (
	AssignmentRide     AssignmentKind = "ride"
	AssignmentDelivery AssignmentKind = "delivery"
)

// IdentityPort exposes phone identity and account facts owned by the Auth domain.
// VORAX never reads auth tables directly.
type IdentityPort interface {
	// UserIDForPhone resolves a verified phone to its user id (ok=false when unknown).
	UserIDForPhone(ctx context.Context, e164 string) (userID uuid.UUID, ok bool, err error)
	// IsAccountActive reports whether the user may transact (not deleted/suspended).
	IsAccountActive(ctx context.Context, userID uuid.UUID) (bool, error)
}

// DriverAvailability is NIDUS-owned availability state consumed read-only by VORAX
// for the mode toggle's atomic release/reserve semantics.
type DriverAvailability struct {
	DriverID    uuid.UUID
	NidusOnline bool
	UpdatedAt   time.Time
}

// NidusAvailabilityPort lets VORAX observe and atomically release availability that
// NIDUS owns. Release must remove the driver from both pools in one operation.
type NidusAvailabilityPort interface {
	Get(ctx context.Context, driverID uuid.UUID) (DriverAvailability, error)
	// ReleaseAvailability removes the driver from ride availability; returns when both
	// NIDUS and VORAX views agree the driver is offline. Idempotent.
	ReleaseAvailability(ctx context.Context, driverID uuid.UUID, reason string) error
}

// EligibilityDecision carries the shared eligibility service verdict plus an
// explainable reason code suitable for surfacing in driver UI.
type EligibilityDecision struct {
	Allowed bool
	// ReasonCode is stable machine-readable text (e.g. "vehicle_class_not_permitted",
	// "commission_restriction_active", "active_assignment_conflict").
	ReasonCode string
	// Message is human-readable rendering guidance sourced from the backend so apps
	// never hard-code requirements.
	Message string
}

// EligibilityRequest is the single input shape for both eligibility questions.
type EligibilityRequest struct {
	DriverID uuid.UUID
	Class    VehicleClass
	Mode     ServiceMode
	Kind     AssignmentKind
}

// EligibilityPort is the sole authority for assignment eligibility, shared with NIDUS.
// It checks vehicle class, requested mode, document status, commission debt, active
// assignment conflicts, and service-specific rules. VORAX must not re-implement any
// part of this decision locally.
type EligibilityPort interface {
	CanGoOnline(ctx context.Context, req EligibilityRequest) (EligibilityDecision, error)
	CanReceiveAssignment(ctx context.Context, req EligibilityRequest) (EligibilityDecision, error)
}

// CommissionState is the driver's shared commission-account posture relevant to dispatch.
type CommissionState struct {
	DriverID uuid.UUID
	// AmountOwedMinorUnits and CreditBalanceMinorUnits are separate non-negative balances
	// in integer minor units. Credit offsets future charges only.
	AmountOwedMinorUnits    int64
	CreditBalanceMinorUnits int64
	Restricted              bool
	Suspended               bool
}

// CommissionAccountPort exposes the Ledger-owned, driver-keyed commission account.
// Charges carry an idempotency key enforced at the ledger; restaurant commission is
// never charged through this port.
type CommissionAccountPort interface {
	State(ctx context.Context, driverID uuid.UUID) (CommissionState, error)
	// ChargeDelivery records one commission obligation for a completed delivery,
	// exactly once per (order_id, idempotency_key).
	ChargeDelivery(ctx context.Context, driverID uuid.UUID, orderID uuid.UUID, amountMinorUnits int64, currency string, idempotencyKey string) error
}

// PaymentIntent describes a split-beneficiary collection: NIDAW never holds customer
// funds; each line names its own beneficiary destination resolved from configuration.
type PaymentLine struct {
	Beneficiary       string // "restaurant", "platform_restaurant_commission", "courier", "platform_courier_commission", "tip", "tax"
	AmountMinorUnits  int64
	Currency          string
	DestinationConfig string // §6 config key whose value supplies the destination
}

type PaymentIntent struct {
	OrderID        uuid.UUID
	PayerUserID    uuid.UUID
	Lines          []PaymentLine
	Provider       string // telebirr | chapa | mpesa | cash
	IdempotencyKey string
}

type PaymentStatus string

const (
	PaymentPending   PaymentStatus = "pending"
	PaymentSucceeded PaymentStatus = "succeeded"
	PaymentFailed    PaymentStatus = "failed"
	PaymentReversed  PaymentStatus = "reversed"
)

// PaymentsResult is keyed to (provider, provider_transaction_id); success requires
// provider verification, never callback receipt alone.
type PaymentsResult struct {
	Status                PaymentStatus
	Provider              string
	ProviderTransactionID string
}

// PaymentsPort delegates to the existing payment adapters. Callback handling must be
// idempotent on provider + provider_transaction_id.
type PaymentsPort interface {
	CreateIntent(ctx context.Context, intent PaymentIntent) (PaymentsResult, error)
	Status(ctx context.Context, provider, providerTransactionID string) (PaymentsResult, error)
}

// NotificationsPort delivers lifecycle notifications. Phone numbers reaching external
// channels must already be proxied or masked by the caller boundary.
type NotificationsPort interface {
	Send(ctx context.Context, recipientUserID uuid.UUID, channel, template string, payload map[string]string, correlationID string) error
}

// LocationPort is the shared location infrastructure. Reads are permission-aware and
// reconnect-safe; VORAX stores nothing beyond what a delivery record requires.
type LocationPort interface {
	Latest(ctx context.Context, driverID uuid.UUID) (lat, lng float64, at time.Time, ok bool, err error)
	DistanceMeters(ctx context.Context, fromLat, fromLng, toLat, toLng float64) (float64, error)
}

// PromotionContext carries discount evaluation results. Platform-funded promotions may
// never silently reduce courier commission; funding source is explicit.
type PromotionContext struct {
	PromotionID        uuid.UUID
	FundingSource      string // "platform" | "restaurant"
	DiscountMinorUnits int64
}

// PromotionsPort evaluates applicable promotions server-side at checkout.
type PromotionsPort interface {
	Evaluate(ctx context.Context, userID, restaurantID uuid.UUID, subtotalMinorUnits int64, currency string) ([]PromotionContext, error)
}
