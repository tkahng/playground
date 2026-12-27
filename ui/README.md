# Playground UI

The web app for Playground: a React single-page app that talks to the Go API in this repository. The production build is embedded in the Go binary, which serves it.

## Built with

- [React 19](https://react.dev), TypeScript and [Vite](https://vite.dev)
- [TanStack Router](https://tanstack.com/router) for file-based routes, [Query](https://tanstack.com/query) for server data and [Table](https://tanstack.com/table) for lists
- [openapi-fetch](https://openapi-ts.dev/openapi-fetch/), with types generated from the API
- [Tailwind CSS 4](https://tailwindcss.com) and [shadcn/ui](https://ui.shadcn.com) components
- [React Hook Form](https://react-hook-form.com) and [Zod](https://zod.dev) for forms
- [dnd kit](https://dndkit.com) for the task board
- [Vitest](https://vitest.dev) and [Testing Library](https://testing-library.com) for tests

## What's in the app

| Area | Address | Who can see it |
|---|---|---|
| Landing pages, pricing, blog and game intro | `/`, `/pricing`, `/blog`, `/rock-paper-scissors` | Everyone |
| Sign-up, sign-in and password reset | `/signup`, `/signin`, `/forgot-password` | Everyone |
| Account: teams, invitations, friends, games, points and settings | `/account` | Signed-in users |
| Teams: projects, task boards, members, billing and notifications | `/teams/<team>` | Team members |
| Admin: users, roles, permissions, products, subscriptions, jobs, blog and media | `/admin` | Admins |

## Folders

| Path in `src/` | What it holds |
|---|---|
| `routes/` | One file per address. Folders starting with `_`, such as `_authenticated`, add a layout or a check without changing the address. |
| `pages/` | The page contents that routes show |
| `layouts/` | Shared page frames, such as the team and admin dashboards |
| `components/` | Shared components. `components/ui/` holds the shadcn/ui ones. |
| `lib/` | API calls (`api.ts` and the `*-queries` files), the API client and helpers |
| `hooks/`, `context/` | Shared state, such as the signed-in user and the current team |
| `test/` | Test setup and helpers |

Two files are generated, so don't edit them by hand: `schema.d.ts` from the API, and `routeTree.gen.ts` from the files in `routes/`.

## Develop

Start the backend first; see the [main README](../README.md#quick-start). Then, in this folder:

```sh
npm ci
npm run dev
```

The dev server runs on port 5173 and sends `/api` requests to the backend on port 8080.

| Command | What it does |
|---|---|
| `npm run dev` | Starts the dev server |
| `npm run build` | Checks types and builds into `dist/` |
| `npm test` | Checks types and runs the tests once |
| `npm run test:watch` | Runs the tests again on each change |
| `npm run lint` | Runs ESLint |
| `npm run generate:schema` | Updates `schema.d.ts` from the backend's code. Needs Go. |
| `npm run ui:add <name>` | Adds a shadcn/ui component |

After changing an API route, run `generate:schema` and use the generated types instead of writing your own. `npm run typecheck` finds type errors: `tsc --noEmit` without `-b` checks no files here.
