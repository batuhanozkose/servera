# Servera dashboard

The web dashboard for Servera: a React single-page app that talks to the control plane's
JSON API (`/api/v1`). The production build is embedded into the Go binary (`web/embed.go`
serves `web/dist` with an SPA fallback), so there is no separate web server to run.

## Stack

React 19 + TypeScript (strict), Vite, Tailwind CSS v4, TanStack Router (code-based routes)
and TanStack Query, `@xyflow/react` for the project canvas, Radix primitives (dialog,
dropdown menu, tabs, tooltip), `cmdk` for the command palette, `sonner` for toasts,
`lucide-react` icons and Inter (self-hosted through `@fontsource-variable/inter`).

## Development

Requirements: Node.js 22+ and a running control plane (API on `http://localhost:8080`).

```sh
cd web
npm install
npm run dev        # http://localhost:5173
```

The Vite dev server proxies `/api` to `http://localhost:8080` (override with
`SERVERA_API=http://host:port npm run dev`). The proxy keeps the browser's `Host`, so the
API's same-origin check for mutating requests passes, and it never buffers server-sent
events (`text/event-stream`), so live logs stream in real time. The control plane also
allows `http://localhost:5173` as a development origin.

Useful scripts:

| Command             | What it does                                         |
| ------------------- | ---------------------------------------------------- |
| `npm run dev`       | Dev server with hot reload on port 5173              |
| `npm run build`     | Type-check (`tsc -b`) and build into `web/dist`      |
| `npm run lint`      | ESLint (typescript-eslint, React hooks rules)        |
| `npm run typecheck` | Type-check only                                      |
| `npm run preview`   | Serve the built `dist/` locally                      |

## Production build

```sh
npm run build
```

The output goes to `web/dist` (the directory is emptied first; `web/embed.go` lives
outside it). Rebuild the Go binary afterwards so it embeds the new files. Hashed files in
`dist/assets/` are served with immutable caching; `index.html` with `no-cache`.

## Layout

```
src/
  app/          router, query client, app shell (top bar), shortcuts dialog
  components/   shared UI: ui/ primitives (Button, Dialog, Tabs, ...), ServiceIcon
  features/
    auth/       setup (first run) and login
    projects/   projects grid, new project, import from Railway
    project/    project page: canvas, environment switcher, command palette, settings
    service/    service side panel and its tabs (deployments, logs, variables,
                metrics, settings, backups)
    variables/  variables editor (shared by service and shared variables)
    nodes/      nodes page
  lib/
    api.ts      the only module that calls the API (typed functions + SSE URLs)
    types.ts    JSON shapes of the API
    queries.ts  TanStack Query keys, queries and mutations
    logStreams.ts  EventSource hooks for build/deploy and runtime logs
```

## Styling and theming

All colors, radii and shadows are CSS variables defined in `src/index.css` (`:root` /
`[data-theme='dark']` and `[data-theme='light']`) and mapped to Tailwind utilities through
`@theme inline` (`bg-surface`, `text-fg-muted`, `border-border`, `bg-accent`, ...). To
restyle the dashboard, change the variables; components never hard-code colors (except
brand colors of database engines and Docker in `ServiceIcon`).

The theme defaults to dark. The theme menu in the top bar switches between dark, light and
system (follows `prefers-color-scheme`); the choice is stored in `localStorage`.

## Keyboard shortcuts

- `⌘K` / `Ctrl+K`: command palette (create a service, jump to a service)
- `Esc`: close the service panel
- `1`–`6`: switch tabs in the service panel
- `?`: show all shortcuts
