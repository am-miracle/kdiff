package risk

import (
	"testing"

	"github.com/am-miracle/kdiff/internal/diff"
)

// modified returns a Modified Change with the given fields. Most rules only
// fire on Modified changes, so this keeps individual tests terse.
func modified(fields ...diff.FieldChange) diff.Change {
	return diff.Change{Kind: "Deployment", Namespace: "default", Name: "api", Type: diff.Modified, Fields: fields}
}

func field(path string, before, after any) diff.FieldChange {
	return diff.FieldChange{Path: diff.ParsePath(path), Before: before, After: after}
}

// resource-deleted

func TestResourceDeleted(t *testing.T) {
	c := diff.Change{Kind: "Deployment", Name: "api", Type: diff.Removed}
	flags := ruleResourceDeleted(c)
	if len(flags) != 1 || flags[0].Severity != High || flags[0].Rule != "resource-deleted" {
		t.Fatalf("expected one HIGH resource-deleted flag, got %v", flags)
	}
}

func TestResourceDeleted_NotFiredForModified(t *testing.T) {
	if flags := ruleResourceDeleted(modified()); len(flags) != 0 {
		t.Fatalf("expected no flags for Modified change, got %v", flags)
	}
}

// replica-decreased

func TestReplicaDecreased(t *testing.T) {
	flags := ruleReplicaDecreased(modified(field("spec.replicas", 3, 1)))
	if len(flags) != 1 || flags[0].Severity != High {
		t.Fatalf("expected one HIGH flag, got %v", flags)
	}
}

func TestReplicaDecreased_NotFiredWhenIncreasing(t *testing.T) {
	if flags := ruleReplicaDecreased(modified(field("spec.replicas", 1, 3))); len(flags) != 0 {
		t.Fatalf("expected no flags when replicas increase, got %v", flags)
	}
}

func TestReplicaDecreased_NotFiredWhenUnchanged(t *testing.T) {
	if flags := ruleReplicaDecreased(modified(field("spec.replicas", 3, 3))); len(flags) != 0 {
		t.Fatalf("expected no flags when replicas unchanged, got %v", flags)
	}
}

// image-unpinned

func TestImageUnpinned_ExplicitLatest(t *testing.T) {
	flags := ruleImageUnpinned(modified(field("spec.template.spec.containers.nginx.image", "nginx:1.25", "nginx:latest")))
	if len(flags) != 1 || flags[0].Rule != "image-unpinned" {
		t.Fatalf("expected image-unpinned flag, got %v", flags)
	}
}

func TestImageUnpinned_NoTag(t *testing.T) {
	flags := ruleImageUnpinned(modified(field("spec.template.spec.containers.nginx.image", "nginx:1.25", "nginx")))
	if len(flags) != 1 || flags[0].Rule != "image-unpinned" {
		t.Fatalf("expected image-unpinned flag for image with no tag, got %v", flags)
	}
}

func TestImageUnpinned_DigestIsSafe(t *testing.T) {
	img := "nginx@sha256:abc123"
	if flags := ruleImageUnpinned(modified(field("spec.template.spec.containers.nginx.image", "nginx:1.25", img))); len(flags) != 0 {
		t.Fatalf("expected no flags for digest-pinned image, got %v", flags)
	}
}

func TestImageUnpinned_PinnedTagIsSafe(t *testing.T) {
	if flags := ruleImageUnpinned(modified(field("spec.template.spec.containers.nginx.image", "nginx:1.24", "nginx:1.25"))); len(flags) != 0 {
		t.Fatalf("expected no flags for pinned tag, got %v", flags)
	}
}

func TestImageUnpinned_RegistryPort(t *testing.T) {
	// registry.example.com:5000/myimage has no tag — should be flagged.
	img := "registry.example.com:5000/myimage"
	flags := ruleImageUnpinned(modified(field("spec.template.spec.containers.app.image", "registry.example.com:5000/myimage:v1", img)))
	if len(flags) != 1 {
		t.Fatalf("expected flag for image with registry port and no tag, got %v", flags)
	}
}

// image-changed

func TestImageChanged(t *testing.T) {
	flags := ruleImageChanged(modified(field("spec.template.spec.containers.nginx.image", "nginx:1.24", "nginx:1.25")))
	if len(flags) != 1 || flags[0].Severity != Medium {
		t.Fatalf("expected one MEDIUM image-changed flag, got %v", flags)
	}
}

