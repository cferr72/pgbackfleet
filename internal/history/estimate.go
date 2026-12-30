package history

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Method string

const (
	LastSuccessful Method = "last_successful"
	RollingMedian  Method = "rolling_median"
	P75            Method = "p75"
	P80            Method = "p80"
	P90            Method = "p90"
	P95            Method = "p95"
	Adaptive       Method = "adaptive"
	EWMA           Method = "ewma"
	SizeAdjusted   Method = "size_adjusted"
	Fallback       Method = "conservative_fallback"
)

type Estimate struct {
	Duration         time.Duration `json:"duration_ns"`
	PlanningDuration time.Duration `json:"planning_duration_ns"`
	Method           Method        `json:"method"`
	Observations     int           `json:"observations"`
	Freshness        time.Duration `json:"freshness_ns,omitempty"`
	Quality          string        `json:"evidence_quality"`
	FallbackReason   string        `json:"fallback_reason,omitempty"`
	P75              time.Duration `json:"p75_ns,omitempty"`
	P80              time.Duration `json:"p80_ns,omitempty"`
	P90              time.Duration `json:"p90_ns,omitempty"`
	P95              time.Duration `json:"p95_ns,omitempty"`
	Confidence       float64       `json:"confidence,omitempty"`
	ReservedDuration time.Duration `json:"reserved_duration_ns,omitempty"`
	SafetyMargin     time.Duration `json:"safety_margin_ns,omitempty"`
}

// generationEvidence reports the PostgreSQL major version that a row proves at
// the as-of cut. ListForEstimates keeps rows by the same rule.
func generationEvidence(r Record, asOf time.Time) (int, bool) {
	if r.SystemID == "" || r.PGVersion == "" || r.ObservedAt.IsZero() || r.ObservedAt.After(asOf) {
		return 0, false
	}
	return postgresMajor(r.PGVersion)
}

// durationEvidence reports whether a row that already is generation evidence
// takes part in the choice of the latest observation of its backup. Failures
// and warnings do: they are rejected only after that choice.
func durationEvidence(r Record, asOf time.Time) bool {
	return r.BackupID != "" && r.Duration > 0 && r.CompletedAt != nil && !r.CompletedAt.After(asOf)
}

