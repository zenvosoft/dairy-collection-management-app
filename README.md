# Dairy Collection Management App

Records the milk each farmer brings, prices it by fat and solids-not-fat (SNF), compares every tanker load
with the figures of the dairy, and works out what each farmer is paid. Made for milk unions, village
collection centres and small dairies that collect their own milk.

**Status:** compiled with Go 1.27.5 and checked on Windows on 22 December 2026 by an automated run
through its pages, forms, file import and API with test data. It has not been used in production: run it
beside your present books for one payment period and compare the slips.

## Features

- **Shifts** for each centre, morning and evening. One shift is open at a time. It is closed with the litres
  measured in the tank, and a difference above your limit needs an explanation.
- **Deliveries** with litres, fat, lactometer reading or SNF, and temperature. The price comes from the
  approved chart, and the farmer can get a printed receipt. A second delivery in one shift must be confirmed,
  so a double entry is caught.
- **Rejected milk** stays on record with the reason. It is not in the tank and is not paid.
- **Unusual milk** is marked when litres, fat or SNF are far from the farmer's own average, or when it is warm.
- **Price charts** by kind of milk, with a formula or a fat and SNF table from a file, per litre or per
  kilogram. An approved chart cannot be changed. A new one takes over from its first day.
- **Tanker loads** compare receipts, litres loaded and the dairy's own litres, fat and SNF. The loss is shown
  in litres and in kilograms of fat and SNF.
- **Accounts** of the farmers with advances, feed, veterinary costs and bonuses, with instalments.
- **Payments** for any period: draft, approval, printed slips, hold, and a record of who was paid. Approved
  milk is locked. An approval can be taken back while nobody has been paid.
- **Files** from a weighing unit can be imported, and a unit can post each weighing to the API. The same
  reference is never booked twice.
- **Reports** by day, farmer, centre and kind of milk, and the losses between farmer and dairy, with CSV export.

<!-- included -->
## Included in the application

- Setup page that creates the first administrator with a one-time code from the console
- Users with four roles, password change and an administrator page to manage them
- API tokens with their own role, which can be revoked at any time
- Audit trail of changes, with who, when and what
- Download of a backup of all records from the browser
- Pages that adapt to phones, tablets and wide screens, and a print layout
- One program file with all pages inside: no database server, no Node.js, no Docker, no third-party packages
<!-- /included -->

## Run

Needs Go 1.24 or later. There are no other dependencies.

    go run .

Open http://127.0.0.1:8077. On the first start, the console prints a setup code for creating the
administrator.

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `127.0.0.1:8077` | Address to listen on. Use `0.0.0.0:8077` to reach it from other computers |
| `DATA_DIR` | `data` | Folder for the database |
| `TLS_CERT`, `TLS_KEY` | empty | Certificate files for HTTPS |
| `COOKIE_SECURE` | empty | Set to `true` behind an HTTPS proxy |

## Set up

1. Under Settings, check the SNF formula, the density and the limits. Enter the heading for receipts.
2. Centres with the capacity of their tank or cans.
3. A price chart for each kind of milk. Try some readings on its page, then approve it.
4. Farmers with their code, centre, usual milk and way of payment.

Each shift: open it, enter the milk or import the file, measure the tank, close it. When the tanker comes,
tick the shifts it takes, and enter the figures of the dairy when they arrive. At the end of the period, make
a payment, check the draft, approve it, pay outside the application and mark the slips as paid.

### File of a weighing unit

    farmer,litres,fat,snf,clr,temp,milk,reference
    F001,12.4,4.1,,28.5,31,cow,U3-88121

Commas or semicolons, decimals with a point. `farmer`, `litres`, `fat` and one of `snf` or `clr` are needed.
One wrong line stops the whole file.

### File of a price table

    fat,8.0,8.5,9.0
    3.0,28.10,29.40,30.70
    3.5,30.20,31.50,32.80

SNF steps across, fat steps down, both rising.

## Rules and formulas

- SNF = CLR × 0.25 + fat × 0.21 + 0.36. The three numbers are settings, because several versions of this
  formula are in use. Take them from your dairy contract or the milk standard of your country.
- Weight = litres × (1 + CLR ÷ 1000). Without a lactometer reading, the density under Settings is used.
- Rate by formula = fixed part + fat × price for 1 % fat + SNF × price for 1 % SNF, rounded to two decimals.
- Rate by table = price of the highest fat step and the highest SNF step that the milk reaches. There is no
  value between two steps.
- Amount = litres or kilograms × rate, rounded to two decimals. Milk below the lowest fat or SNF of the
  chart is refused.
- Averages are weighted: fat % = sum of fat kilograms ÷ sum of milk kilograms × 100.
- Unusual = more than the set percentage away from the average of the farmer's last ten deliveries of the
  same milk, once there are three. For SNF a third of that percentage is used, because it varies less.
- Lost on the way = receipts − dairy. The dairy's litres are turned into kilograms with the density of the
  milk collected.
- Net payment = milk + bonuses − deductions. Deductions are taken oldest first, at most the instalment each,
  and together at most the share of milk and bonuses set under Settings. The rest waits for the next payment.
  A farmer without milk in the period has nothing deducted.

<!-- pages -->
## Pages

