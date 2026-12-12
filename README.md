<p align="center"><a href="https://laravel.com" target="_blank"><img src="https://raw.githubusercontent.com/laravel/art/master/logo-lockup/5%20SVG/2%20CMYK/1%20Full%20Color/laravel-logolockup-cmyk-red.svg" width="400" alt="Laravel Logo"></a></p>

# Laravel for Go Inertia starter

This starter uses Laravel for Go, Inertia, React, TypeScript, Tailwind, and PostgreSQL. It includes a session-based account dashboard, registration, login, password recovery, email verification, and settings in Czech, English, and Slovak.

The account layouts and interface copy are adapted from the [Thinkycz Laravel Inertia Stack](https://github.com/thinkycz/laravel-inertia-stack/tree/a9ac805c62d35b34131bc03be202b28cc8d4fee2).

## Local development

Use the Go version in `go.mod` and a Node version supported by `package.json`. Start PostgreSQL and create a database for the app. Keep your local configuration in `.env`. For a new checkout, use `.env.example` as a starting point, set `DATABASE_URL` to your database, and generate an `APP_KEY` if it is empty.

```sh
npm ci
laravel key:generate
laravel migrate
npm run dev
```

Open the address in `APP_URL`, which defaults to `http://localhost:8000`. The development script runs the Go server, queue worker, and Vite together. If you run the server separately, start `go run . queue:work` to deliver verification and password reset emails. The example configuration uses `MAIL_MAILER=log`, so local mail appears in the worker's logs. Configure a real mail transport and sender before delivering mail to users.

After migrating an empty local database, run `laravel db:seed` to create the verified demo account. Sign in with `test@test.com` and password `password`. The seeder skips databases that already contain users and skips staging and production.

## Verification

```sh
go test ./...
go vet ./...
npm run types:check
npm run check
npm run build
```

The Go feature tests use Laravel's isolated PostgreSQL test databases and fake mail delivery. The test database role needs permission to create databases. Available health and version checks are `/up` and `/api/version`.

## About Laravel

Laravel for Go is a full-stack web framework built for ambitious applications. We believe building software should be a productive, rewarding experience from day one. Laravel gives you everything you need out of the box by handling the foundational pieces of modern web development, such as:

- [Simple, fast routing engine](https://laravel.com/go/docs/routing).
- Expressive [request validation](https://laravel.com/go/docs/validation).
- Multiple back-ends for [session](https://laravel.com/go/docs/session) and [cache](https://laravel.com/go/docs/cache) storage.
- Expressive, intuitive [database ORM](https://laravel.com/go/docs/models).
- Database agnostic [schema migrations](https://laravel.com/go/docs/migrations).
- [Robust background job processing](https://laravel.com/go/docs/queues).
- [Concurrent task management](https://laravel.com/go/docs/tasks).
- [Durable, fault-tolerant workflows](https://laravel.com/go/docs/workflows).
- [Real-time event broadcasting](https://laravel.com/go/docs/broadcasting).
- Modern full-stack frontend integration with [Inertia](https://laravel.com/go/docs/inertia).

Laravel is accessible, powerful, and provides tools required for large, robust applications.

## Learning Laravel

Laravel for Go has extensive and thorough [documentation](https://laravel.com/go/docs), making it a breeze to get started with the framework. If you're new to Laravel for Go, start with the [installation guide](https://laravel.com/go/docs/installation).

## Code of Conduct

In order to ensure that the Laravel community is welcoming to all, please review and abide by the [Code of Conduct](https://laravel.com/docs/contributions#code-of-conduct).

## Security Vulnerabilities

If you discover a security vulnerability within Laravel, please send an e-mail to Taylor Otwell via [taylor@laravel.com](mailto:taylor@laravel.com). All security vulnerabilities will be promptly addressed.

## License

Laravel for Go is open-sourced software licensed under the [MIT license](https://opensource.org/licenses/MIT).
