package risk

import (
	"fmt"
	"strings"

	"github.com/am-miracle/kdiff/internal/diff"
)

type Severity string

const (
	High   Severity = "HIGH"
	Medium Severity = "MEDIUM"
)

// RiskFlag is the output of a rule: what fired, how bad, and where.
type RiskFlag struct {
	Severity Severity
	Rule     string
	Message  string
	Path     string
}

type rule func(diff.Change) []RiskFlag

var rules = []rule{
	ruleResourceDeleted,
	ruleReplicaDecreased,
	ruleImageUnpinned,
	ruleImageChanged,
	ruleEnvVarRemoved,
	ruleResourceLimitsChanged,
	ruleProbeRemoved,
	ruleStrategyTypeChanged,
	ruleVolumeMountRemoved,
	ruleTerminationGracePeriodDecreased,
}

// analyze runs every rule against every change and returns all flags found.
func Analyze(changes []diff.Change) []RiskFlag {
	var flags []RiskFlag
	for _, c := range changes {
		for _, r := range rules {
			flags = append(flags, r(c)...)
		}
	}
	return flags
}

func ruleResourceDeleted(c diff.Change) []RiskFlag {
	if c.Type != diff.Removed {
		return nil
	}
	return []RiskFlag{{
		Severity: High,
		Rule:     "resource-deleted",
		Message:  fmt.Sprintf("%s %q was removed", c.Kind, c.Name),
	}}
}

func ruleReplicaDecreased(c diff.Change) []RiskFlag {
	if c.Type != diff.Modified {
		return nil
	}
	for _, f := range c.Fields {
		if !f.Path.Equals("spec", "replicas") {
			continue
		}
		before, bOK := toInt64(f.Before)
		after, aOK := toInt64(f.After)
		if bOK && aOK && after < before {
			return []RiskFlag{{
				Severity: High,
				Rule:     "replica-decreased",
				Message:  fmt.Sprintf("replicas decreased from %d to %d", before, after),
				Path:     f.Path.String(),
			}}
		}
	}
	return nil
}

func ruleImageUnpinned(c diff.Change) []RiskFlag {
	// A deleted resource has no "after" image to evaluate.
	if c.Type == diff.Removed {
		return nil
	}
	var flags []RiskFlag
	for _, f := range c.Fields {
		if f.Path.Last().Value != "image" {
			continue
		}
		img, ok := f.After.(string)
		if !ok {
			continue
		}
		if reason := unpinnedReason(img); reason != "" {
			flags = append(flags, RiskFlag{
				Severity: High,
				Rule:     "image-unpinned",
				Message:  fmt.Sprintf("image %q %s", img, reason),
				Path:     f.Path.String(),
			})
		}
	}
	return flags
}

func ruleImageChanged(c diff.Change) []RiskFlag {
	if c.Type != diff.Modified {
		return nil
	}
	var flags []RiskFlag
	for _, f := range c.Fields {
		if f.Path.Last().Value != "image" {
			continue
		}
		before, bOK := f.Before.(string)
		after, aOK := f.After.(string)
		if !bOK || !aOK || before == after {
			continue
		}
		flags = append(flags, RiskFlag{
			Severity: Medium,
			Rule:     "image-changed",
			Message:  fmt.Sprintf("image changed: %s → %s", before, after),
			Path:     f.Path.String(),
		})
	}
	return flags
}

func ruleEnvVarRemoved(c diff.Change) []RiskFlag {
	if c.Type != diff.Modified {
		return nil
	}
	var flags []RiskFlag
	for _, f := range c.Fields {
		if f.After != nil {
			continue
		}
		if f.Path.Last().Value == "env" {
			flags = append(flags, RiskFlag{
				Severity: High,
				Rule:     "env-var-removed",
				Message:  "all environment variables removed",
				Path:     f.Path.String(),
			})
			continue
		}
		if f.Path.ParentValue() != "env" {
			continue
		}
		flags = append(flags, RiskFlag{
			Severity: High,
			Rule:     "env-var-removed",
			Message:  fmt.Sprintf("environment variable removed: %s", f.Path.Last().Value),
			Path:     f.Path.String(),
		})
	}
	return flags
}

func ruleResourceLimitsChanged(c diff.Change) []RiskFlag {
	if c.Type != diff.Modified {
		return nil
	}
	var flags []RiskFlag
	for _, f := range c.Fields {
		if !f.Path.ContainsSequence("resources", "limits") && !f.Path.ContainsSequence("resources", "requests") {
			continue
		}
		flags = append(flags, RiskFlag{
			Severity: Medium,
			Rule:     "resource-limits-changed",
			Message:  fmt.Sprintf("resource constraint changed at %s: %v → %v", f.Path, f.Before, f.After),
			Path:     f.Path.String(),
		})
	}
	return flags
}