// EstimateFromRecords uses one latest observation per stable backup identity.
// Future-completed or future-observed records are excluded at the as-of cut.
func EstimateFromRecords(records []Record, cluster, repo, typ string, asOf time.Time, method Method, fallback time.Duration, targetSize int64) Estimate {
	currentMajor, generationObserved, generationConflict := 0, time.Time{}, false
	for _, r := range records {
		if r.ClusterID != cluster || r.RepositoryID != repo {
			continue
		}
		major, ok := generationEvidence(r, asOf)
		if !ok {
			continue
		}
		if r.ObservedAt.After(generationObserved) {
			currentMajor, generationObserved, generationConflict = major, r.ObservedAt, false
		} else if r.ObservedAt.Equal(generationObserved) && major != currentMajor {
			generationConflict = true
		}
	}
	latest := map[string]Record{}
	conflicted := map[string]bool{}
	for _, r := range records {
		if r.ClusterID != cluster || r.RepositoryID != repo || r.BackupType != typ || generationConflict || !durationEvidence(r, asOf) {
			continue
		}
		major, ok := generationEvidence(r, asOf)
		if !ok || major != currentMajor {
			continue
		}
		old, ok := latest[r.BackupID]
		if !ok || r.ObservedAt.After(old.ObservedAt) {
			latest[r.BackupID] = r
			delete(conflicted, r.BackupID)
		} else if r.ObservedAt.Equal(old.ObservedAt) && !sameDurationObservation(old, r) {
			conflicted[r.BackupID] = true
		}
	}
	xs := make([]Record, 0, len(latest))
	for id, r := range latest {
		if conflicted[id] {
			continue
		}
		if r.ErrorValue == nil || *r.ErrorValue || r.Warning != "" || r.CompletedAt.After(r.ObservedAt) {
			continue
		}
		xs = append(xs, r)
	}
	// Order ties too: xs comes from a map, and the last element decides
	// last_successful, ewma and freshness. The longest of the tied is last.
	sort.Slice(xs, func(i, j int) bool {
		a, b := xs[i], xs[j]
		switch {
		case !a.CompletedAt.Equal(*b.CompletedAt):
			return a.CompletedAt.Before(*b.CompletedAt)
		case a.Duration != b.Duration:
			return a.Duration < b.Duration
		case !a.ObservedAt.Equal(b.ObservedAt):
			return a.ObservedAt.Before(b.ObservedAt)
		}
		return a.BackupID < b.BackupID
	})
	if len(xs) == 0 {
		if fallback <= 0 {
			fallback = time.Hour
		}
		return Estimate{Duration: fallback, PlanningDuration: fallback, ReservedDuration: fallback, Method: Fallback, Quality: "none", FallbackReason: "no qualifying observed completed backup durations"}
	}
	vals := make([]time.Duration, len(xs))
	last := time.Duration(0)
	fresh := time.Duration(0)
	for i, r := range xs {
		vals[i] = r.Duration
		if r.Duration > last {
			last = r.Duration
		}
	}
	fresh = asOf.Sub(xs[len(xs)-1].ObservedAt)
	if fresh < 0 {
		fresh = 0
	}
	q75, q80, q90, q95 := durationQuantile(vals, .75), durationQuantile(vals, .80), durationQuantile(vals, .90), durationQuantile(vals, .95)
	var d time.Duration
	switch method {
	case LastSuccessful:
		d = xs[len(xs)-1].Duration
	case RollingMedian:
		d = durationQuantile(vals, .5)
	case P75:
		d = q75
	case P80:
		d = q80
	case P90:
		d = q90
	case P95:
		d = q95
	case Adaptive:
		// Percentiles describe observed samples; they are not guarantees. With
		// fewer than five observations, reserve the largest sample (or fallback)
		// and expose low confidence instead of extrapolating a percentile.
		if len(xs) < 5 {
			method = Fallback
			d = last
			if fallback > d {
				d = fallback
			}
		} else {
			d = q90
		}
	case EWMA:
		d = ewma(vals)
	case SizeAdjusted:
		if len(xs) < 5 || targetSize <= 0 {
			method = Fallback
			d = 0
		} else {
			rates := []float64{}
			for _, r := range xs {
				if r.SizeBytes > 0 {
					rates = append(rates, float64(r.Duration)/float64(r.SizeBytes))
				}
			}
			if len(rates) < 5 {
				method = Fallback
				d = 0
			} else {
				sort.Float64s(rates)
				d = time.Duration(rates[(len(rates)-1)/2] * float64(targetSize))
			}
		}
	default:
		method = P90
		d = q90
	}
	if d <= 0 {
		reason := "insufficient size observations for size-adjusted estimate"
		if fallback <= 0 {
			fallback = last
		}
		d = fallback
		method = Fallback
		reserve := maxDuration(d, last)
		return Estimate{Duration: d, PlanningDuration: reserve, ReservedDuration: reserve, SafetyMargin: reserve - d, Confidence: 0, Method: method, Observations: len(xs), Freshness: fresh, Quality: "low", FallbackReason: reason, P75: q75, P80: q80, P90: q90, P95: q95}
	}
	planning := d
	if method == Adaptive && len(xs) >= 5 {
		// Add a sample-count and variability margin. It is a deterministic
		// planning reserve, not a probabilistic completion guarantee.
		mean := 0.0
		for _, v := range vals {
			mean += float64(v)
		}
		mean /= float64(len(vals))
		variance := 0.0
		for _, v := range vals {
			delta := float64(v) - mean
			variance += delta * delta
		}
		cv := 0.0
		if mean > 0 {
			cv = math.Sqrt(variance/float64(len(vals))) / mean
		}
		marginPct := 0.10 + math.Min(.40, cv*.5) + math.Min(.20, 2/float64(len(xs)))
		planning = time.Duration(float64(d) * (1 + marginPct))
	}
	quality := "low"
	if len(xs) >= 5 && fresh <= 90*24*time.Hour {
		quality = "moderate"
	}
	if len(xs) >= 12 && fresh <= 30*24*time.Hour {
		quality = "high"
	}
	confidence := math.Min(1, float64(len(xs))/20)
	if quality == "low" {
		confidence *= .5
	}
	margin := planning - d
	return Estimate{Duration: d, PlanningDuration: planning, ReservedDuration: planning, SafetyMargin: margin, Confidence: confidence, Method: method, Observations: len(xs), Freshness: fresh, Quality: quality, P75: q75, P80: q80, P90: q90, P95: q95}
}

