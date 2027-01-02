# Command entry points

The `cmd/` directory contains executable entry points and repository development tools. Each child directory builds one command. Most application behavior should live in reusable packages under `controllers/`, `pkg/`, or `api/`; packages under `cmd/` should mainly parse configuration, assemble dependencies, manage process lifecycle, and delegate to those packages.

## Directory guide

| Directory | Purpose | Primary build path |
| --- | --- | --- |
| `chaos-controller-manager/` | Starts the Kubernetes controller manager, admission webhooks, metrics, and controller modules through Uber Fx. | `make local/chaos-controller-manager` or `make image-chaos-mesh` |
| `chaos-daemon/` | Starts the privileged per-node gRPC/HTTP daemon that performs fault injection. | `make images/chaos-daemon/bin/chaos-daemon` or `make image-chaos-daemon` |
| `chaos-daemon-helper/` | Builds `cdh`, a small Cobra command executed by Chaos Daemon inside another namespace or cgroup. | `make images/chaos-daemon/bin/cdh`; included in `make image-chaos-daemon` |
| `chaos-dashboard/` | Starts the dashboard API server, persistence layer, collectors, and TTL controllers through Uber Fx. Its `main.go` also contains the root Swagger annotations. | `make local/chaos-dashboard` or `make image-chaos-dashboard` |
| `watchmaker/` | Builds a Linux-specific helper for process time skew. The Darwin entry point only reports that the platform is unsupported. | `make watchmaker` |
| `chaos-builder/` | Scans markers on `api/v1alpha1` types and generates API helpers, tests, workflow/schedule registration, and a frontend type map. | `make chaos-build`; normally invoked through `make generate` |
| `generate-makefile/` | Generates the three root Makefiles for local binaries, product binaries, and container images from checked-in recipe definitions. | `make generate-makefile` |

The binaries shipped in product images are `chaos-controller-manager`, `chaos-daemon`, `cdh`, and `chaos-dashboard`. `watchmaker` is a specialized runtime helper. `chaos-builder` and `generate-makefile` are repository development tools and are not deployed as Chaos Mesh services.

## Keep entry points small

An entry point should contain only the code that is specific to starting and stopping the process:

- command-line flag or environment configuration parsing;
- logger, metrics, and dependency-injection setup;
- construction of the top-level server, manager, or application;
- signal handling, startup, and graceful shutdown;
- version reporting and process exit behavior.

Put controllers, API handlers, daemon operations, storage logic, and other testable behavior in an importable package. This keeps the implementation reusable and allows tests to exercise it without starting a real process. Existing entry points delegate to these main packages:

- controller wiring and reconciler modules: `cmd/chaos-controller-manager/provider/` and `controllers/`;
- daemon server and helper commands: `pkg/chaosdaemon/`;
- dashboard configuration and services: `pkg/config/` and `pkg/dashboard/`;
- time manipulation: `pkg/time/`.

Do not import one `package main` from another package. Move shared code into an appropriately scoped library package instead.

## Configuration and dependency wiring

Avoid duplicating configuration definitions in an entry point. Use the existing source of truth for each component:

- Controller Manager environment configuration is defined in `pkg/config/controller.go`, loaded through `controllers/config/`, and consumed by the Fx modules in `cmd/chaos-controller-manager/provider/` and `controllers/`.
- Chaos Daemon command-line flags populate `pkg/chaosdaemon.Config` in `cmd/chaos-daemon/main.go`; server behavior belongs in `pkg/chaosdaemon/`.
- Dashboard environment configuration is defined in `pkg/config/dashboard.go`; API, storage, collector, and TTL behavior belongs under `pkg/dashboard/`.
- `cdh` subcommands are defined under `pkg/chaosdaemon/helper/` and registered by `cmd/chaos-daemon-helper/main.go`.

When adding configuration, update the owning config type, its tests, deployment manifests or Helm values, and documentation together. Preserve the existing Fx module boundaries for Controller Manager and Dashboard instead of constructing their internal dependencies directly in `main.go`.

## Developing an existing command

1. Put behavior changes and focused unit tests in the owning library package; keep tests under `cmd/` for entry-point wiring or generator behavior.
2. Build the affected binary through its supported Make target:

```bash
go test ./cmd/chaos-controller-manager/provider/...
go test ./pkg/chaosdaemon/...
go test ./pkg/dashboard/...
go test ./cmd/chaos-builder/...

make local/chaos-controller-manager
make local/chaos-dashboard
make images/chaos-daemon/bin/chaos-daemon
make images/chaos-daemon/bin/cdh
```

Chaos Daemon and the Linux implementation of `watchmaker` depend on Linux facilities, CGO or native helper objects, and elevated privileges. Build them via their Make targets so native dependencies are compiled.

## Changing generated code

### Chaos API generation

`chaos-builder` scans `api/v1alpha1` for `+chaos-mesh:*` markers and writes:

- `api/v1alpha1/zz_generated.chaosmesh.go` and its generated tests;
- workflow and schedule registration files under `api/v1alpha1/`;
- `ui/app/src/api/zz_generated.frontend.chaos-mesh.ts`.

Run it from the repository root through Make so its relative input and output paths resolve correctly:

```bash
make chaos-build
```

For normal CRD changes, prefer `make generate`, which also updates deepcopy code, clients, CRD manifests, and dashboard Swagger output. Never patch the generated outputs directly; change the API type, marker, or generator template and then inspect the complete generated diff.

### Build Makefile generation

Do not edit these files directly:

- `binary.generated.mk`;
- `local-binary.generated.mk`;
- `container-image.generated.mk`.

Their templates and recipe lists live in `cmd/generate-makefile/`. After changing a binary or image recipe, run:

```bash
go test ./cmd/generate-makefile/...
make generate-makefile
git diff -- binary.generated.mk local-binary.generated.mk container-image.generated.mk
```

Inspect all three outputs even when only one recipe was intentionally changed.

### Dashboard API documentation

The root Swagger metadata is attached to `cmd/chaos-dashboard/main.go`, while endpoint annotations live with the dashboard handlers. After changing the documented API surface, run:

```bash
make swagger_spec
```

Review the generated files under `pkg/dashboard/swaggerdocs/` together with the API change.

## Adding a new command

Confirm that the new tool needs an independent process rather than a package, controller, daemon RPC, dashboard endpoint, or subcommand of an existing executable. For a repository-only tool, a direct Make target is usually simpler than adding a product recipe. For a product binary:

1. Create `cmd/<command>/main.go` with the Apache 2.0 header and `--version` support via `pkg/version` for user-facing binaries.
2. Keep `main` limited to configuration, wiring, lifecycle, and error reporting; implement logic in an importable package with focused unit tests.
3. Register the binary in `binaryRecipes` (`cmd/generate-makefile/generate_binary_makefile.go`), and in `localBinaryRecipes` if a host build is supported.
4. If shipped in a container, update `containerImageRecipes`, the relevant `images/<image>/Dockerfile`, and Helm/deployment manifests.
5. Run `make generate-makefile`, inspect all three generated Makefiles, and build the new target.
