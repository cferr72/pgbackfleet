package app

import (
	"os"
	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/policy"
	"testing"
	"time"
)

func BenchmarkParserFleet1000(b *testing.B) {
	c, e := config.Load("../../testdata/fleets/fleet-1000.yaml")
	if e != nil {
		b.Fatal(e)
	}
	raw, e := os.ReadFile("../../testdata/fixtures/default.json")
	if e != nil {
		b.Fatal(e)
	}
	now := time.Unix(1797432000, 0)
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		for _, t := range c.Targets {
			if _, e := metadata.Normalize(raw, t, now); e != nil {
				b.Fatal(e)
			}
		}
	}
}
func BenchmarkPolicyEvaluationFleet1000(b *testing.B) {
	c, e := config.Load("../../testdata/fleets/fleet-1000.yaml")
	if e != nil {
		b.Fatal(e)
	}
	obs := make([][]metadata.Observation, len(c.Targets))
	now := time.Unix(1797432000, 0)
	raw, e := os.ReadFile("../../testdata/fixtures/default.json")
	if e != nil {
		b.Fatal(e)
	}
	for i, t := range c.Targets {
		obs[i], e = metadata.Normalize(raw, t, now)
		if e != nil {
			b.Fatal(e)
		}
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		for i, t := range c.Targets {
			policy.Evaluate(t, c.Policies[t.Policy], obs[i], now)
		}
	}
}
