# Internal Design of Chaos Mesh Workflow

<!-- TOC -->

- [Internal Design of Chaos Mesh Workflow](#internal-design-of-chaos-mesh-workflow)
  - [Overview](#overview)
  - [Core Concepts](#core-concepts)
  - [Workflow Definitions](#workflow-definitions)
  - [Conditions in WorkflowNode](#conditions-in-workflownode)
  - [Workflow Reconcilers](#workflow-reconcilers)
    - [Workflow Entry Reconciler](#workflow-entry-reconciler)
    - [Deadline Reconciler](#deadline-reconciler)
    - [Serial and Parallel Node Reconcilers](#serial-and-parallel-node-reconcilers)
    - [Chaos, Task, and StatusCheck Reconcilers](#chaos-task-and-statuscheck-reconcilers)
    - [Abort Reconcilers](#abort-reconcilers)
    - [Child node watches](#child-node-watches)
    - [Task and Downward API](#task-and-downward-api)
  - [Performance goals](#performance-goals)
  - [Design notes](#design-notes)

<!-- /TOC -->

## Overview

This document describes the internal design of Chaos Mesh Workflow (implemented under `pkg/workflow/controllers/`).

An instance of Chaos Mesh Workflow is structured as a tree:

- each action is described by a node;
- a root node represents the entry point;
- composite nodes (`Serial`, `Parallel`, `Task`) spawn child nodes;
- `Serial` and `Parallel` nodes control sequential or concurrent execution of children;
- `Task` nodes run a Pod and select conditional branches based on its output.

## Core Concepts

- **Workflow**: a resource that defines the orchestration of chaos experiments, status checks, and tasks.
- **Template**: a step definition inside a `Workflow` (for example, creating a chaos experiment, suspending for a duration, running a `StatusCheck` or `Task`, or grouping children as `Serial` or `Parallel`).
- **Node (`WorkflowNode`)**: a running or completed step instantiated from a `Template`.
- **Scheduling**: recurring workflow runs are handled by the `Schedule` CRD with a `Workflow` template rather than a separate `CronWorkflow` CRD.

## Workflow Definitions

Chaos Mesh defines two Kubernetes CRDs: `Workflow` and `WorkflowNode`. `Workflow.spec` stores the templates and `entry`; `Workflow.status` tracks the entry node and overall conditions. Each `WorkflowNode` represents a running or finished instance of a template.

`WorkflowNode` resources form a tree linked by `OwnerReference`s rooted at the `Workflow`, so deleting a `Workflow` cascades deletion to its `WorkflowNode`s via Kubernetes garbage collection.

## Conditions in WorkflowNode

Conditions reflect the current observed state of a `WorkflowNode`:

- `Accomplished`: the node finished its work (for example, all children of a `Serial` or `Parallel` node completed, or a `Task`/`StatusCheck` completed).
- `DeadlineExceed`: the node's `deadline` elapsed.
- `Aborted`: the node was aborted directly or via its parent `Workflow`.
- `ChaosInjected`: set on chaos nodes once the underlying chaos CR has been created.

A node is considered finished when `Accomplished`, `DeadlineExceed`, or `Aborted` is true.

## Workflow Reconcilers

Reconcilers are registered by `pkg/workflow/controllers/bootstrap.go` and follow the standard Kubernetes level-based pattern, operating primarily on `WorkflowNode` objects.

### Workflow Entry Reconciler

Watches `Workflow` (and its owned `WorkflowNode`s), creates the entry `WorkflowNode` referenced by `spec.entry`, and updates `Workflow.status`.

### Deadline Reconciler

Sets `DeadlineExceed` on a `WorkflowNode` when its deadline expires.

### Serial and Parallel Node Reconcilers

List owned child `WorkflowNode` objects and update `status.activeChildren` and `status.finishedChildren`.

- `SerialNodeReconciler` creates the next child when no child is active and sets `Accomplished` once all children finish.
- `ParallelNodeReconciler` creates all children concurrently and sets `Accomplished` once all children finish.
- Neither reconciler advances new children after a child or parent `Workflow` aborts.

### Chaos, Task, and StatusCheck Reconcilers

- `ChaosNodeReconciler` creates and cleans up the target chaos CR for chaos template nodes and tracks `ChaosInjected`.
- `TaskReconciler` creates and watches the task `Pod`, evaluates its conditional branches, and spawns the selected child nodes.
- `StatusCheckReconciler` creates and watches the `StatusCheck` resource and advances or aborts according to its result.

### Abort Reconcilers

`AbortWorkflowReconciler` and `AbortNodeReconciler` propagate abort requests between a `Workflow` and its `WorkflowNode`s.

### Child node watches

Parent controllers (`Serial`, `Parallel`, `Task`, `StatusCheck`) watch their owned child `WorkflowNode`s and compute their own child status directly. There is no separate Accomplish Watcher controller.

### Task and Downward API

The originally proposed Task Downward API (mounting a `Workflow` JSON snapshot at `/var/run/chaos-mesh/workflow.json` via a generated ConfigMap) is not implemented. Task pods receive only the volumes configured in `task.volumes`.

## Performance goals

Target scale for workflow orchestration (excluding chaos experiment execution overhead):

- `<= 100` concurrent workflows
- `<= 100` templates per workflow
- scheduling the next node within 1 second

## Design notes

- **DAG support**: not supported; tree composition (`Serial`, `Parallel`, `Task`) covers the target use cases.
- **Standalone workflow binary**: workflow controllers run inside `chaos-controller-manager` rather than a separate binary.
- **Standalone `WorkflowNode` CRD**: kept as a separate CRD to simplify declarative per-step state management and owner-reference garbage collection.