func TestImageChanged_NotFiredWhenSame(t *testing.T) {
	if flags := ruleImageChanged(modified(field("spec.template.spec.containers.nginx.image", "nginx:1.25", "nginx:1.25"))); len(flags) != 0 {
		t.Fatalf("expected no flags when image unchanged, got %v", flags)
	}
}

func TestImageChanged_NonStringDoesNotPanic(t *testing.T) {
	// image: [bad] in YAML parses as []any, not string. Comparing two non-comparable
	// interface{} values with != panics; the rule must skip them cleanly.
	c := modified(diff.FieldChange{
		Path:   diff.ParsePath("spec.template.spec.containers.api.image"),
		Before: []any{"bad"},
		After:  []any{"other"},
	})
	flags := ruleImageChanged(c)
	if len(flags) != 0 {
		t.Fatalf("expected no flags for non-string image values, got %v", flags)
	}
}

// env-var-removed

func TestEnvVarRemoved(t *testing.T) {
	flags := ruleEnvVarRemoved(modified(field("spec.template.spec.containers.api.env.DATABASE_URL", "postgres://...", nil)))
	if len(flags) != 1 || flags[0].Severity != High {
		t.Fatalf("expected one HIGH env-var-removed flag, got %v", flags)
	}
}

func TestEnvVarRemoved_NotFiredWhenChanged(t *testing.T) {
	// Changing a value is not a removal.
	flags := ruleEnvVarRemoved(modified(field("spec.template.spec.containers.api.env.DATABASE_URL", "postgres://old", "postgres://new")))
	if len(flags) != 0 {
		t.Fatalf("expected no flags when env var changed (not removed), got %v", flags)
	}
}

func TestEnvVarRemoved_WholeEnvKeyRemoved(t *testing.T) {
	flags := ruleEnvVarRemoved(modified(field("spec.template.spec.containers.api.env", []any{
		map[string]any{"name": "DATABASE_URL", "value": "postgres://db"},
	}, nil)))
	if len(flags) != 1 || flags[0].Severity != High || flags[0].Rule != "env-var-removed" {
		t.Fatalf("expected one HIGH env-var-removed flag when entire env key is removed, got %v", flags)
	}
	if flags[0].Message != "all environment variables removed" {
		t.Errorf("unexpected message: %q", flags[0].Message)
	}
}

// resource-limits-changed

func TestResourceLimitsChanged_Limits(t *testing.T) {
	flags := ruleResourceLimitsChanged(modified(field("spec.template.spec.containers.api.resources.limits.cpu", "500m", "250m")))
	if len(flags) != 1 || flags[0].Severity != Medium {
		t.Fatalf("expected one MEDIUM flag, got %v", flags)
	}
}

func TestResourceLimitsChanged_Requests(t *testing.T) {
	flags := ruleResourceLimitsChanged(modified(field("spec.template.spec.containers.api.resources.requests.memory", "256Mi", "512Mi")))
	if len(flags) != 1 {
		t.Fatalf("expected one flag for requests change, got %v", flags)
	}
}

func TestResourceLimitsChanged_NotFiredForOtherFields(t *testing.T) {
	if flags := ruleResourceLimitsChanged(modified(field("spec.replicas", 3, 1))); len(flags) != 0 {
		t.Fatalf("expected no flags for unrelated field, got %v", flags)
	}
}

// probe-removed

func TestProbeRemoved_Liveness(t *testing.T) {
	flags := ruleProbeRemoved(modified(field("spec.template.spec.containers.api.livenessProbe", map[string]any{}, nil)))
	if len(flags) != 1 || flags[0].Severity != High {
		t.Fatalf("expected one HIGH probe-removed flag, got %v", flags)
	}
}

func TestProbeRemoved_Readiness(t *testing.T) {
	flags := ruleProbeRemoved(modified(field("spec.template.spec.containers.api.readinessProbe", map[string]any{}, nil)))
	if len(flags) != 1 {
		t.Fatalf("expected one flag for readiness probe removal, got %v", flags)
	}
}

func TestProbeRemoved_NotFiredWhenModified(t *testing.T) {
	// Changing probe config (not removing it) should not fire.
	flags := ruleProbeRemoved(modified(field("spec.template.spec.containers.api.livenessProbe.periodSeconds", 10, 30)))
	if len(flags) != 0 {
		t.Fatalf("expected no flags when probe is modified (not removed), got %v", flags)
	}
}

func TestProbeRemoved_NotFiredForChildFieldRemoval(t *testing.T) {

	flags := ruleProbeRemoved(modified(field("spec.template.spec.containers.api.livenessProbe.httpGet.path", "/healthz", nil)))
	if len(flags) != 0 {
		t.Fatalf("expected no flags for child field removal inside a probe, got %v", flags)
	}
}