| Page | Address | Lowest role |
|---|---|---|
| Dashboard | `/dashboard` | Viewer |
| Shifts | `/shifts` | Viewer |
| Tanker loads | `/loads` | Viewer |
| Farmers | `/farmers` | Viewer |
| Payments | `/payments` | Viewer |
| Price charts | `/charts` | Viewer |
| Centres | `/centres` | Viewer |
| Milk report | `/reports` | Viewer |
| Losses | `/reports/losses` | Viewer |
| Settings | `/settings` | Manager |
| Users | `/admin/users` | Administrator |
| API tokens | `/admin/tokens` | Administrator |
| Audit trail | `/admin/audit` | Administrator |
| Download backup | `/admin/backup` | Administrator |
| Public start page | `/` | none |
| Health check | `/healthz` | none |
<!-- /pages -->

## Roles

| Role | Can do |
| --- | --- |
| Viewer | Read everything |
| Collection clerk | Also open and close shifts, take in milk, correct it while the shift is open, manage farmers, send and receive tankers |
| Manager | Also manage centres, price charts, settings, farmers' accounts and payments, correct milk of closed shifts, and open older or closed shifts |
| Administrator | Also manage users, API tokens, the audit trail and backups |

## API

An administrator creates tokens under "API tokens". A delivery goes into the open shift of the centre.

    curl -X POST http://127.0.0.1:8077/api/v1/deliveries -H "Authorization: Bearer TOKEN" \
      -d '{"centre":"C1","farmer":"F001","litres":12.4,"fat":4.1,"clr":28.5,"temp":31,"reference":"U3-88121"}'

    curl -H "Authorization: Bearer TOKEN" "http://127.0.0.1:8077/api/v1/farmers?centre=C1"
    curl -H "Authorization: Bearer TOKEN" "http://127.0.0.1:8077/api/v1/shift?centre=C1"
    curl -H "Authorization: Bearer TOKEN" "http://127.0.0.1:8077/api/v1/milk?by=farmer&from=2026-05-01&to=2026-05-10"

A new delivery answers 201 with rate and amount. The same `reference` answers 200 with the first delivery
and books nothing, also after the shift was closed. A refused request answers 422 with an `error` text. Send
`"second": true` when a farmer brings more milk in the same shift.

<!-- endpoints -->
### All API endpoints

| Method | Address | Lowest role |
|---|---|---|
| GET | `/api/v1/farmers` | Viewer |
| GET | `/api/v1/shift` | Viewer |
| POST | `/api/v1/deliveries` | Collection clerk |
| GET | `/api/v1/milk` | Viewer |
<!-- /endpoints -->

## Limits

- No direct connection to scales, milk analysers or lactometers. Import and API are there for them, but
  nothing was tested with real devices. Weighing and testing for trade must meet the rules of your country.
- The application does not move money and writes no bank files. It records what you paid. The CSV export of a
  payment lists farmers, accounts and net amounts.
- No taxes, interest on advances or invoices to the dairy.
- The lactometer reading must already be corrected for temperature.
- Milk added to one tank is not tracked by farmer. A tanker takes whole shifts of one centre in each load.
- Antibiotic, adulteration and other quality tests are not recorded as results. Use the reason of a rejection.
- Settled milk cannot be corrected. Book the difference as a bonus or a deduction.
- One currency, without a symbol. All times are those of the computer that runs the application.

<!-- zenvosoft -->
## Data and security

- Data is stored in the data folder. Every change is written to disk before it is confirmed, and replayed after a crash.
- Passwords are stored as salted PBKDF2-SHA256 hashes with 600,000 rounds. API tokens are stored as hashes only.
- Sign-in is blocked for a few minutes after repeated wrong passwords, and sessions end after 12 hours.
- Forms are protected against cross-site requests, and pages are sent with a content security policy.
- The server listens on this computer only until you change `ADDR`. Turn on HTTPS before you use it over a network.
- To restore the records, save the backup as `snapshot.json` in an empty data folder and start the application. Files that the application keeps outside its records, where it has any, must be copied separately.

## Project layout

    main.go                 settings and start
    internal/domain/        records, business rules and calculations
    internal/handlers/      pages, forms, CSV exports and JSON API
    internal/platform/      storage, sign-in, audit trail and web server
    ui/templates/           HTML pages
    ui/static/              styles

Build one program file with `go build -trimpath -o bin/ .`

## About Zenvosoft

[Zenvosoft](https://www.zenvosoft.com) provides engineering and technology services for small and medium
businesses, with 20+ years of experience in software, automation and IT projects. We start with the work
your team does today, agree on a measurable result, and hand over code and documentation your team can maintain.

**What we do**

- [AI engineering](https://www.zenvosoft.com/services/ai-solutions)
- [Factory automation](https://www.zenvosoft.com/services/factory-automation)
- [Custom software](https://www.zenvosoft.com/services/custom-software-development)
- [Business automation](https://www.zenvosoft.com/services/business-process-automation)
- [Cloud and DevOps](https://www.zenvosoft.com/services/cloud-devops)
- [Data and analytics](https://www.zenvosoft.com/services/data-engineering-analytics)
- [Managed IT and security](https://www.zenvosoft.com/services/managed-it-cybersecurity)
- [Digital platforms](https://www.zenvosoft.com/services/commerce-digital-platforms)
- [SEO, technical SEO and AEO](https://www.zenvosoft.com/services/seo-technical-seo-aeo)

## Contact

Do you want this application adapted to your site, connected to your machines or ERP, or installed for you?

- Contact page: https://www.zenvosoft.com/contact
- Email: [hello@zenvosoft.com](mailto:hello@zenvosoft.com)
- Website: https://www.zenvosoft.com

## Contributors

Designed, written and maintained by **Zenvosoft**.

Copyright 2026 Zenvosoft.
<!-- /zenvosoft -->
