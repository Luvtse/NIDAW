package application

import (
	"errors"
	"testing"
)

func TestRequiredDecisionFailsClosedOnPlaceholder(t *testing.T) {
	t.Setenv(envName(KeyPaymentsRestaurantDestination), "")
	if _, err := RequiredDecision(KeyPaymentsRestaurantDestination, PlaceholderMarker); !errors.Is(err, ErrOwnerDecisionPending) {
		t.Fatalf("expected fail-closed on unset destination, got %v", err)
	}
	t.Setenv(envName(KeyPaymentsRestaurantDestination), "telebirr:merchant-XXXX")
	v, err := RequiredDecision(KeyPaymentsRestaurantDestination, PlaceholderMarker)
	if err != nil || v != "telebirr:merchant-XXXX" {
		t.Fatalf("resolved value mismatch: %q %v", v, err)
	}
}

func TestRequiredIntDecisionRejectsInventedDefault(t *testing.T) {
	t.Setenv(envName(KeyCommissionThresholdRestrict), "")
	// A zero placeholder default must still fail closed: thresholds are owner decisions.
	if _, err := RequiredIntDecision(KeyCommissionThresholdRestrict, 0); !errors.Is(err, ErrOwnerDecisionPending) {
		t.Fatalf("threshold must not silently default to a number, got %v", err)
	}
}

func TestAllOwnerDecisionKeysCovered(t *testing.T) {
	want := map[string]bool{
		KeyPaymentsRestaurantDestination: true, KeyPaymentsCourierDestination: true,
		KeyPaymentsCashModel: true, KeyCommissionRestaurantRate: true, KeyCommissionCourierRate: true,
		KeyCommissionThresholdWarning: true, KeyCommissionThresholdRestrict: true,
		KeyCommissionThresholdCeiling: true, KeyCommissionTopupExpiryHours: true,
		KeyCommissionTopupReuseCheck: true, KeyRefundsAuthorization: true, KeyRefundsReconciliation: true,
		KeyPricingBaseFee: true, KeyPricingDistance: true, KeyPricingVehicle: true,
		KeyKYCDeliveryMinimum: true, KeyKYCBackgroundCheckRequired: true,
		KeyNidusMotorbikeRidePath: true, KeyDocumentsOptionalVerification: true,
		KeyRestaurantPayoutChangePolicy: true,
	}
	if len(AllOwnerDecisionKeys) != len(want) {
		t.Fatalf("key list length %d, expected %d", len(AllOwnerDecisionKeys), len(want))
	}
	for _, k := range AllOwnerDecisionKeys {
		if !want[k] {
			t.Fatalf("unexpected key %s", k)
		}
	}
}

func TestNightWindowBoundaries(t *testing.T) {
	cases := []struct {
		h, m int
		in   bool
	}{
		{21, 59, false}, {22, 0, true}, {23, 30, true},
		{0, 0, true}, {5, 59, true}, {6, 0, false}, {12, 0, false},
	}
	for _, c := range cases {
		if got := InNightWindow(c.h, c.m); got != c.in {
			t.Errorf("InNightWindow(%d,%d)=%v want %v", c.h, c.m, got, c.in)
		}
	}
}

func TestApplyNightMultiplierIntegerOnly(t *testing.T) {
	// 1500 -> 2250; odd minor units round half up: 1001 -> 1502 (1501.5).
	if got := ApplyNightMultiplier(1500); got != 2250 {
		t.Fatalf("1500*1.5 = %d, want 2250", got)
	}
	if got := ApplyNightMultiplier(1001); got != 1502 {
		t.Fatalf("1001*1.5 = %d, want 1502", got)
	}
	if got := ApplyNightMultiplier(0); got != 0 {
		t.Fatalf("zero base must stay zero, got %d", got)
	}
}

func TestVehicleClassValidation(t *testing.T) {
	for _, v := range []VehicleClass{VehicleClassCar, VehicleClassMotorbike, VehicleClassBicycle} {
		if !v.Valid() {
			t.Fatalf("%s should be valid", v)
		}
	}
	if VehicleClass("truck").Valid() {
		t.Fatal("unknown class must be invalid")
	}
}
