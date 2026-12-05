package preferences

import "testing"

func TestValidPreferences(t *testing.T) {
	if !validPreferences("female", "21_29", "ios") {
		t.Fatal("expected valid preferences")
	}
	if !validPreferences("prefer_not_to_say", "prefer_not_to_say", "neither") {
		t.Fatal("expected prefer-not-to-say preferences to be valid")
	}
	if validPreferences("unknown", "21_29", "ios") {
		t.Fatal("expected invalid gender to be rejected")
	}
	if validPreferences("male", "99", "android") {
		t.Fatal("expected invalid age group to be rejected")
	}
	if validPreferences("male", "21_29", "web") {
		t.Fatal("expected invalid device to be rejected")
	}
}