func sameDurationObservation(a, b Record) bool {
	if a.Duration != b.Duration || a.SizeBytes != b.SizeBytes || (a.CompletedAt == nil) != (b.CompletedAt == nil) {
		return false
	}
	return a.CompletedAt == nil || a.CompletedAt.Equal(*b.CompletedAt)
}

func postgresMajor(version string) (int, bool) {
	major := version
	if head, _, found := strings.Cut(version, "."); found {
		major = head
	}
	n, err := strconv.Atoi(strings.TrimSpace(major))
	return n, err == nil && n > 0
}

func durationQuantile(v []time.Duration, q float64) time.Duration {
	if len(v) == 0 {
		return 0
	}
	x := append([]time.Duration(nil), v...)
	sort.Slice(x, func(i, j int) bool { return x[i] < x[j] })
	i := int(math.Ceil(q*float64(len(x)))) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(x) {
		i = len(x) - 1
	}
	return x[i]
}
func ewma(v []time.Duration) time.Duration {
	if len(v) == 0 {
		return 0
	}
	x := float64(v[0])
	for _, d := range v[1:] {
		x = .3*float64(d) + .7*x
	}
	return time.Duration(x)
}
func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

type Accuracy struct {
	Predictions          int           `json:"predictions"`
	MAE                  time.Duration `json:"mae_ns"`
	MedianAbsoluteError  time.Duration `json:"median_absolute_error_ns"`
	SignedError          time.Duration `json:"signed_error_ns"`
	P90Coverage          float64       `json:"p90_coverage"`
	DeadlineConsequences int           `json:"deadline_consequences"`
}

// WalkForward uses only earlier completed observations for every prediction.
func WalkForward(records []Record, cluster, repo, typ string, minHistory int, deadlineSlack time.Duration) Accuracy {
	first := map[string]Record{}
	for _, r := range records {
		if r.ClusterID != cluster || r.RepositoryID != repo || r.BackupType != typ || r.ErrorValue == nil || *r.ErrorValue || r.Warning != "" || r.SystemID == "" || r.PGVersion == "" || r.Duration <= 0 || r.CompletedAt == nil || r.StartedAt == nil || r.ObservedAt.Before(*r.CompletedAt) {
			continue
		}
		old, ok := first[r.BackupID]
		if !ok || r.ObservedAt.Before(old.ObservedAt) {
			first[r.BackupID] = r
		}
	}
	xs := []Record{}
	for _, r := range first {
		xs = append(xs, r)
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i].ObservedAt.Before(xs[j].ObservedAt) })
	abs := []time.Duration{}
	signed := time.Duration(0)
	covered := 0
	missed := 0
	for i := minHistory; i < len(xs); i++ {
		train := make([]time.Duration, 0, i)
		for k := 0; k < i; k++ {
			if xs[k].ObservedAt.Before(xs[i].ObservedAt) && xs[k].CompletedAt.Before(xs[i].ObservedAt) {
				train = append(train, xs[k].Duration)
			}
		}
		if len(train) < minHistory {
			continue
		}
		estimate := durationQuantile(train, .5)
		p90 := durationQuantile(train, .9)
		actual := xs[i].Duration
		err := estimate - actual
		if err < 0 {
			err = -err
		}
		abs = append(abs, err)
		signed += estimate - actual
		if actual <= p90 {
			covered++
		}
		if estimate > deadlineSlack || actual > deadlineSlack {
			if actual > deadlineSlack && estimate <= deadlineSlack {
				missed++
			}
		}
	}
	if len(abs) == 0 {
		return Accuracy{}
	}
	sort.Slice(abs, func(i, j int) bool { return abs[i] < abs[j] })
	sum := time.Duration(0)
	for _, x := range abs {
		sum += x
	}
	return Accuracy{Predictions: len(abs), MAE: sum / time.Duration(len(abs)), MedianAbsoluteError: durationQuantile(abs, .5), SignedError: signed / time.Duration(len(abs)), P90Coverage: float64(covered) / float64(len(abs)), DeadlineConsequences: missed}
}
