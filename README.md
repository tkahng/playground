[![Build and test](https://github.com/tkahng/playground/actions/workflows/production.yml/badge.svg)](https://github.com/tkahng/playground/actions/workflows/production.yml)

# Playground

A demo web app for teams, with projects, games and payments. Try it at [playground.k2dv.io](https://playground.k2dv.io).

- **Accounts:** sign in with a password, Google or GitHub
- **Teams:** invite people and give them roles
- **Projects:** kanban boards with comments, due dates and live notifications
- **Games:** play Rock Paper Scissors and bet points
- **Payments:** team subscriptions and points, through Stripe
- **Admin:** manage users, roles, permissions, products and subscriptions

The backend is Go with [huma](https://huma.rocks) and Postgres. The UI in `ui/` is React with Vite and TanStack, and is built into the Go binary.

## Quick start

You need Docker, Go 1.27, Node 22, [air](https://github.com/air-verse/air) and a Stripe test account.

1. Create a `.env` file. The settings are listed in [`internal/conf/config.go`](internal/conf/config.go). You need at least the `DATABASE_*`, `STORAGE_*` and `STRIPE_*` settings, and a `JWT_SECRET` of 32 characters or more.
2. Start the services:

   ```sh
   docker compose up -d traefik db minio minio-init
   ```

3. Set up the database and copy your Stripe products:

   ```sh
   make bootstrap
   ```

4. Start the backend, and the UI in a second terminal:

   ```sh
   air serve
   ```

   ```sh
   cd ui && npm ci && npm run dev
   ```

5. Open <http://localhost:4000>.

Run the tests with `make gotest-all` (needs Docker), and `npm test` in `ui/`.

## Security

See [SECURITY.md](.github/SECURITY.md) to report a problem.

## License

[MIT](LICENSE)
