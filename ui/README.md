<!-- markdownlint-disable-file MD033 -->
<!-- markdownlint-disable-file MD041 -->

<img src="../static/logo.svg" width="450" alt="Chaos Mesh Logo" />

# UI

The Chaos Mesh dashboard UI, built with React and Vite.

- [How to develop](#how-to-develop)
  - [Main technologies](#main-technologies)
  - [Bootstrap](#bootstrap)
    - [Prepare](#prepare)
    - [Install deps](#install-deps)
    - [Start](#start)
  - [Packages](#packages)
- [License](#license)

## How to develop

The following content can help you understand the overall structure of UI and how to develop it.

### Main technologies

<div style="display: flex; align-items: center;">
  <a href="https://www.typescriptlang.org/">
    <img src="https://cdn.worldvectorlogo.com/logos/typescript.svg" height="45" alt="TypeScript" />
  </a>
  <a href="https://reactjs.org/" style="margin-left: 15px;">
    <img src="https://cdn.worldvectorlogo.com/logos/react-2.svg" height="50" alt="React" />
  </a>
  <a href="https://mui.com/" style="margin-left: 15px;">
    <img src="https://cdn.worldvectorlogo.com/logos/material-ui-1.svg" height="35" alt="Material UI" />
  </a>
</div>

The UI uses TypeScript, React, Vite, and Material UI. TanStack Query manages API queries, and Zustand manages shared UI state.

Also, we use monorepo to manage the whole UI codebase. Here is the general structure:

```sh
ui
├── app
│   ├── src
│   │   ├── @types
│   │   ├── api
│   │   ├── components
│   │   ├── formik - generated form data
│   │   ├── i18n
│   │   ├── images
│   │   ├── lib
│   │   ├── mui-extends
│   │   ├── openapi - generated API client and schemas
│   │   ├── pages - place all landing pages
│   │   ├── zustand - shared UI state
├── packages
```

One is **app**, which describe the whole UI interface, and the other is **packages**, which provide more complete and independent functionalities for app use.

### Bootstrap

#### Prepare

CI uses Node.js 24 and [pnpm](https://pnpm.io/) 12. Go is needed only if you run the dashboard API server from source.

#### Install deps

In the `ui` folder, run:

```sh
pnpm install --frozen-lockfile
```

Set `VITE_API_BASE_URL` to the dashboard API server origin, such as `http://localhost:2333`. Vite proxies `/api` requests to this server (preserving the original `Host` header, so a host-based Ingress requires port-forwarding or `changeOrigin: true` in `app/vite.config.ts`). You can point it to:

- **A remote Chaos Mesh Dashboard** — use a Service endpoint that does not route by `Host`, or port-forward as below with your remote kubeconfig.
- **A local cluster Dashboard** (e.g., [kind](https://kind.sigs.k8s.io/) or [minikube](https://minikube.sigs.k8s.io/)) — use [Port Forwarding](https://kubernetes.io/docs/tasks/access-application-cluster/port-forward-access-application-cluster/):

  ```sh
  kubectl port-forward -n chaos-mesh svc/chaos-dashboard 2333:2333
  ```

- **A local dashboard server** — requires a kubeconfig with Chaos Mesh CRDs and RBAC permissions (stores SQLite in the current directory by default). From the repository root:

  ```sh
  go run ./cmd/chaos-dashboard
  ```

#### Start

From `ui/`, start Vite against the dashboard API server:

```sh
VITE_API_BASE_URL=http://localhost:2333 pnpm start
```

Then open <http://localhost:3000> in the browser.

### Packages

[`@ui/openapi`](packages/openapi/README.md) generates the API client and form data used by `app/`.

## License

Same as Chaos Mesh.