// strategy-type-changed

func TestStrategyTypeChanged_RollingToRecreate(t *testing.T) {
	flags := ruleStrategyTypeChanged(modified(field("spec.strategy.type", "RollingUpdate", "Recreate")))
	if len(flags) != 1 || flags[0].Severity != High {
		t.Fatalf("expected one HIGH strategy-type-changed flag, got %v", flags)
	}
}

func TestStrategyTypeChanged_NotFiredRecreateToRolling(t *testing.T) {
	// Moving toward RollingUpdate is a safety improvement, not a risk.
	if flags := ruleStrategyTypeChanged(modified(field("spec.strategy.type", "Recreate", "RollingUpdate"))); len(flags) != 0 {
		t.Fatalf("expected no flags when switching to RollingUpdate, got %v", flags)
	}
}

// volume-mount-removed

func TestVolumeMountRemoved(t *testing.T) {
	flags := ruleVolumeMountRemoved(modified(field("spec.template.spec.containers.api.volumeMounts./data", map[string]any{}, nil)))
	if len(flags) != 1 || flags[0].Severity != High {
		t.Fatalf("expected one HIGH volume-mount-removed flag, got %v", flags)
	}
}

func TestVolumeMountRemoved_NotFiredWhenAdded(t *testing.T) {
	if flags := ruleVolumeMountRemoved(modified(field("spec.template.spec.containers.api.volumeMounts./data", nil, map[string]any{}))); len(flags) != 0 {
		t.Fatalf("expected no flags when volume mount is added, got %v", flags)
	}
}

func TestVolumeMountRemoved_WholeListRemoved(t *testing.T) {
	flags := ruleVolumeMountRemoved(modified(field("spec.template.spec.containers.api.volumeMounts", []any{
		map[string]any{"name": "config", "mountPath": "/etc/api"},
	}, nil)))
	if len(flags) != 1 || flags[0].Severity != High {
		t.Fatalf("expected one HIGH flag when all volume mounts are removed, got %v", flags)
	}
}

// termination-grace-period-decreased

func TestTerminationGracePeriodDecreased(t *testing.T) {
	flags := ruleTerminationGracePeriodDecreased(modified(field("spec.template.spec.terminationGracePeriodSeconds", 60, 10)))
	if len(flags) != 1 || flags[0].Severity != Medium {
		t.Fatalf("expected one MEDIUM flag, got %v", flags)
	}
}

func TestTerminationGracePeriodDecreased_NotFiredWhenIncreasing(t *testing.T) {
	if flags := ruleTerminationGracePeriodDecreased(modified(field("spec.template.spec.terminationGracePeriodSeconds", 30, 60))); len(flags) != 0 {
		t.Fatalf("expected no flags when grace period increases, got %v", flags)
	}
}

func TestTerminationGracePeriodDecreased_RemovedAbove30(t *testing.T) {
	// Removing a value of 60 reverts to 30 — that is a decrease.
	flags := ruleTerminationGracePeriodDecreased(modified(field("spec.template.spec.terminationGracePeriodSeconds", 60, nil)))
	if len(flags) != 1 {
		t.Fatalf("expected one flag when removing a value above default, got %v", flags)
	}
}

func TestTerminationGracePeriodDecreased_RemovedBelow30(t *testing.T) {
	// Removing a value of 10 reverts to 30 — that is actually an increase.
	if flags := ruleTerminationGracePeriodDecreased(modified(field("spec.template.spec.terminationGracePeriodSeconds", 10, nil))); len(flags) != 0 {
		t.Fatalf("expected no flags when removing a value below default, got %v", flags)
	}
}

// isUnpinnedTag

func TestUnpinnedReason(t *testing.T) {
	cases := []struct {
		image    string
		wantSome bool // true = expect a non-empty reason
	}{
		{"nginx:latest", true},
		{"nginx", true},
		{"registry.example.com:5000/myimage", true},
		{"nginx:1.25", false},
		{"nginx@sha256:abc123", false},
		{"registry.example.com:5000/myimage:v1", false},
		{"registry.example.com:5000/myimage@sha256:abc", false},
	}
	for _, tc := range cases {
		reason := unpinnedReason(tc.image)
		got := reason != ""
		if got != tc.wantSome {
			t.Errorf("unpinnedReason(%q) = %q, wantSome=%v", tc.image, reason, tc.wantSome)
		}
	}
}
