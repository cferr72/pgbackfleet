package scheduler

import (
	"math"
	"sort"
	"time"
)

type EstimateMethod string

const (
	LastSuccessful       EstimateMethod = "last_successful"
	HistoricalMedian     EstimateMethod = "historical_median"
	HistoricalP90        EstimateMethod = "historical_p90"
	EWMA                 EstimateMethod = "ewma"
	ConservativeFallback EstimateMethod = "conservative_fallback"
)

type Estimate struct {
	Duration    time.Duration  `json:"duration_ns"`
	Method      EstimateMethod `json:"method"`
	Evidence    int            `json:"evidence_count"`
	Lower       time.Duration  `json:"lower_ns"`
	Upper       time.Duration  `json:"upper_ns"`
	Uncertainty string         `json:"uncertainty"`
}

func EstimateDuration(obs []Observation, cluster, repo string, typ BackupType, method EstimateMethod, fallback time.Duration, now time.Time) Estimate {
	xs := []Observation{}
	for _, o := range obs {
		if o.Success && o.Duration > 0 && o.Type == typ && o.RepositoryID == repo && (o.Infrastructure == "" || o.Infrastructure == cluster) && !o.CompletedAt.After(now) {
			xs = append(xs, o)
		}
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i].CompletedAt.Before(xs[j].CompletedAt) })
	if len(xs) == 0 {
		if fallback <= 0 {
			fallback = time.Hour
		}
		return Estimate{Duration: fallback, Method: ConservativeFallback, Lower: fallback / 2, Upper: fallback * 2, Uncertainty: "no qualifying successful duration evidence"}
	}
	vals := make([]time.Duration, len(xs))
	for i, o := range xs {
		vals[i] = o.Duration
	}
	var d time.Duration
	switch method {
	case LastSuccessful:
		d = vals[len(vals)-1]
	case HistoricalMedian:
		d = quantile(vals, .5)
	case HistoricalP90:
		d = quantile(vals, .9)
	case EWMA:
		alpha := .35
		x := float64(vals[0])
		for _, v := range vals[1:] {
			x = alpha*float64(v) + (1-alpha)*x
		}
		d = time.Duration(x)
	default:
		d = quantile(vals, .9)
		method = HistoricalP90
	}
	lo, hi := vals[0], vals[0]
	for _, v := range vals {
		if v < lo {
			lo = v
		}
		if v > hi {
			hi = v
		}
	}
	unc := "high"
	if len(vals) >= 5 {
		unc = "moderate"
	}
	if len(vals) >= 12 {
		unc = "low"
	}
	if hi > 0 && float64(hi)/float64(maxDuration(d, 1)) > 3 {
		unc = "high; observations include large outliers"
	}
	return Estimate{d, method, len(vals), lo, hi, unc}
}
func quantile(v []time.Duration, q float64) time.Duration {
	x := append([]time.Duration(nil), v...)
	sort.Slice(x, func(i, j int) bool { return x[i] < x[j] })
	if len(x) == 1 {
		return x[0]
	}
	return x[int(math.Ceil(q*float64(len(x)))-1)]
}
func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
