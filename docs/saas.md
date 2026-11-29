# Google Maps Scraper - SaaS Edition

The SaaS edition is an optional self-hosted Google Maps scraping platform for teams and automation workflows. It adds REST API access, API keys, admin UI, job queue, workers, and cloud deployment on top of the scraper.

## When to Use It

Use the SaaS edition when you need:

- Multiple users or API clients
- API keys for controlled access
- Admin screens for jobs, workers, and settings
- Queue-based scraping with workers
- A deployable scraping API on your own infrastructure

For a single local scrape to CSV or JSON, start with the main README quick start or [recipes](recipes.md).

## Deploy

Requirements: **Docker** installed and running.

The provisioning wizard supports VPS, DigitalOcean, and Hetzner deployments. If you plan to deploy on a new cloud account, using these links helps fund project maintenance:

| Provider | Link |
|---|---|
| DigitalOcean | [Create account / deploy](https://www.digitalocean.com/?refcode=c11136c4693c&utm_campaign=Referral_Invite&utm_medium=Referral_Program&utm_source=badge) |
| Hetzner | [Create account / deploy](https://hetzner.cloud/?ref=ihtQPa0cT18n) |

```bash
curl -fsSL https://raw.githubusercontent.com/gosom/google-maps-scraper/main/PROVISION | sh
```

Walkthroughs:
- [Deploy your own Maps scraping API in 5 minutes](https://gosom.dev/deploy-your-own-maps-scraping-api-in-5-minutes/)
- [Video walkthrough on YouTube](https://www.youtube.com/watch?v=STG9mZw_nac)

The interactive wizard will guide you through:
1. Docker image setup (build your own or use the public image)
2. Cloud provider selection (VPS, DigitalOcean, or Hetzner)
3. Database creation
4. Deployment and admin user creation

State is saved to `~/.gmapssaas/` so you can resume if interrupted.

## Update

After the initial deployment, push updates with:

```bash
curl -fsSL https://raw.githubusercontent.com/gosom/google-maps-scraper/main/PROVISION | sh -s update
```

When upgrading across the admin two-factor session migration, drain admin traffic from old server instances before running the update. Resume admin traffic on upgraded instances. Admins who signed in within the preceding five minutes must sign in again. Older completed sessions retain their original expiry.

## REST API

All endpoints require an API key (`X-API-Key` header). Create keys from the admin UI.

```bash
# Submit a scrape job
curl -X POST https://your-server/api/v1/scrape \
  -H "X-API-Key: your-api-key" \
  -H "Content-Type: application/json" \
  -d '{"keyword": "restaurants in New York", "lang": "en", "max_depth": 10}'

# List jobs
curl https://your-server/api/v1/jobs?state=completed \
  -H "X-API-Key: your-api-key"

# Get job results
curl https://your-server/api/v1/jobs/{job_id} \
  -H "X-API-Key: your-api-key"
```

Full Swagger docs available at `/swagger/` on your deployed instance.

### Idempotent scrape submission

Check `GET /api/v1/health` for `features.idempotencyKey` before opting in. A successful response without the feature means idempotency is unavailable. If the capability check returns `503`, retry the health check before choosing a submission route. Submit to `POST /api/v1/scrape/idempotent` with the existing scrape request body and an `Idempotency-Key` header containing a nonzero UUID. Save the UUID before the first submission and reuse it for that attempt after a timeout or interruption.

A repeated UUID with the same effective request returns the original `202` acceptance receipt with the same `job_id`. Changes to the request under an existing UUID return `409`. Omitted defaults and equivalent coordinate formats compare the same. Use a different UUID only when you intend to start another scrape. The original `POST /api/v1/scrape` endpoint continues to create a new job on each call.

`GET /api/v1/requests/{request_id}` returns the original acceptance receipt or `404` if the provider has no record of that UUID. The receipt survives deletion of the remote scrape and its results. Read `/api/v1/jobs/{job_id}` for current status. All routes use the existing API authentication. Request IDs are shared across authorized keys on the same provider.

Apply the `scrape_requests` migration when updating the provider. Keep the receipt table through provider binary rollbacks so an upgrade can still recognize older keys.

## Admin UI

Available at `/admin` after login. Manage API keys, provision workers, monitor jobs, and configure 2FA.

## Development

```bash
make saas-dev          # Start local dev environment (Postgres + hot reload)
# Visit http://localhost:8080/admin  (admin / 1234#abcd)

make saas-dev-stop     # Stop
make saas-dev-reset    # Reset all data
```
