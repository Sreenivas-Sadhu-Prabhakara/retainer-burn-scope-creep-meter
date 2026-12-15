# Retainer Burn & Scope-Creep Meter

A single-binary tool for small agencies in **India** and the **Philippines**: log work against each
client's monthly retainer *and against the scope that was actually agreed*, see the burn while the
month is still running, and get the change order for out-of-scope work drafted from the work log.

Part of [**Open MSME**](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, offline,
MIT-licensed tools for micro and small businesses.

**Explainer:** <https://sreenivas-sadhu-prabhakara.github.io/retainer-burn-scope-creep-meter/>

---

## What it does

Scope creep does not arrive as a decision — it arrives as a favour, and the retainer absorbs it. The
arithmetic is not hard; having it in front of you on the fourteenth, when the month can still be
steered, is the hard part.

- **Burns the retainer against the calendar.** Every client-month carries a projection: at the rate
  work is being logged, where will this month finish? A retainer inside its hours today but on pace
  to end at 130 per cent is flagged today.
- **Separates two failures that look alike on a timesheet.** A retainer can run out because the
  agreed work grew, or because work nobody agreed to was done. The first is a conversation about the
  size of the retainer; the second is a change order.
- **Derives the creep from the agreement.** Each retainer carries its scope as named inclusions,
  some with an allowance. Creep is *unscoped work* (logged against no line of the agreement) plus
  *over-allowance work* (a bounded inclusion past its ceiling). The tool names the case that matters
  most: the retainer went over, and the out-of-scope work alone accounts for it.
- **Drafts the change order** with every figure already in it — the window, what was covered, each
  piece of out-of-scope work priced, the total — at the card rate or the rate agreed on the call.
- **Handles the month that is not a whole month.** Pro-rated by calendar days, or charged in full,
  per client. The projection counts only the days the retainer was live.
- **Rolls unused time forward** when that is the deal, with an optional cap, and a month-by-month
  ledger that shows the chain. An over-burn never carries forward as a debt.
- **Keeps invoiced work out of the burn.** Time already billed on a signed change order stays in the
  log but comes out of both the retainer burn and the creep, so nobody signs for it twice.

## Who it's for

Small agencies and professional-services firms billing on monthly retainers: digital, creative, SEO
and PR shops, design studios, bookkeeping and compliance practices, IT and managed-service
providers, architects and consultants. Five to thirty clients, no practice-management suite, and the
person who notices the retainer is burning is also the person doing the work.

## The rules it implements

Every figure in this tool is **yours** or **this tool's own stated convention**. It implements no
statute, cites no section number, calculates no tax and files nothing with anybody.

| Rule | What it is | Source |
|---|---|---|
| Burn % = time used ÷ time available | Core computation; available = this month's allowance + any rollover | Arithmetic |
| Projection = used × active days ÷ elapsed active days | Where the month finishes at the current rate | This tool's convention |
| Pro-rating a part month | By calendar days, when the client is set to pro-rate | This tool's convention — editable per client |
| A part month charged in full | The alternative, when the client is set that way | Per-client setting; contracts split both ways |
| Rollover cap | Unused time accumulates up to the cap; an over-burn never carries | Per-client setting |
| Creep = unscoped + over-allowance minutes | The scope-creep signal, derived from the work log against named scope items | Core computation |
| Mention at 5% of the retainer out of scope | When creep stops being noise | **This tool's convention** — editable per client |
| Raise a change order at 10% | When creep is worth a document | **This tool's convention** — editable per client |
| Change-order price = creep minutes × change-order rate | Half-up to the nearest paisa/centavo | Your rate card |
| Money as integer minor units | Paise and centavos, `int64`, never a binary float | Engineering rule |
| A work log line is capped at 24 hours | One person did not do forty hours on a Tuesday | Validation rule |

There is **no rate table, no benchmark and no industry average** anywhere in this tool. What an hour
of your time is worth is yours to state.

## Install & run

One binary, nothing outside the Go standard library. Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o retainer-burn-scope-creep-meter .
./retainer-burn-scope-creep-meter

# or run it straight from the source directory
go run .

# choose a different port or data file
./retainer-burn-scope-creep-meter -addr 127.0.0.1:8137 -data ~/retainers.json

# run the tests
go test ./...
```

Then open <http://127.0.0.1:8080/>. It binds to loopback, so it is not reachable from your network
unless you deliberately change `-addr`.

Start under **Retainers & scope**: add a client, set the monthly hours or fee and the charge-out
rate, then write down what the retainer covers — one line per inclusion. Writing the scope down is
the whole exercise; a tool cannot tell you something was out of scope if the agreement only exists
in somebody's memory of a call.

### The work log, in and out

Columns: `date, client, scope, task, minutes, who, billed, note`. An `hours` column is read as
hours, a `minutes` column as minutes. A row that cannot be used produces a warning naming the line
in your file, and the rest still imports.

```
date,client,scope,task,minutes,who,billed,note
2026-11-03,Meridian Foods,Monthly SEO report,October report,480,Asha,no,
2026-11-09,Meridian Foods,,Landing page rebuild,300,Rahul,no,they asked on a call
```

## What it stores

One JSON file at `-data`, written with owner-only permissions and written atomically (temp file in
the same directory, then renamed), so an interrupted write cannot corrupt what you had. Back it up
by copying that one file.

Nothing leaves your machine: the interface is embedded in the binary, the tool binds to loopback,
and it makes **no outbound network call of any kind** — no account, no telemetry, no analytics, no
update check, no third-party script or font, no connection to any time-tracking or invoicing
service.

## Scope and accuracy — what it does *not* do

- **No tax of any kind.** No GST, VAT, withholding or TDS. No section numbers, no forms, no filing.
- **Not an invoicing or accounting system.** It produces a change-order *draft* — a letter to your
  client with no terms, no signature block and no legal language, because those belong to your own
  contract, which this tool has not read.
- **Not a time tracker.** There is no timer and no integration. You log what was done.
- **No currency conversion.** An agency billing in rupees and pesos has no single money total, and
  the portfolio view adds hours rather than money across clients on purpose.
- **One retainer per client; monthly periods only.** Two agreements are two clients; a quarterly
  engagement is three months.
- **Rollover is accumulate-to-a-cap**, not dated buckets. A contract that says "unused hours expire
  after one month" is modelled by setting the cap to one month's allowance. This shortcut is marked
  in the source.
- **It knows only what you typed in.** Work you did not log is invisible, a retainer entered wrongly
  stays wrong, and a client whose scope is not written down has no scope to measure against — the
  tool says so rather than quietly counting everything as agreed.
- **It is not advice.** What you can charge for work outside a retainer is a question for your
  contract and your professional advisers.

## Tests

```sh
gofmt -l .      # must print nothing
go vet ./...
go test ./...
```

The domain package carries table-driven tests over the edge cases that matter: over-burn by one
minute, part months at both ends, pro-rating that rounds exactly on the half, the rollover chain
with and without a cap, an over-burn that must *not* carry forward, projections measured over the
active window, creep that flags while the retainer still has room, an over-burn on agreed work alone
that is *not* creep, and money arithmetic that stays exact at a thousand hours.

## Licence

MIT. See [LICENSE](LICENSE).
