# Email through Resend

Real Estate sends all email through the Notification Service, and the Notification Service sends it through [Resend](https://resend.com). This covers sign-in codes, invitations and every transactional template. The code is finished and tested against a local stand-in. Nothing has been sent through a real account yet.

The setup follows CF Meet and Karryam: each product has its own verified domain, its own key and one `no-reply` sender. A problem or a leaked key in one product does not touch the others.

| | CF Meet | Karryam | Real Estate |
|---|---|---|---|
| Sender | `CF Meet <no-reply@cfmeet.com>` | `Karryam <no-reply@karryam.com>` | `CosmicForge Real Estate <no-reply@DOMAIN>` |
| Verified domain | root domain | root domain | root domain |
| Key | sending only, that domain | sending only, that domain | sending only, that domain |
| Transport | HTTPS API | SMTP relay | HTTPS API |
| Delivery reports | signed webhook | none | signed webhook |

No Real Estate domain is recorded in this repository, so `DOMAIN` is the first thing to decide. Use the domain that people see in the app's address.

## 1. Resend

1. Add the domain and create the DNS records it shows: DKIM at `resend._domainkey`, and MX and SPF at `send`. Add a `_dmarc` record if there is none. Leave all other records as they are.
2. Wait until the domain is **Verified**.
3. Create an API key with **Sending access**, limited to this domain. Use a separate key for staging. Do not reuse the key of another product.
4. Add a webhook for `https://API-HOST/webhooks/v1/resend/events` with `email.delivered`, `email.delivery_delayed`, `email.bounced`, `email.complained`, `email.failed` and `email.suppressed`. Copy its signing secret.

An account-wide webhook also reports messages of other products. They are acknowledged and ignored.

## 2. Settings

In `${SECRETS_DIR}/notification-service.env` (mode 0600, never in Git):

| Setting | Value |
|---|---|
| `RESEND_API_KEY` | `re_...` |
| `RESEND_FROM` | `no-reply@DOMAIN` |
| `RESEND_REPLY_TO` | optional support address |
| `RESEND_WEBHOOK_SECRET` | `whsec_...` |
| `RESEND_MAX_PER_SECOND` | 2, or the limit Resend gave the account |

In `${SECRETS_DIR}/api-gateway.env`, add `resend=notification-service` to `GATEWAY_WEBHOOK_ROUTES`.

## 3. Switch it on

Email is off in the staging and production compose files. A separate file switches it on, so that the decision is visible in the deployment command:

```sh
docker compose -f docker-compose.yml -f ../activation/email-resend.yml up -d notification-api notification-worker api-gateway
```

With a missing or malformed setting the service does not start and names the setting.

## 4. Check it

1. Request a sign-in code for a mailbox you control. It must arrive and work.
2. Read the notification as its service or as an administrator: `status` is `SENT`, and `receipt_status` changes to `DELIVERED`.
3. Send to `bounced@resend.dev`. `receipt_status` changes to `BOUNCED`.
4. Look for `EMAIL_PROVIDER_CONFIGURATION` in the delivery errors. It means that Resend refused the key or the domain.

To go back, start the services without the extra file. New requests then report `CHANNEL_NOT_CONFIGURED`. Nobody can sign in by email while it is off.