func ruleProbeRemoved(c diff.Change) []RiskFlag {
	if c.Type != diff.Modified {
		return nil
	}
	var flags []RiskFlag
	for _, f := range c.Fields {
		if !isProbeSegment(f.Path.Last().Value) || f.After != nil {
			continue
		}
		flags = append(flags, RiskFlag{
			Severity: High,
			Rule:     "probe-removed",
			Message:  fmt.Sprintf("health probe removed: %s", f.Path),
			Path:     f.Path.String(),
		})
	}
	return flags
}

func ruleStrategyTypeChanged(c diff.Change) []RiskFlag {
	if c.Type != diff.Modified {
		return nil
	}
	for _, f := range c.Fields {
		if !f.Path.Equals("spec", "strategy", "type") {
			continue
		}
		before, beforeOK := f.Before.(string)
		after, afterOK := f.After.(string)
		// If either value is not a string the field is malformed; skip rather
		// than comparing empty strings that could produce a false positive.
		if !beforeOK || !afterOK {
			continue
		}
		// Only flag moves toward a more disruptive strategy. RollingUpdate →
		// Recreate causes a downtime window; the reverse is a safety improvement.
		if after == "Recreate" && before != "Recreate" {
			return []RiskFlag{{
				Severity: High,
				Rule:     "strategy-type-changed",
				Message:  fmt.Sprintf("deploy strategy changed %q → %q: Recreate terminates all pods before starting new ones", before, after),
				Path:     f.Path.String(),
			}}
		}
	}
	return nil
}

func ruleVolumeMountRemoved(c diff.Change) []RiskFlag {
	if c.Type != diff.Modified {
		return nil
	}
	var flags []RiskFlag
	for _, f := range c.Fields {
		isWholeListRemoval := f.Path.Last().Value == "volumeMounts"
		isNamedItemRemoval := f.Path.ParentValue() == "volumeMounts"
		if (!isWholeListRemoval && !isNamedItemRemoval) || f.After != nil {
			continue
		}
		label := f.Path.Last().Value
		if isWholeListRemoval {
			label = "all mounts"
		}
		flags = append(flags, RiskFlag{
			Severity: High,
			Rule:     "volume-mount-removed",
			Message:  fmt.Sprintf("volume mount removed: %s", label),
			Path:     f.Path.String(),
		})
	}
	return flags
}

func ruleTerminationGracePeriodDecreased(c diff.Change) []RiskFlag {
	if c.Type != diff.Modified {
		return nil
	}
	for _, f := range c.Fields {
		if !f.Path.Equals("spec", "template", "spec", "terminationGracePeriodSeconds") {
			continue
		}
		// removing the field reverts to the Kubernetes default of 30s. Only flag
		// this if the before value exceeded 30 — reverting from 60 to 30 is a
		// decrease, but reverting from 10 to 30 is actually an increase.
		if f.After == nil {
			before, ok := toInt64(f.Before)
			if ok && before > 30 {
				return []RiskFlag{{
					Severity: Medium,
					Rule:     "termination-grace-period-decreased",
					Message:  fmt.Sprintf("terminationGracePeriodSeconds removed (was %d, Kubernetes default is 30)", before),
					Path:     f.Path.String(),
				}}
			}
			return nil
		}
		before, bOK := toInt64(f.Before)
		after, aOK := toInt64(f.After)
		if bOK && aOK && after < before {
			return []RiskFlag{{
				Severity: Medium,
				Rule:     "termination-grace-period-decreased",
				Message:  fmt.Sprintf("terminationGracePeriodSeconds decreased from %d to %d", before, after),
				Path:     f.Path.String(),
			}}
		}
	}
	return nil
}

// unpinnedReason returns a non-empty human-readable reason if the image
// reference is not reproducible, or "" if it is pinned.
// Digest references (image@sha256:...) are always considered pinned.
func unpinnedReason(image string) string {
	if strings.Contains(image, "@") {
		return ""
	}
	i := strings.LastIndex(image, ":")
	if i == -1 || strings.Contains(image[i:], "/") {
		return "has no tag (resolves to :latest)"
	}
	if image[i+1:] == "latest" {
		return "uses the :latest tag"
	}
	return ""
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		return int64(n), true
	}
	return 0, false
}

func isProbeSegment(s string) bool {
	return s == "livenessProbe" || s == "readinessProbe" || s == "startupProbe"
}
