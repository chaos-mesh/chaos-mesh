# Records pipeline step

The records step owns the Go field `.Status.Experiment.Records`, serialized as `.status.experiment.containerRecords`. It selects targets, drives each target toward the desired phase, and persists per-target progress.

## Target selection

Selection runs only while the records field is `nil`:

1. Iterate over the named selector specs returned by the chaos object.
2. Resolve targets through the shared selector.
3. Create one record per target with its ID, selector key, and initial phase `Not Injected`.
4. Persist the records with the rest of the reconciliation result.

A nil records field means selection has not completed. The current implementation does not dynamically reselect replacements when selected pods, containers, machines, or volumes disappear.

Each selector must return at least one target. Selection errors or an empty result are recorded as failures, but the current implementation returns without an explicit requeue. Selection can run again on a watched event or a requeue requested by an earlier pipeline step, such as the experiment duration deadline.

## Phase transitions

For every record, the reconciler compares `record.Phase` with `DesiredPhase` to choose `ChaosImpl.Apply` or `ChaosImpl.Recover`. The desired phases are:

- `Run` drives the record toward `Injected`;
- `Stop` drives the record toward `Not Injected`.

Implementations may return intermediate phases prefixed by `Not Injected` or `Injected`. While `DesiredPhase` is `Run`, the records controller finishes any in-progress `Injected/*` recovery before calling `Apply` again. While `DesiredPhase` is `Stop`, any phase other than `Not Injected` calls `Recover` directly so an unconfirmed injection can be withdrawn without waiting for `Apply` to succeed.

A chaos implementation should operate on one selected record. It must not select targets, iterate over the full target set, or persist the common records field; those responsibilities belong here.

## Persisted state

When state changes, the step persists:

- the record phase;
- successful injection and recovery counters;
- bounded per-record success/failure events, using `MAX_EVENTS`. A value of zero or less disables this history; and
- implementation-specific custom status when the chaos type exposes it.

Writes re-fetch the latest object inside `retry.RetryOnConflict` and persist results only for the original object UID. Failed apply/recover calls and failed writes still return the legacy `Requeue: true` result (see [controllers/README.md](../../README.md#error-and-requeue-semantics)).

## Selector and implementation design

Selectors must support targets beyond pods, including containers, volumes, physical machines, and cloud instances. A chaos type can expose multiple named selectors, as NetworkChaos does; `SelectorKey` records which selector produced each target.

Keep `ChaosImpl.Apply` and `ChaosImpl.Recover` small, idempotent where possible, and focused on the target identified by the supplied record index.

Focused validation:

```bash
go test ./controllers/common/...
go test ./controllers/chaosimpl/podchaos/...
```
