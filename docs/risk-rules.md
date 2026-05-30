# Risk rules

Every rule the risk analyzer applies, its severity, and its rationale.

Rules are evaluated in order. A single field change can trigger multiple rules (e.g. an image change to `:latest` fires both `image-changed` and `image-tag-latest`).

---

## `resource-deleted` — HIGH

**Trigger:** A resource present in the before manifest is absent in the after manifest.

**Rationale:** Deleting a running resource is almost always disruptive. A removed Deployment takes down all its pods immediately. A removed Service drops traffic routing. This is rarely accidental in a diff that only intended to update a field — flag it every time and let the operator confirm it's intentional.

**Edge cases:** Resources that are intentionally being retired still trigger this rule. That's correct behavior — the flag is informational, not a blocker.

---

## `replica-decreased` — HIGH

**Trigger:** `spec.replicas` decreases from before to after.

**Rationale:** Fewer replicas means reduced capacity and potentially violated availability requirements. Dropping from 3 to 1 eliminates redundancy entirely. Dropping from 1 to 0 effectively takes the workload offline. This is one of the most common causes of production incidents during deploys.

**Edge cases:** Increasing replicas is not flagged. Changing replicas on a resource that is also being deleted is covered by `resource-deleted` instead.

---

## `image-unpinned` — HIGH

**Trigger:** An image in the after manifest is not reproducible — it uses the `:latest` tag, or has no tag at all (bare `nginx` resolves to `nginx:latest`).

**Rationale:** A non-reproducible image reference means two deploys can pull different binaries. You cannot roll back reliably because the tag is mutable. The emitted message distinguishes the two cases: `uses the :latest tag` vs `has no tag (resolves to :latest)`.

**Edge cases:** Images referenced by digest (`image@sha256:...`) are not flagged — a digest is content-addressed and immutable by definition. This rule fires on both new and changed images; even if the image was already unpinned before, it remains a risk worth surfacing.

---

## `image-changed` — MEDIUM

**Trigger:** An image field changes between before and after.

**Rationale:** Image changes are the most common source of production incidents. A new image may introduce a broken binary, a missing dependency, a changed default configuration, or a regression. Medium rather than high because image changes are also the most routine part of a deploy — the intent is to surface the change prominently, not to treat every deploy as dangerous.

**Edge cases:** If the image also triggers `image-unpinned`, both flags are emitted. The operator sees both: that the image changed, and that it changed to a non-reproducible reference.

---

## `env-var-removed` — HIGH

**Trigger:** An environment variable present in a container's `env` list in the before manifest is absent in the after manifest.

**Rationale:** A missing environment variable typically causes an immediate runtime crash if the application requires it. Unlike most field changes, there is rarely a safe reason to remove an env var without also updating the application code — and application code changes don't show up in a manifest diff. This is flagged HIGH because the failure mode is usually immediate and total.

**Edge cases:** Env vars removed from a container that is itself being removed are not flagged separately — `resource-deleted` covers that case. Renaming a variable (removing one, adding another with a different name) fires this rule on the removal.

---

## `resource-limits-changed` — MEDIUM

**Trigger:** Any field under `.resources.limits` or `.resources.requests` changes.

**Rationale:** CPU limits that are too low cause throttling under load. Memory limits that are too low cause OOM kills. Raising limits unexpectedly can starve other workloads on the same node. Changes in either direction carry risk. Medium because these changes are often intentional tuning, but they need to be visible.

**Edge cases:** Removing limits entirely (setting a container to unbounded) is covered by this rule when the field transitions from a value to nil. That case could be argued as HIGH — this may be revisited in a later version.

---

## `probe-removed` — HIGH

**Trigger:** A `livenessProbe`, `readinessProbe`, or `startupProbe` field is removed from a container.

**Rationale:** Health probes are how Kubernetes detects that a pod is unhealthy and needs to be restarted or taken out of rotation. Removing a liveness probe means a deadlocked process will never be restarted. Removing a readiness probe means a pod that isn't ready to serve traffic will still receive it. These failures are often silent — the pod stays Running but serves errors or hangs indefinitely.

**Edge cases:** Modifying a probe (changing its path or thresholds) is not flagged by this rule — that falls under normal field modification. Only removal is flagged here.

---

## `strategy-type-changed` — HIGH

**Trigger:** `spec.strategy.type` changes on a Deployment (e.g. from `RollingUpdate` to `Recreate`).

**Rationale:** `Recreate` terminates all existing pods before starting new ones, causing a hard downtime window. `RollingUpdate` is the default for a reason — it maintains availability during deploys. Switching away from it is almost always unintentional in a manifest diff and should be surfaced loudly.

**Edge cases:** Changing from `Recreate` to `RollingUpdate` is not flagged — that's a safety improvement. Only changes that move toward a more disruptive strategy are flagged.

---

## `volume-mount-removed` — HIGH

**Trigger:** A volume mount present in a container's `volumeMounts` list in the before manifest is absent in the after manifest.

**Rationale:** An application that expects a file or directory at a specific path will crash immediately if the mount is gone. The failure mode is the same as `env-var-removed` — silent in the diff, immediate in production. Config files, secrets, and persistent data all commonly arrive via volume mounts.

**Edge cases:** Volume mounts removed from a container that is itself being removed are not flagged separately — `resource-deleted` covers that case. Changing a mount path (removing one entry, adding another) fires this rule on the removal.

---

## `termination-grace-period-decreased` — MEDIUM

**Trigger:** `spec.template.spec.terminationGracePeriodSeconds` decreases from before to after.

**Rationale:** The termination grace period is how long Kubernetes waits for a pod to shut down cleanly before sending SIGKILL. Decreasing it gives the application less time to finish in-flight requests, flush buffers, or release locks. At low values (under 10 seconds), this frequently causes dropped requests or data loss on deploys.

**Edge cases:** Increasing the grace period is not flagged. Removing the field entirely (reverting to the Kubernetes default of 30 seconds) is only flagged if the before value was above 30.
