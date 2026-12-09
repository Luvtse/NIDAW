package application

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// PlaceholderMarker prefixes every unresolved owner-decision default. Any code path that
// reads a value and finds the marker must block the dependent operation rather than
// substitute an invented number, destination, or rule.
const PlaceholderMarker = "PLACEHOLDER_NOT_SET"

// ErrOwnerDecisionPending reports that a §6 platform-owner decision is required before
// the dependent operation may proceed. Callers map it to an explicit, auditable failure.
var ErrOwnerDecisionPending = errors.New("platform owner decision pending: configuration placeholder unresolved")

// §6 decision keys. Names match the specification exactly; environment variable names are
// the upper-snake form used by the existing shared config loader convention.
const (
	KeyPaymentsRestaurantDestination = "payments.restaurant_destination"
	KeyPaymentsCourierDestination    = "payments.courier_destination"
	KeyPaymentsCashModel             = "payments.cash_model"
	KeyCommissionRestaurantRate      = "commission.restaurant_rate"
	KeyCommissionCourierRate         = "commission.courier_rate"
	KeyCommissionThresholdWarning    = "commission.thresholds.warning_minor_units"
	KeyCommissionThresholdRestrict   = "commission.thresholds.restriction_minor_units"
	KeyCommissionThresholdCeiling    = "commission.thresholds.hard_ceiling_minor_units"
	KeyCommissionTopupExpiryHours    = "commission.topup_expiry_hours"
	KeyCommissionTopupReuseCheck     = "commission.topup_reuse_check"
	KeyRefundsAuthorization          = "refunds.authorization"
	KeyRefundsReconciliation         = "refunds.reconciliation"
	KeyPricingBaseFee                = "pricing.base_fee.minor_units"
	KeyPricingDistance               = "pricing.distance.per_km_minor_units"
	KeyPricingVehicle                = "pricing.vehicle.class_multipliers"
	KeyKYCDeliveryMinimum            = "kyc.delivery_minimum"
	KeyKYCBackgroundCheckRequired    = "kyc.background_check_required"
	KeyNidusMotorbikeRidePath        = "nidus.motorbike_ride_path"
	KeyDocumentsOptionalVerification = "documents.optional_verification"
	KeyRestaurantPayoutChangePolicy  = "restaurant.payout_change_policy"
)

// AllOwnerDecisionKeys lists every §6 key the module reads, for startup validation and
// configuration documentation generation.
var AllOwnerDecisionKeys = []string{
	KeyPaymentsRestaurantDestination, KeyPaymentsCourierDestination, KeyPaymentsCashModel,
	KeyCommissionRestaurantRate, KeyCommissionCourierRate,
	KeyCommissionThresholdWarning, KeyCommissionThresholdRestrict, KeyCommissionThresholdCeiling,
	KeyCommissionTopupExpiryHours, KeyCommissionTopupReuseCheck,
	KeyRefundsAuthorization, KeyRefundsReconciliation,
	KeyPricingBaseFee, KeyPricingDistance, KeyPricingVehicle,
	KeyKYCDeliveryMinimum, KeyKYCBackgroundCheckRequired,
	KeyNidusMotorbikeRidePath, KeyDocumentsOptionalVerification,
	KeyRestaurantPayoutChangePolicy,
}

// envName converts a dotted config key to the environment variable name used by the
// process configuration surface (e.g. payments.cash_model -> VORAX_PAYMENTS_CASH_MODEL).
func envName(key string) string {
	return "VORAX_" + strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(key))
}

// IsPlaceholder reports whether a resolved value is still the unowned default.
func IsPlaceholder(value string) bool {
	return value == "" || strings.HasPrefix(value, PlaceholderMarker)
}

// RawDecision resolves a §6 string-valued decision. The fallback must be either a real
// value already ratified by the owner or a PlaceholderMarker-prefixed default; it is
// returned verbatim when the environment does not supply the key.
func RawDecision(key, placeholderDefault string) string {
	if !strings.HasPrefix(placeholderDefault, PlaceholderMarker) {
		// Non-placeholder defaults are only permitted once the owner has ratified a value;
		// guard against silent invention at call sites by still allowing them but never
		// treating empty as valid.
		if placeholderDefault == "" {
			placeholderDefault = PlaceholderMarker
		}
	}
	return strings.TrimSpace(orDefault(os.Getenv(envName(key)), placeholderDefault))
}

// RequiredDecision returns the resolved value or ErrOwnerDecisionPending while the value
// remains a placeholder. Dependent functionality must fail closed with this error.
func RequiredDecision(key, placeholderDefault string) (string, error) {
	v := RawDecision(key, placeholderDefault)
	if IsPlaceholder(v) {
		return "", ErrOwnerDecisionPending
	}
	return v, nil
}

// RequiredIntDecision resolves an integer §6 decision (rates in basis points, thresholds
// in minor units, hour windows) or fails closed.
func RequiredIntDecision(key string, placeholderDefault int) (int64, error) {
	def := PlaceholderMarker
	if placeholderDefault != 0 {
		def = strconv.FormatInt(int64(placeholderDefault), 10)
	}
	raw, err := RequiredDecision(key, def)
	if err != nil {
		return 0, err
	}
	n, convErr := strconv.ParseInt(raw, 10, 64)
	if convErr != nil {
		return 0, errors.New("owner decision " + key + " is not an integer")
	}
	return n, nil
}

func orDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// Night pricing policy shape fixed by the specification (Phase 10). These describe the
// window and multiplier identity, not owner-discretionary rates; the base fee itself
// remains a §6 decision (KeyPricingBaseFee / per-vehicle rules) and is never defaulted
// here.
const (
	NightTimezoneID      = "Africa/Addis_Ababa"
	NightWindowStartHour = 22 // inclusive, local Addis time
	NightWindowEndHour   = 6  // exclusive, local Addis time
	NightMultiplierNum   = 3  // 1.5x expressed as an exact rational: numerator...
	NightMultiplierDenom = 2  // ...over denominator. Never applied to food, tips, or taxes.
	NightPolicyVersion   = "night-1.5-addis-v1"
)

// InNightWindow reports whether t (already converted to Africa/Addis_Ababa) falls inside
// the 22:00–06:00 window. Boundary semantics: 22:00:00 is in, 06:00:00 is out.
func InNightWindow(addisHour, addisMinute int) bool {
	if addisHour < 0 || addisHour > 23 || addisMinute < 0 || addisMinute > 59 {
		return false
	}
	return addisHour >= NightWindowStartHour || addisHour < NightWindowEndHour
}

// ApplyNightMultiplier scales a base amount (fare or delivery fee, integer minor units)
// by the exact 3/2 rational, rounding half up, without any floating point. It applies
// only to base amounts; callers must never pass food subtotals, tips, or taxes.
func ApplyNightMultiplier(baseMinorUnits int64) int64 {
	if baseMinorUnits <= 0 {
		return 0
	}
	num := baseMinorUnits*NightMultiplierNum + NightMultiplierDenom/2
	return num / NightMultiplierDenom
}
