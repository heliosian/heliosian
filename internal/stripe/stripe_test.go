package stripe

import (
	"testing"
	"time"
)

func TestVerifyTakesOnlyFreshSignaturesFromTheSecret(t *testing.T) {
	body := []byte(`{"id":"evt_1"}`)
	now := time.Unix(1_800_000_000, 0)
	if err := Verify("whsec", Header("whsec", body, now), body, now.Add(time.Minute)); err != nil {
		t.Errorf("a fresh signature was refused: %v", err)
	}
	if err := Verify("whsec", Header("other", body, now), body, now); err == nil {
		t.Error("another secret's signature was taken")
	}
	if err := Verify("whsec", Header("whsec", body, now), []byte(`{"id":"evt_2"}`), now); err == nil {
		t.Error("a signature over another body was taken")
	}
	if err := Verify("whsec", Header("whsec", body, now), body, now.Add(10*time.Minute)); err == nil {
		t.Error("a ten-minute-old signature was taken")
	}
	if err := Verify("whsec", "v1=abc", body, now); err == nil {
		t.Error("a signature with no time was taken")
	}
}
