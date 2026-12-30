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

## Run the app

You need Docker and a Stripe test account.

1. Copy the settings, then fill in `JWT_SECRET`, `ENCRYPTION_KEY` and the Stripe keys:

   ```sh
   cp .env.example .env
   ```

2. Build and start the app:

   ```sh
   docker compose up -d --build --wait app
   ```

3. The first time, add the roles and copy your Stripe products:

   ```sh
   docker compose exec app /app seed roles
   docker compose exec app /app stripe sync
   docker compose exec app /app stripe role
   ```

4. Open <http://localhost:8080>.

## Work on the code

You also need Go 1.27, Node 22 and [air](https://github.com/air-verse/air). The backend and the UI run on your machine, so changes show up right away. Docker runs the database, the storage and Traefik, which joins the two on one address.

1. In `.env`, uncomment `COMPOSE_FILE` and `APP_URL`. `docker compose` then uses `docker-compose.dev.yml`, which has its own data. It uses the same ports as the whole app, so stop one before starting the other.
2. Start the services:

   ```sh
   docker compose up -d
   ```

3. The first time, set up the database and copy your Stripe products:

   ```sh
   docker compose up -d --wait db && make bootstrap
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
