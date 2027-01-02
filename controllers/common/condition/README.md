# Conditions pipeline step

The conditions step is the sole owner of `.status.conditions` for common chaos resources. It derives user-facing summary conditions from the pause annotation and the records currently persisted on the object; it does not select targets or perform injection/recovery.

## Derived conditions

Each reconciliation replaces the common condition set with these four condition types:

| Type | True when |
| --- | --- |
| `Selected` | `.status.experiment.containerRecords` is non-nil. |
| `AllInjected` | Records are non-nil and every record has phase `Injected`. |
| `AllRecovered` | Records are non-nil and every record has phase `Not Injected`. |
| `Paused` | `experiment.chaos-mesh.org/pause` is `"true"`. |

A non-nil empty record slice satisfies both “all” checks. In normal flow, target selection does not persist an empty slice, but tests and new selector behavior should preserve the intended distinction between nil and empty records.

The current implementation does not populate a reason for these common conditions.

## Pipeline timing

This step runs before the records step, so conditions reflect the records persisted at the start of the pipeline run. When records change later in the run, the status update triggers another reconciliation and conditions converge.

## Persistence

The reconciler compares conditions by type, status, and reason. When they differ, it re-fetches the object inside `retry.RetryOnConflict`, replaces `.status.conditions`, and updates the object.

Focused validation:

```bash
go test ./controllers/common/condition/...
go test ./controllers/common/...
```
